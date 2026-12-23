package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/schedule"
)

// Direction is the way a job moves files: send, from the local side to the
// remote, or recv, the other way.
type Direction string

// Transfer directions.
const (
	DirSend Direction = "send" // local -> remote
	DirRecv Direction = "recv" // remote -> local
)

// Arrow returns the symbol used in human readable output.
func (d Direction) Arrow() string {
	if d == DirRecv {
		return "<-"
	}
	return "->"
}

// The values each setting takes, in the order they are listed to the reader.
var (
	directions    = []Direction{DirSend, DirRecv}
	protocols     = []Protocol{ProtocolFTP, ProtocolFTPS, ProtocolSFTP, ProtocolSMB, ProtocolLocal}
	verifications = []Verify{VerifyHash, VerifyLength, VerifyNone}
	onExistsModes = []OnExists{OnExistsSkip, OnExistsOverwrite, OnExistsUpdate}
	postActions   = []PostAction{PostNone, PostDelete, PostMove}
	rotations     = []Rotation{RotationSize, RotationDaily, RotationMonthly}
)

func quoted[T ~string](vals []T) string {
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = string(v)
	}
	return strings.Join(out, " | ")
}

// Validate checks everything that can be decided from the configuration
// alone: the service settings, each job on its own, and the jobs against each
// other. All problems are reported together rather than one at a time, and a
// problem with a job names the job.
//
// Credentials are deliberately not checked here: they may be supplied by the
// Windows Credential Manager, ~/.netrc or ~/.ssh/config, so they can only be
// validated once the connection parameters have been resolved.
func Validate(c *Config) error {
	var errs []error
	add := func(err error) { errs = append(errs, err) }

	if len(c.Jobs) == 0 {
		add(i18n.Errorf("no jobs are configured in %s", c.SourceFile))
	}
	validateLog(c.Service.Log, "service.log", add)
	for i, j := range c.Jobs {
		label := j.Name
		if strings.TrimSpace(label) == "" {
			label = fmt.Sprintf("#%d", i+1)
		}
		validateJob(j, func(err error) {
			add(i18n.Errorf("job %s: %w", label, err))
		})
	}
	validateAcrossJobs(c, add)

	return errors.Join(errs...)
}

// validateJob checks one job on its own.
func validateJob(j *Job, add addFunc) {
	if strings.TrimSpace(j.Name) == "" {
		add(i18n.Errorf("name is required"))
	} else if strings.ContainsFunc(j.Name, unicode.IsControl) {
		add(i18n.Errorf("name %q contains a control character", j.Name))
	}
	switch {
	case j.Direction == "":
		add(i18n.Errorf("direction is required (%s)", quoted(directions)))
	case !slices.Contains(directions, j.Direction):
		add(i18n.Errorf("direction %q is invalid (%s)", j.Direction, quoted(directions)))
	case j.Direction == DirRecv && j.PostAction == PostMove:
		add(i18n.Errorf("post_action: move is only supported for send; use none or delete for recv"))
	}

	validateLocal(j, add)
	validateRemote(j, add)
	validateTransfer(j, add)
	validateScanning(j, add)
	validateLog(j.Log, "log", add)
}

// addFunc collects one problem. Every check takes it so that a configuration
// with several mistakes reports all of them at once.
type addFunc func(err error)

func validateLocal(c *Job, add addFunc) {
	switch fi, err := os.Stat(c.Local.Path); {
	case c.Local.Path == "":
		add(i18n.Errorf("local.path is required"))
	case err != nil:
		add(i18n.Errorf("local.path %q: %v", c.Local.Path, err))
	case !fi.IsDir():
		add(i18n.Errorf("local.path %q is not a directory", c.Local.Path))
	}
}

