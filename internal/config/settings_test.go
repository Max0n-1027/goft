package config

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// settingsOf loads a configuration of one job and returns its settings by their
// full names.
func settingsOf(t *testing.T, body string) map[string]Setting {
	t.Helper()
	j, err := loadJob(writeConfig(t, body))
	if err != nil {
		t.Fatal(err)
	}
	return flatten("", j.Settings())
}

func flatten(prefix string, settings []Setting) map[string]Setting {
	out := map[string]Setting{}
	for _, s := range settings {
		if s.Section == nil {
			out[prefix+s.Key] = s
			continue
		}
		for name, inner := range flatten(prefix+s.Key+".", s.Section) {
			out[name] = inner
		}
	}
	return out
}

// jobOver is a job that sets nothing it can leave out.
func jobOver(p Protocol) string {
	switch p {
	case ProtocolLocal:
		return "local: {path: a}\nremote: {protocol: local, path: b}"
	case ProtocolSMB:
		return "local: {path: a}\nremote: {protocol: smb, host: h, share: s, path: /b}"
	default:
		return "local: {path: a}\nremote: {protocol: " + string(p) + ", host: h, path: /b}"
	}
}

func TestSettingsTellsWhatIsWrittenFromTheDefaults(t *testing.T) {
	t.Setenv("GOFT_TEST_WORKERS", "4")
	got := settingsOf(t, `local: {path: a}
remote: {protocol: ftp, host: h, path: /b, user: u, password: hunter2, use_netrc: false}
workers: ${GOFT_TEST_WORKERS}
verify: hash
include: ["*.csv", "*.txt"]
retry: {interval: 90s}`)

	for name, want := range map[string]Setting{
		"name":               {Value: "job"},
		"workers":            {Value: 4},
		"remote.use_netrc":   {Value: false},
		"remote.password":    {Value: "REDACTED"},
		"retry.interval":     {Value: "1m30s"},
		"retry.max_attempts": {Value: 3, Default: true},
		"poll_interval":      {Value: "5s", Default: true},
		"remote.port":        {Value: 21, Default: true},
		// Written as it is by default, it is still written.
		"verify": {Value: "hash"},
	} {
		if s, ok := got[name]; !ok || s.Value != want.Value || s.Default != want.Default {
			t.Errorf("%s = %#v (listed: %v), want value %#v, default %v", name, s, ok, want.Value, want.Default)
		}
	}
	if include, _ := got["include"].Value.([]string); !slices.Equal(include, []string{"*.csv", "*.txt"}) || got["include"].Default {
		t.Errorf("include = %#v", got["include"])
	}
	// The directory is relative to the file, which is not where goft runs.
	if path, _ := got["local.path"].Value.(string); !filepath.IsAbs(path) {
		t.Errorf("local.path = %q, want an absolute path", path)
	}
	for _, name := range []string{"move_to", "schedule", "log.path", "log.fields", "remote.private_key", "remote.case_insensitive"} {
		if s, ok := got[name]; ok {
			t.Errorf("%s is listed as %#v, though it is not set and has no fixed default", name, s)
		}
	}
}

func TestSettingsListsTheDefaultsThatMatterToTheProtocol(t *testing.T) {
	// Each of these is listed for the protocols named and for no other.
	for name, protocols := range map[string][]Protocol{
		"remote.port":                         {ProtocolFTP, ProtocolFTPS, ProtocolSMB},
		"remote.use_ssh_agent":                {ProtocolSFTP},
		"remote.use_ssh_config":               {ProtocolSFTP},
		"remote.insecure_skip_host_key_check": {ProtocolSFTP},
		"remote.use_netrc":                    {ProtocolFTP, ProtocolFTPS},
		"remote.implicit_tls":                 {ProtocolFTPS},
		"remote.connect_timeout":              {ProtocolFTP, ProtocolFTPS, ProtocolSFTP, ProtocolSMB},
		"remote.io_timeout":                   {ProtocolFTP, ProtocolFTPS, ProtocolSFTP, ProtocolSMB},
		"remote.bandwidth_limit_mibs":         {ProtocolFTP, ProtocolFTPS, ProtocolSFTP, ProtocolSMB, ProtocolLocal},
	} {
		for _, p := range []Protocol{ProtocolFTP, ProtocolFTPS, ProtocolSFTP, ProtocolSMB, ProtocolLocal} {
			s, listed := settingsOf(t, jobOver(p))[name]
			if want := slices.Contains(protocols, p); listed != want {
				t.Errorf("%s: %s listed = %v, want %v", p, name, listed, want)
			}
			if listed && !s.Default {
				t.Errorf("%s: %s is not marked as a default", p, name)
			}
		}
	}
}

func TestSettingsShowsThePortInUse(t *testing.T) {
	for body, want := range map[string]int{
		"remote: {protocol: ftps, host: h, path: /b, implicit_tls: true}":    990,
		"remote: {protocol: sftp, host: h, path: /b, use_ssh_config: false}": 22,
	} {
		if s := settingsOf(t, "local: {path: a}\n"+body)["remote.port"]; s.Value != want || !s.Default {
			t.Errorf("%s: port = %#v, want the default %d", body, s, want)
		}
	}
}

func TestSettingsListsNoIntervalForAScheduledJob(t *testing.T) {
	got := settingsOf(t, jobOver(ProtocolLocal)+"\nschedule: \"0 2 * * *\"")
	if s := got["schedule"]; s.Value != "0 2 * * *" || s.Default {
		t.Errorf("schedule = %#v", s)
	}
	if s, ok := got["poll_interval"]; ok {
		t.Errorf("poll_interval is listed as %#v, which the job does not go by", s)
	}
}

// TestSettingsListsEveryDefaultOfTheSchema keeps a setting added later from
// being forgotten: whatever the schema says is the default has to be listed for
// some job, with that value.
func TestSettingsListsEveryDefaultOfTheSchema(t *testing.T) {
	listed := map[string]Setting{}
	for _, p := range []Protocol{ProtocolFTP, ProtocolFTPS, ProtocolSFTP, ProtocolSMB, ProtocolLocal} {
		for name, s := range settingsOf(t, jobOver(p)) {
			listed[name] = s
		}
	}

	doc := schemaDoc(t)
	checked := 0
	var walk func(prefix string, section map[string]any)
	walk = func(prefix string, section map[string]any) {
		for key, v := range node(t, section, "properties") {
			setting, ok := v.(map[string]any)
			if !ok {
				continue
			}
			if ref, ok := setting["$ref"].(string); ok && ref != "#/definitions/env" {
				setting = node(t, doc, strings.Split(strings.TrimPrefix(ref, "#/"), "/")...)
			}
			if _, ok := setting["properties"]; ok {
				walk(prefix+key+".", setting)
				continue
			}
			want, ok := setting["default"]
			if !ok || key == "use_credential_manager" && runtime.GOOS != "windows" {
				continue
			}
			checked++
			if s, ok := listed[prefix+key]; !ok || !s.Default || !sameValue(s.Value, want) {
				t.Errorf("%s%s = %#v (listed: %v), want the default %v", prefix, key, s, ok, want)
			}
		}
	}
	walk("", node(t, doc, "definitions", "job"))
	if checked < 25 {
		t.Errorf("only %d defaults were found in the schema", checked)
	}
}
