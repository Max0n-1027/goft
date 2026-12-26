package config

import (
	"reflect"
	"runtime"
	"sync"
	"time"

	"github.com/spf13/viper"
)

// Setting is one setting of a job as it is in effect.
type Setting struct {
	// Key is the name of the setting within its section.
	Key string
	// Value is what is in effect: a string, a bool, a number or a []string. A
	// duration is given as text, as it is written in the file, and a secret as
	// a word that stands for it.
	Value any
	// Default is set when the file leaves the setting out.
	Default bool
	// Section holds the settings of a section, which has no Value.
	Section []Setting
}

// Settings lists the settings of a job that was read by [Load], in the order
// they are documented: every one that is written in its file, with ${NAME}
// replaced and paths made absolute, and every other that has a default the job
// goes by.
//
// A setting that is neither is left out: one that does nothing unless it is set,
// such as move_to; one that is still to be looked up when the connection is
// made, such as remote.user; and log.fields, whose default depends on the level.
func (c *Job) Settings() []Setting {
	return c.settings("", reflect.ValueOf(*c))
}

// settings lists the settings of the section v, whose name prefix ends in a
// dot, or is empty for the job itself.
func (c *Job) settings(prefix string, v reflect.Value) []Setting {
	var out []Setting
	for i := range v.NumField() {
		key := v.Type().Field(i).Tag.Get("mapstructure")
		if key == "" {
			continue // not a setting: filled in by Load
		}
		field := v.Field(i)
		if field.Kind() == reflect.Struct {
			if section := c.settings(prefix+key+".", field); len(section) > 0 {
				out = append(out, Setting{Key: key, Section: section})
			}
			continue
		}
		name := prefix + key
		written := c.written[name]
		if !written && !c.goesByDefault(name) {
			continue
		}
		value := plain(field)
		if name == "remote.port" && !written {
			value = c.Remote.DefaultPort()
		}
		out = append(out, Setting{Key: key, Value: value, Default: !written})
	}
	return out
}

// goesByDefault reports whether leaving out the setting called name, in full,
// means a default that matters to this job. The switches for looking things up
// matter only to the protocols that look there.
func (c *Job) goesByDefault(name string) bool {
	p := c.Remote.Protocol
	switch name {
	case "poll_interval":
		return c.Schedule == ""
	case "remote.port":
		// ~/.ssh/config may name another port for sftp.
		return p != ProtocolLocal && (p != ProtocolSFTP || !c.Remote.SSHConfigEnabled())
	case "remote.use_ssh_agent", "remote.use_ssh_config", "remote.insecure_skip_host_key_check":
		return p == ProtocolSFTP
	case "remote.use_netrc":
		return p == ProtocolFTP || p == ProtocolFTPS
	case "remote.implicit_tls":
		return p == ProtocolFTPS
	case "remote.use_credential_manager":
		return runtime.GOOS == "windows" && p != ProtocolLocal
	case "remote.connect_timeout", "remote.io_timeout":
		return p != ProtocolLocal
	}
	return haveDefaults()[name]
}

// haveDefaults are the settings [jobDefaults] has a value for.
var haveDefaults = sync.OnceValue(func() map[string]bool {
	v := viper.New()
	jobDefaults(v)
	names := map[string]bool{}
	for _, key := range v.AllKeys() {
		names[key] = true
	}
	return names
})

// plain is the value of a setting in one of the types [Setting] promises.
func plain(v reflect.Value) any {
	switch x := v.Interface().(type) {
	case time.Duration:
		return x.String()
	case Secret:
		return x.String()
	case *bool:
		// All of those that have a default are on unless turned off.
		return x == nil || *x
	case []string:
		return x
	}
	if v.Kind() == reflect.String {
		return v.String()
	}
	return v.Interface()
}

// writtenIn names, in full, the settings a section of the file gives a value
// for, those of the sections in it included.
func writtenIn(section map[string]any) map[string]bool {
	names := map[string]bool{}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for key, value := range m {
			switch x := value.(type) {
			case nil: // a section left empty
			case map[string]any:
				walk(prefix+key+".", x)
			default:
				names[prefix+key] = true
			}
		}
	}
	walk("", section)
	return names
}