func validateRemote(c *Job, add addFunc) {
	if c.Remote.Path == "" {
		add(i18n.Errorf("remote.path is required"))
	}
	if c.Remote.Port < 0 || c.Remote.Port > 65535 {
		add(i18n.Errorf("remote.port %d is out of range", c.Remote.Port))
	}
	// Checked for every protocol: a limit on a local copy is a limit on the
	// disk, or on the network share mounted there.
	if !validBandwidth(c.Remote.BandwidthLimitMiBs) {
		add(i18n.Errorf("remote.bandwidth_limit_mibs must be 0 or >= %v", MinBandwidthLimitMiBs))
	}

	validateTLS(c, add)

	switch {
	case c.Remote.Protocol == "":
		add(i18n.Errorf("remote.protocol is required (%s)", quoted(protocols)))
	case !slices.Contains(protocols, c.Remote.Protocol):
		add(i18n.Errorf("remote.protocol %q is invalid (%s)", c.Remote.Protocol, quoted(protocols)))
	case c.Remote.Protocol == ProtocolSMB:
		// The share is the one thing no credential store can supply.
		if c.Remote.Share == "" {
			add(i18n.Errorf("remote.share is required for protocol smb"))
		}
	case c.Remote.Protocol == ProtocolLocal:
		validateLocalRemote(c, add)
		return
	}

	if c.Remote.Host == "" {
		add(i18n.Errorf("remote.host is required"))
	}
	if c.Remote.ConnectTimeout <= 0 {
		add(i18n.Errorf("remote.connect_timeout must be > 0"))
	}
	if c.Remote.IOTimeout < 0 {
		add(i18n.Errorf("remote.io_timeout must be >= 0 (0 turns it off)"))
	}
}

// validateTLS refuses the TLS settings on a protocol other than ftps, rather
// than ignoring them. Whoever writes implicit_tls or ca_file means the
// connection to be encrypted, and a job with protocol ftp would send the
// password in the clear without a word.
func validateTLS(c *Job, add addFunc) {
	if c.Remote.Protocol == ProtocolFTPS {
		return
	}
	for _, unused := range []struct {
		name string
		set  bool
	}{
		{"implicit_tls", c.Remote.ImplicitTLS},
		{"ca_file", c.Remote.CAFile != ""},
	} {
		if unused.set {
			add(i18n.Errorf("remote.%s is only used with protocol ftps", unused.name))
		}
	}
}

// validBandwidth reports whether l is 0, for no limit, or a finite rate of at
// least [MinBandwidthLimitMiBs]. NaN is neither.
func validBandwidth(l float64) bool {
	return l == 0 || (l >= MinBandwidthLimitMiBs && !math.IsInf(l, 1))
}

// validateLocalRemote checks the far side of a copy between two directories on
// this machine.
//
// Settings that only mean something over a network are rejected rather than
// ignored: a job that names a host or a password for a directory on its own
// disk is not the job its author thought they were writing.
func validateLocalRemote(c *Job, add addFunc) {
	for _, unused := range []struct {
		name string
		set  bool
	}{
		{"host", c.Remote.Host != ""},
		{"port", c.Remote.Port != 0},
		{"user", c.Remote.User != ""},
		{"password", c.Remote.Password.IsSet()},
		{"share", c.Remote.Share != ""},
	} {
		if unused.set {
			add(i18n.Errorf("remote.%s is not used with protocol local", unused.name))
		}
	}

	if fi, err := os.Stat(c.Remote.Path); err == nil && !fi.IsDir() {
		add(i18n.Errorf("remote.path %q is not a directory", c.Remote.Path))
	}

	// Two directories where one contains the other would transfer a file into
	// the place it is scanned from, and with recursive: true keep copying the
	// copies. The same directory on both sides is the same mistake written
	// more briefly.
	if c.Local.Path == "" || c.Remote.Path == "" {
		return
	}
	switch inside, err := isInside(c.Local.Path, c.Remote.Path); {
	case err != nil:
		add(i18n.Errorf("remote.path %q: %v", c.Remote.Path, err))
	case inside:
		add(i18n.Errorf("remote.path %q is inside local.path %q: the two sides of a transfer must be separate directories",
			c.Remote.Path, c.Local.Path))
	}
	switch inside, err := isInside(c.Remote.Path, c.Local.Path); {
	case err != nil:
		add(i18n.Errorf("local.path %q: %v", c.Local.Path, err))
	case inside:
		add(i18n.Errorf("local.path %q is inside remote.path %q: the two sides of a transfer must be separate directories",
			c.Local.Path, c.Remote.Path))
	}
}

func validateTransfer(c *Job, add addFunc) {
	if !slices.Contains(verifications, c.Verify) {
		add(i18n.Errorf("verify %q is invalid (%s)", c.Verify, quoted(verifications)))
	}
	if !slices.Contains(onExistsModes, c.OnExists) {
		add(i18n.Errorf("on_exists %q is invalid (%s)", c.OnExists, quoted(onExistsModes)))
	}
	if !slices.Contains(postActions, c.PostAction) {
		add(i18n.Errorf("post_action %q is invalid (%s)", c.PostAction, quoted(postActions)))
	}

	if c.PostAction == PostMove {
		switch inside, err := isInside(c.Local.Path, c.MoveTo); {
		case c.MoveTo == "":
			add(i18n.Errorf("move_to is required when post_action is move"))
		case err != nil:
			add(i18n.Errorf("move_to %q: %v", c.MoveTo, err))
		case inside:
			add(i18n.Errorf("move_to %q must not be inside local.path %q: moved files would be picked up again on the next cycle",
				c.MoveTo, c.Local.Path))
		}
	}

	if c.RemoveEmptyDirs && c.PostAction == PostNone {
		add(i18n.Errorf("remove_empty_dirs needs post_action delete or move: with none the source files stay where they are, so no directory ever becomes empty"))
	}
	validateSync(c, add)

	if c.Retry.MaxAttempts < 1 {
		add(i18n.Errorf("retry.max_attempts must be >= 1 (1 disables retrying)"))
	}
	if c.Retry.Interval < 0 {
		add(i18n.Errorf("retry.interval must be >= 0"))
	}
	// Written so that NaN fails it too, and with infinity — both reachable
	// as ${NAME} set to nan or inf — ruled out on its own.
	if !(c.Retry.Backoff >= 1) || math.IsInf(c.Retry.Backoff, 1) {
		add(i18n.Errorf("retry.backoff must be >= 1"))
	}
}

// validateSync checks the settings that keep the receiving side a copy of the
// sending side. Both compare the two sides as they stand, so neither has
// anything to compare once the source is deleted or moved away.
func validateSync(c *Job, add addFunc) {
	if c.PostAction.ConsumesSource() {
		if c.OnExists == OnExistsUpdate {
			add(i18n.Errorf("on_exists: update needs post_action none: it keeps a copy in step with its source, and a source deleted or moved once sent leaves nothing to keep in step with"))
		}
		if c.DeleteExtraneous {
			add(i18n.Errorf("delete_extraneous needs post_action none: a source deleted or moved once sent would have its copy deleted on the next cycle"))
		}
	}
	switch {
	case c.MaxDelete < 0:
		add(i18n.Errorf("max_delete must be >= 0 (0 means no limit)"))
	case c.MaxDelete > 0 && !c.DeleteExtraneous:
		add(i18n.Errorf("max_delete limits delete_extraneous, which is not set"))
	}
}

func validateScanning(c *Job, add addFunc) {
	if c.MaxFileSizeMB < 0 {
		add(i18n.Errorf("max_file_size_mb must be >= 0"))
	}
	if c.Workers < 1 {
		add(i18n.Errorf("workers must be >= 1"))
	}
	if c.PollInterval <= 0 {
		add(i18n.Errorf("poll_interval must be > 0"))
	}
	if c.Schedule != "" {
		if _, err := schedule.Parse(c.Schedule); err != nil {
			add(i18n.Errorf("schedule %q cannot be used: %w", c.Schedule, err))
		}
	}
	if c.StableDuration < 0 {
		add(i18n.Errorf("stable_duration must be >= 0"))
	}
	validatePatterns("include", c.Include, add)
	validatePatterns("exclude", c.Exclude, add)
}

// validatePatterns refuses a pattern that is not well formed. It would match no
// name at all: as an include it leaves the job nothing to send, and as an
// exclude it lets through what it was written to keep back.
func validatePatterns(key string, patterns []string, add addFunc) {
	for _, p := range patterns {
		// Match reads the whole pattern whatever the name is, so an empty one
		// is enough to find out.
		if _, err := path.Match(p, ""); err != nil {
			add(i18n.Errorf("%s: %q is not a valid pattern: a set of characters is written [0-9], and \\ goes before a character that stands for itself, as in \\[", key, p))
		}
	}
}

func validateLog(l Log, key string, add addFunc) {
	if !slices.Contains(rotations, l.Rotation) {
		add(i18n.Errorf("%s.rotation %q is invalid (%s)", key, l.Rotation, quoted(rotations)))
	}
	if _, err := ParseLevel(l.Level); err != nil {
		add(i18n.Errorf("%s.level: %v", key, err))
	}
	for _, f := range l.Fields {
		if !slices.Contains(SelectableLogFields, strings.ToLower(strings.TrimSpace(f))) {
			add(i18n.Errorf("%s.fields: %q is not a field (%s)", key, f, strings.Join(SelectableLogFields, " | ")))
		}
	}
	for _, limit := range []struct {
		name  string
		value int
	}{
		{"max_size_mb", l.MaxSizeMB},
		{"max_backups", l.MaxBackups},
		{"max_age_days", l.MaxAgeDays},
	} {
		if limit.value < 0 {
			add(i18n.Errorf("%s.%s must be >= 0", key, limit.name))
		}
	}
}

// Warnings returns non-fatal remarks about a job worth logging at startup.
func Warnings(c *Job) []i18n.Message {
	var w []i18n.Message
	if c.StableDuration == 0 {
		w = append(w, i18n.Msg("stable_duration is 0: files that are still being written may be transferred"))
	}
	if c.Remote.InsecureSkipHostKeyCheck {
		w = append(w, i18n.Msg("insecure_skip_host_key_check is enabled: the remote host key is not verified"))
	}
	if c.RemoveEmptyDirs && !c.Recursive {
		w = append(w, i18n.Msg("remove_empty_dirs has nothing to do without recursive: only subdirectories are removed, and without recursion none are visited"))
	}
	if c.DeleteExtraneous && c.MaxDelete == 0 {
		w = append(w, i18n.Msg("delete_extraneous has no max_delete: a source that only looks empty, an unmounted disk say, would have everything at the destination deleted"))
	}
	return w
}

// MatchesAny reports whether name, a base name, matches one of patterns.
func MatchesAny(patterns []string, name string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool {
		// The only error is a malformed pattern, which Validate refuses.
		ok, err := path.Match(p, name)
		return err == nil && ok
	})
}

// isInside reports whether child is parent or lives underneath it, comparing
// names as file names are compared on this machine.
func isInside(parent, child string) (bool, error) {
	if parent == "" || child == "" {
		return false, nil
	}
	ap, err := filepath.Abs(parent)
	if err != nil {
		return false, err
	}
	ac, err := filepath.Abs(child)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(PathKey(ap), PathKey(ac))
	if err != nil {
		// Different volumes on Windows: definitely not inside.
		return false, nil
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)), nil
}

// namesBelow is the name of each directory on the way from parent to child,
// and child's own, or false when child is not inside parent. It is empty when
// they are the same.
func namesBelow(parent, child string) ([]string, bool) {
	if inside, err := isInside(parent, child); err != nil || !inside {
		return nil, false
	}
	names := func(p string) []string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return strings.FieldsFunc(filepath.ToSlash(p), func(r rune) bool { return r == '/' })
	}
	return names(child)[len(names(parent)):], true
}
