package config

import (
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// writeConfig writes a configuration file and returns its path.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "goft.yaml")
	if err := os.WriteFile(p, []byte(asJob(body)), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// asJob writes the settings of one job, given as they would stand on their
// own, as the single item of a jobs list, with a name and a direction unless
// the settings give their own.
func asJob(body string) string {
	var b strings.Builder
	b.WriteString("jobs:\n  - ")
	first := true
	item := func(line string) {
		if first {
			b.WriteString(line + "\n")
			first = false
			return
		}
		b.WriteString("    " + line + "\n")
	}
	if !regexp.MustCompile(`(?m)^name:`).MatchString(body) {
		item("name: job")
	}
	if !regexp.MustCompile(`(?m)^direction:`).MatchString(body) {
		item("direction: send")
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) != "" {
			item(line)
		}
	}
	return b.String()
}

// loadJob loads a configuration holding one job, and returns the job.
func loadJob(path string) (*Job, error) {
	cfg, err := Load(path)
	if err != nil {
		return nil, err
	}
	if len(cfg.Jobs) != 1 {
		return nil, fmt.Errorf("%d jobs, want 1", len(cfg.Jobs))
	}
	return cfg.Jobs[0], nil
}

// validate checks one job the way Validate checks it as part of a
// configuration.
func validate(j *Job) error {
	return Validate(&Config{
		SourceFile: "goft.yaml",
		Service:    Service{Log: Log{Level: "info", Rotation: RotationSize}},
		Jobs:       []*Job{j},
	})
}

func TestLoadAppliesDefaultsAndExpandsEnv(t *testing.T) {
	t.Setenv("GOFT_TEST_PASSWORD", "s3cret")
	local := t.TempDir()

	p := writeConfig(t, `
local:
  path: `+local+`
remote:
  protocol: sftp
  host: example
  path: /upload
  password: ${GOFT_TEST_PASSWORD}
`)
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}

	if got := string(cfg.Remote.Password); got != "s3cret" {
		t.Errorf("password = %q, want the expanded environment value", got)
	}
	if cfg.Verify != VerifyHash {
		t.Errorf("verify = %q, want the hash default", cfg.Verify)
	}
	if cfg.Workers != 1 {
		t.Errorf("workers = %d, want the default 1", cfg.Workers)
	}
	if !cfg.Enabled {
		t.Error("enabled = false, want a job enabled unless it says otherwise")
	}
	if cfg.PollInterval.Seconds() != 5 {
		t.Errorf("poll_interval = %v, want the 5s default", cfg.PollInterval)
	}
}

func TestSecretNeverFormatsItself(t *testing.T) {
	s := Secret("hunter2")
	if got := s.String(); strings.Contains(got, "hunter2") {
		t.Errorf("String() = %q, want the value masked", got)
	}
	if got := s.LogValue().String(); strings.Contains(got, "hunter2") {
		t.Errorf("LogValue() = %q, want the value masked", got)
	}
	if string(s) != "hunter2" {
		t.Error("the underlying value must still be readable via a conversion")
	}
}

func TestValidateRejectsMoveToInsideSource(t *testing.T) {
	local := t.TempDir()
	cfg := validJob(local)
	cfg.PostAction = PostMove
	cfg.MoveTo = filepath.Join(local, "done")

	err := validate(cfg)
	if err == nil {
		t.Fatal("move_to inside local.path must be rejected: moved files would be transferred again forever")
	}
	if !strings.Contains(err.Error(), "move_to") {
		t.Errorf("error = %v, want it to name move_to", err)
	}
}

func TestValidateAcceptsMoveToOutsideSource(t *testing.T) {
	local := t.TempDir()
	cfg := validJob(local)
	cfg.PostAction = PostMove
	cfg.MoveTo = t.TempDir()

	if err := validate(cfg); err != nil {
		t.Fatalf("validate() = %v, want nil", err)
	}
}

func TestValidateReportsEveryProblemAtOnce(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.Verify = "sha256"
	cfg.OnExists = "replace"
	cfg.Workers = 0

	err := validate(cfg)
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"verify", "on_exists", "workers"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s; all problems should be reported together", err, want)
		}
	}
}

func TestValidateRejectsMoveOnRecv(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.PostAction = PostMove
	cfg.MoveTo = t.TempDir()
	cfg.Direction = DirRecv
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "only supported for send") {
		t.Errorf("validate() = %v, want move refused for recv", err)
	}
	cfg.Direction = DirSend
	if err := validate(cfg); err != nil {
		t.Errorf("validate() = %v, want move accepted for send", err)
	}
}

func TestValidateRequiresTheSMBShare(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.Remote.Protocol = ProtocolSMB

	err := validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "share") {
		t.Fatalf("validate() = %v, want the missing share reported", err)
	}
	// The credentials are not required here: a Credential Manager entry may
	// supply them, which is only known once the connection is resolved.
	for _, notWanted := range []string{"remote.user is required", "remote.password is required"} {
		if strings.Contains(fmt.Sprint(err), notWanted) {
			t.Errorf("error %q rejects credentials that a store could still provide", err)
		}
	}
}

func TestRetryDefaultsAndBackoff(t *testing.T) {
	local := t.TempDir()
	p := writeConfig(t, "local:\n  path: "+local+"\nremote:\n  protocol: sftp\n  host: h\n  path: /p\n")
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Retry.MaxAttempts != 3 {
		t.Errorf("retry.max_attempts = %d, want the default 3", cfg.Retry.MaxAttempts)
	}

	// 2s, then 4s: the wait grows so a server that needs a moment gets one.
	if got := cfg.Retry.Wait(1); got != 2*time.Second {
		t.Errorf("Wait(1) = %v, want 2s", got)
	}
	if got := cfg.Retry.Wait(2); got != 4*time.Second {
		t.Errorf("Wait(2) = %v, want 4s", got)
	}
}

func TestEachProtocolHasItsOwnDefaultPort(t *testing.T) {
	for p, want := range map[Protocol]int{ProtocolFTP: 21, ProtocolFTPS: 21, ProtocolSFTP: 22, ProtocolSMB: 445, ProtocolLocal: 0} {
		if got := p.DefaultPort(); got != want {
			t.Errorf("%s.DefaultPort() = %d, want %d", p, got, want)
		}
		if got := (Remote{Protocol: p}).DefaultPort(); got != want {
			t.Errorf("a %s remote's DefaultPort() = %d, want %d", p, got, want)
		}
	}
}

func TestImplicitFTPSListensOnItsOwnPort(t *testing.T) {
	if got := (Remote{Protocol: ProtocolFTPS, ImplicitTLS: true}).DefaultPort(); got != 990 {
		t.Errorf("DefaultPort() = %d, want 990", got)
	}
}

func TestOnlyDeleteAndMoveTakeTheSourceAway(t *testing.T) {
	for a, want := range map[PostAction]bool{PostNone: false, "": false, PostDelete: true, PostMove: true} {
		if got := a.ConsumesSource(); got != want {
			t.Errorf("%q.ConsumesSource() = %v, want %v", a, got, want)
		}
	}
}

func TestARetryWaitTooLongToHoldStaysTheLongest(t *testing.T) {
	// 5s doubled 31 times is past what a time.Duration holds. Converted as it
	// was, it came out negative, and the retry went ahead at once.
	r := Retry{MaxAttempts: 40, Interval: 5 * time.Second, Backoff: 2}
	if got := r.Wait(31); got != 5*time.Second<<30 {
		t.Errorf("Wait(31) = %v, want %v", got, 5*time.Second<<30)
	}
	for _, attempt := range []int{32, 40, 1000} {
		if got := r.Wait(attempt); got != math.MaxInt64 {
			t.Errorf("Wait(%d) = %v, want the longest wait there is", attempt, got)
		}
	}
	// Validation refuses these, but a wait is never shorter for them.
	for _, backoff := range []float64{math.Inf(1), math.NaN()} {
		r := Retry{Interval: time.Second, Backoff: backoff}
		if got := r.Wait(2); got != math.MaxInt64 {
			t.Errorf("Wait(2) with backoff %v = %v, want the longest wait there is", backoff, got)
		}
	}
}

func TestABackoffFromTheEnvironmentIsStillChecked(t *testing.T) {
	// As with the bandwidth limit, nan and inf only appear once ${NAME} is read.
	for _, value := range []string{"nan", "inf"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("GOFT_TEST_BACKOFF", value)
			p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: sftp
  host: example
  path: /upload
retry:
  backoff: ${GOFT_TEST_BACKOFF}
`)
			cfg, err := loadJob(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "retry.backoff must be >= 1") {
				t.Errorf("validate() = %v, want a backoff of %s refused", err, value)
			}
		})
	}
}

func TestValidateRejectsImpossibleRetrySettings(t *testing.T) {
	for _, tc := range []struct {
		name  string
		retry Retry
	}{
		{"zero attempts", Retry{MaxAttempts: 0, Backoff: 2}},
		{"shrinking backoff", Retry{MaxAttempts: 3, Backoff: 0.5}},
		{"negative interval", Retry{MaxAttempts: 3, Interval: -1, Backoff: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validJob(t.TempDir())
			cfg.Retry = tc.retry
			if err := validate(cfg); err == nil {
				t.Errorf("validate() = nil, want %+v rejected", tc.retry)
			}
		})
	}
}

func TestWarningsFlagZeroStableDuration(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.StableDuration = 0
	got := Warnings(cfg)
	if len(got) == 0 || !strings.Contains(got[0].String(), "stable_duration") {
		t.Errorf("Warnings() = %v, want a remark about stable_duration", got)
	}
}

func validJob(local string) *Job {
	return &Job{
		Name:      "job",
		Direction: DirSend,
		Enabled:   true,
		Local:     Local{Path: local},
		Remote: Remote{
			Protocol:       ProtocolSFTP,
			Host:           "example",
			Path:           "/upload",
			ConnectTimeout: DefaultConnectTimeout,
			IOTimeout:      DefaultIOTimeout,
		},
		Verify:         VerifyHash,
		OnExists:       OnExistsSkip,
		PostAction:     PostNone,
		Workers:        1,
		PollInterval:   5_000_000_000,
		StableDuration: 3_000_000_000,
		Retry:          Retry{MaxAttempts: 3, Interval: 2_000_000_000, Backoff: 2},
		Log:            Log{Level: "info", Rotation: RotationSize},
	}
}

func TestRemoteDescribe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remote Remote
		want   string
	}{
		{"sftp", Remote{Protocol: ProtocolSFTP, Host: "h", Path: "/upload/invoice"}, "sftp://h/upload/invoice"},
		{"ftp", Remote{Protocol: ProtocolFTP, Host: "h", Path: "/pub"}, "ftp://h/pub"},
		{"ftps", Remote{Protocol: ProtocolFTPS, Host: "h", Path: "/pub", ImplicitTLS: true}, "ftps://h/pub"},
		// The share is part of where an SMB file actually lives, so a location
		// without it points somewhere else entirely.
		{"smb with share", Remote{Protocol: ProtocolSMB, Host: "h", Share: "shared", Path: "/invoice"}, "smb://h/shared/invoice"},
		{"smb at the share root", Remote{Protocol: ProtocolSMB, Host: "h", Share: "shared", Path: "/"}, "smb://h/shared"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.remote.Describe(); got != tc.want {
				t.Errorf("Describe() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLogFieldsDefaultToTheStandardSet(t *testing.T) {
	cfg := validJob(t.TempDir())

	set := cfg.LogFields(slog.LevelInfo)
	for _, want := range DefaultLogFields {
		if !set.Has(want) {
			t.Errorf("field %q missing from the default set", want)
		}
	}
	// The transfer rate is about performance rather than about what happened,
	// so it joins the default set only when the level asks for detail.
	if set.Has(FieldRateMiBs) {
		t.Error("rate_mibs should not be in the default set at info level")
	}
	if !cfg.LogFields(slog.LevelDebug).Has(FieldRateMiBs) {
		t.Error("rate_mibs should join the default set at debug level")
	}
}

func TestLogFieldsNamedExplicitlyAreExactlyWhatIsWritten(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.Log.Fields = []string{FieldSrc, FieldResult}

	// Naming fields replaces the defaults entirely, including at debug level.
	set := cfg.LogFields(slog.LevelDebug)
	if !set.Has(FieldSrc) || !set.Has(FieldResult) {
		t.Error("the named fields should be selected")
	}
	for _, unwanted := range []string{FieldBytes, FieldHashSrc, FieldRateMiBs} {
		if set.Has(unwanted) {
			t.Errorf("field %q was not named but is selected", unwanted)
		}
	}
}

func TestEmptyLogFieldsSelectsNothing(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.Log.Fields = []string{}

	// An empty list is a deliberate choice and differs from omitting the key.
	if set := cfg.LogFields(slog.LevelInfo); len(set) != 0 {
		t.Errorf("set = %v, want an explicit empty list to select nothing", set)
	}
}

func TestValidateRejectsUnknownLogFields(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.Log.Fields = []string{FieldSrc, "checksum"}

	err := validate(cfg)
	if err == nil {
		t.Fatal("an unknown field name must be rejected rather than silently ignored")
	}
	if !strings.Contains(err.Error(), "checksum") || !strings.Contains(err.Error(), FieldHashSrc) {
		t.Errorf("error = %v, want it to name the offender and list what is valid", err)
	}
}

func localConfig(t *testing.T) *Job {
	t.Helper()
	cfg := validJob(t.TempDir())
	cfg.Remote = Remote{Protocol: ProtocolLocal, Path: t.TempDir()}
	return cfg
}

func TestValidateAcceptsALocalPairWithNoHost(t *testing.T) {
	// A directory on this machine has nothing to connect to, so requiring a
	// host would mean inventing one.
	if err := validate(localConfig(t)); err != nil {
		t.Fatalf("validate() = %v, want a local pair to be accepted", err)
	}
}

func TestValidateRejectsNetworkSettingsOnALocalPair(t *testing.T) {
	// Ignoring them would leave the author believing the job authenticates as
	// somebody, or reaches another machine.
	for _, tc := range []struct {
		field string
		set   func(*Remote)
	}{
		{"host", func(r *Remote) { r.Host = "fileserver" }},
		{"port", func(r *Remote) { r.Port = 22 }},
		{"user", func(r *Remote) { r.User = "uploader" }},
		{"password", func(r *Remote) { r.Password = Secret("s3cret") }},
		{"share", func(r *Remote) { r.Share = "shared" }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			cfg := localConfig(t)
			tc.set(&cfg.Remote)

			err := validate(cfg)
			if err == nil || !strings.Contains(err.Error(), "remote."+tc.field) {
				t.Fatalf("validate() = %v, want remote.%s reported as unused", err, tc.field)
			}
		})
	}
}

func TestValidateRejectsOverlappingLocalDirectories(t *testing.T) {
	// Transferring into the directory being scanned copies the copies, which
	// with recursive: true never stops.
	root := t.TempDir()
	nested := filepath.Join(root, "done")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name          string
		local, remote string
	}{
		{"destination inside source", root, nested},
		{"source inside destination", nested, root},
		{"the same directory twice", root, root},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validJob(tc.local)
			cfg.Remote = Remote{Protocol: ProtocolLocal, Path: tc.remote}

			if err := validate(cfg); err == nil {
				t.Fatal("want the two sides reported as overlapping")
			}
		})
	}
}

func TestValidateRejectsALocalPathThatIsNotADirectory(t *testing.T) {
	cfg := localConfig(t)
	file := filepath.Join(t.TempDir(), "invoice.csv")
	if err := os.WriteFile(file, []byte("id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Remote.Path = file

	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("validate() = %v, want the file reported", err)
	}
}

func TestRemoteDescribeRendersALocalPathAsItself(t *testing.T) {
	// A directory on this machine is clearer as itself than dressed up as a
	// URL, and it is made absolute so the console names a place a reader can go
	// to whatever directory the command ran from.
	dir := t.TempDir()
	if got := (Remote{Protocol: ProtocolLocal, Path: dir}).Describe(); got != dir {
		t.Errorf("Describe() = %q, want %q", got, dir)
	}
	if got := (Remote{Protocol: ProtocolLocal, Path: "backup"}).Describe(); !filepath.IsAbs(got) {
		t.Errorf("Describe() = %q, want an absolute path", got)
	}
}

func TestValidateRejectsPruningWithoutAPostAction(t *testing.T) {
	// With post_action: none the source files stay where they are, so no
	// directory ever becomes empty and the setting would quietly do nothing.
	cfg := validJob(t.TempDir())
	cfg.RemoveEmptyDirs = true
	cfg.PostAction = PostNone

	err := validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "remove_empty_dirs") {
		t.Fatalf("validate() = %v, want remove_empty_dirs reported", err)
	}

	cfg.PostAction = PostDelete
	if err := validate(cfg); err != nil {
		t.Errorf("validate() = %v, want delete to be accepted", err)
	}
}

func TestWarningsFlagPruningWithoutRecursion(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.RemoveEmptyDirs = true
	cfg.PostAction = PostDelete
	cfg.Recursive = false

	var found bool
	for _, w := range Warnings(cfg) {
		if strings.Contains(w.String(), "remove_empty_dirs") {
			found = true
		}
	}
	if !found {
		// Only subdirectories are ever removed, and without recursion none are
		// visited, so the setting is a no-op worth saying out loud.
		t.Errorf("Warnings() = %v, want the no-op reported", Warnings(cfg))
	}

	cfg.Recursive = true
	for _, w := range Warnings(cfg) {
		if strings.Contains(w.String(), "remove_empty_dirs") {
			t.Errorf("warning %q should not appear with recursion on", w)
		}
	}
}

func TestLoadResolvesRelativePathsAgainstTheFile(t *testing.T) {
	// A service is started from a directory nobody chose — systemd starts it
	// from / — so a relative path means what it says relative to the file it
	// is written in, wherever goft was started from.
	p := writeConfig(t, `
local:
  path: out
remote:
  protocol: local
  path: backup
post_action: move
move_to: done
log:
  path: logs/goft.log
`)
	t.Chdir(t.TempDir())
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(p)
	for name, got := range map[string]string{
		"local.path":  cfg.Local.Path,
		"remote.path": cfg.Remote.Path,
		"move_to":     cfg.MoveTo,
		"log.path":    cfg.Log.Path,
	} {
		if !filepath.IsAbs(got) || !strings.HasPrefix(got, dir) {
			t.Errorf("%s = %q, want it resolved against %s", name, got, dir)
		}
	}
}

func TestLoadReadsAnFTPSJob(t *testing.T) {
	p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: ftps
  host: example
  path: /upload
  implicit_tls: true
  ca_file: certs/ca.pem
`)
	t.Chdir(t.TempDir())
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote.Protocol != ProtocolFTPS || !cfg.Remote.ImplicitTLS {
		t.Errorf("remote = %s with implicit_tls %v, want ftps with implicit TLS", cfg.Remote.Protocol, cfg.Remote.ImplicitTLS)
	}
	// Like every other file goft reads, relative to the file it is named in.
	if want := filepath.Join(filepath.Dir(p), "certs", "ca.pem"); cfg.Remote.CAFile != want {
		t.Errorf("ca_file = %q, want %q", cfg.Remote.CAFile, want)
	}
}

func TestLoadLeavesARemotePathAlone(t *testing.T) {
	// A server's path is the server's business; it is not relative to anything
	// on this machine.
	p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: sftp
  host: example
  path: upload/invoice
`)
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote.Path != "upload/invoice" {
		t.Errorf("remote.path = %q, want it as written", cfg.Remote.Path)
	}
}

func TestTheExampleConfigurationLoads(t *testing.T) {
	// goft.example.yaml is what people copy. It has to parse, decode and, the
	// paths it names aside, validate — and it must leave log.fields out, so
	// that a copy of it writes the full set.
	cfg, err := Load(filepath.Join("..", "..", "goft.example.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Jobs) == 0 {
		t.Fatal("the example has no job")
	}
	for _, j := range cfg.Jobs {
		if j.Log.Fields != nil {
			t.Errorf("job %s: log.fields = %v, want it left out so the full set applies", j.Name, j.Log.Fields)
		}
		// Point the paths at directories that exist; everything else is as
		// written.
		j.Local.Path = t.TempDir()
		j.MoveTo = t.TempDir()
	}
	if err := Validate(cfg); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

func TestTimeoutsDefaultAndValidate(t *testing.T) {
	p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: sftp
  host: example
  path: /upload
`)
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote.ConnectTimeout != DefaultConnectTimeout || cfg.Remote.IOTimeout != DefaultIOTimeout {
		t.Errorf("timeouts = %v / %v, want the defaults", cfg.Remote.ConnectTimeout, cfg.Remote.IOTimeout)
	}

	cfg.Remote.IOTimeout = 0
	if err := validate(cfg); err != nil {
		t.Errorf("io_timeout: 0 should turn the check off, got %v", err)
	}
	cfg.Remote.ConnectTimeout = 0
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "connect_timeout") {
		t.Errorf("validate() = %v, want connect_timeout: 0 refused", err)
	}
	cfg.Remote.ConnectTimeout, cfg.Remote.IOTimeout = time.Second, -time.Second
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "io_timeout") {
		t.Errorf("validate() = %v, want a negative io_timeout refused", err)
	}
}

func TestABandwidthLimitIsOffUnlessSet(t *testing.T) {
	p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: sftp
  host: example
  path: /upload
`)
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote.BandwidthLimitMiBs != 0 {
		t.Errorf("bandwidth_limit_mibs = %v, want 0 for no limit", cfg.Remote.BandwidthLimitMiBs)
	}

	for _, limit := range []float64{0, MinBandwidthLimitMiBs, 0.5, 100} {
		cfg.Remote.BandwidthLimitMiBs = limit
		if err := validate(cfg); err != nil {
			t.Errorf("bandwidth_limit_mibs: %v refused: %v", limit, err)
		}
	}
}

func TestABandwidthLimitMayBeAFractionOrComeFromTheEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		env         string
		want        float64
	}{
		{"whole", "10", "", 10},
		{"fraction", "0.5", "", 0.5},
		{"from the environment", "${GOFT_TEST_BANDWIDTH}", "2.5", 2.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv("GOFT_TEST_BANDWIDTH", tc.env)
			}
			p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: local
  path: `+t.TempDir()+`
  bandwidth_limit_mibs: `+tc.value+`
`)
			cfg, err := loadJob(p)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Remote.BandwidthLimitMiBs != tc.want {
				t.Errorf("bandwidth_limit_mibs = %v, want %v", cfg.Remote.BandwidthLimitMiBs, tc.want)
			}
		})
	}
}

func TestABandwidthLimitFromTheEnvironmentIsStillChecked(t *testing.T) {
	// The schema sees ${NAME}, not the value, so an infinite rate only shows up
	// once the environment has been read.
	t.Setenv("GOFT_TEST_BANDWIDTH", "inf")
	p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: sftp
  host: example
  path: /upload
  bandwidth_limit_mibs: ${GOFT_TEST_BANDWIDTH}
`)
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "bandwidth_limit_mibs") {
		t.Errorf("validate() = %v, want an infinite bandwidth_limit_mibs refused", err)
	}
}

func TestTheSSHAgentIsOnUnlessTurnedOff(t *testing.T) {
	p := writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: sftp
  host: example
  path: /upload
`)
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Remote.SSHAgentEnabled() || cfg.Remote.SSHAgent != "" {
		t.Errorf("use_ssh_agent = %v, ssh_agent = %q; want the agent used, found as ssh finds it",
			cfg.Remote.SSHAgentEnabled(), cfg.Remote.SSHAgent)
	}

	p = writeConfig(t, `
local:
  path: `+t.TempDir()+`
remote:
  protocol: sftp
  host: example
  path: /upload
  use_ssh_agent: false
  ssh_agent: /run/agent.sock
`)
	cfg, err = loadJob(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote.SSHAgentEnabled() || cfg.Remote.SSHAgent != "/run/agent.sock" {
		t.Errorf("use_ssh_agent = %v, ssh_agent = %q; want both read as written",
			cfg.Remote.SSHAgentEnabled(), cfg.Remote.SSHAgent)
	}
}

func TestCaseInsensitiveIsLeftUnsetUnlessWritten(t *testing.T) {
	base := `
local:
  path: ` + t.TempDir() + `
remote:
  protocol: sftp
  host: example
  path: /upload
`
	cfg, err := loadJob(writeConfig(t, base))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote.CaseInsensitive != nil {
		t.Errorf("case_insensitive = %v, want it unset so the protocol decides", *cfg.Remote.CaseInsensitive)
	}

	for _, value := range []bool{true, false} {
		cfg, err := loadJob(writeConfig(t, base+"  case_insensitive: "+strconv.FormatBool(value)+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Remote.CaseInsensitive == nil || *cfg.Remote.CaseInsensitive != value {
			t.Errorf("case_insensitive: %v was read as %v", value, cfg.Remote.CaseInsensitive)
		}
	}
}

func TestWarningsFlagDeletionWithoutALimit(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.DeleteExtraneous = true
	has := func() bool {
		for _, w := range Warnings(cfg) {
			if strings.Contains(w.String(), "delete_extraneous has no max_delete") {
				return true
			}
		}
		return false
	}
	if !has() {
		t.Errorf("Warnings() = %v, want deletion without a limit pointed out", Warnings(cfg))
	}
	cfg.MaxDelete = 100
	if has() {
		t.Error("the warning stays with max_delete set")
	}
}

func TestValidateRejectsMalformedPatterns(t *testing.T) {
	cfg := validJob(t.TempDir())

	for _, bad := range []string{"[a", "a[", "*[", "[]", "[a-]", `a\`} {
		cfg.Include, cfg.Exclude = []string{"*.csv", bad}, nil
		if err := validate(cfg); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("include: %q is not a valid pattern", bad)) {
			t.Errorf("include %q: validate() = %v, want it refused by name", bad, err)
		}
		cfg.Include, cfg.Exclude = nil, []string{bad, "*.tmp"}
		if err := validate(cfg); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("exclude: %q is not a valid pattern", bad)) {
			t.Errorf("exclude %q: validate() = %v, want it refused by name", bad, err)
		}
	}

	// Every bad pattern is reported, not only the first.
	cfg.Include, cfg.Exclude = []string{"[a", "[b"}, []string{"[c"}
	if err := validate(cfg); err == nil || strings.Count(err.Error(), "is not a valid pattern") != 3 {
		t.Errorf("validate() = %v, want all three patterns named", err)
	}

	cfg.Include = []string{"*", "*.csv", "report_[0-9][0-9].csv", "[^.]*", "data?.txt", `\[draft\]*`, "請求書*.csv"}
	cfg.Exclude = []string{"*.tmp", "*.part", ".*"}
	if err := validate(cfg); err != nil {
		t.Errorf("validate() = %v, want well-formed patterns accepted", err)
	}
}

const scheduledBody = `
local:
  path: /data
remote:
  protocol: sftp
  host: example
  path: /upload
schedule: `

func TestLoadReadsASchedule(t *testing.T) {
	t.Setenv("GOFT_TEST_HOUR", "2")
	j, err := loadJob(writeConfig(t, scheduledBody+`"0 ${GOFT_TEST_HOUR} * * 1-5"`+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Schedule != "0 2 * * 1-5" {
		t.Errorf("Schedule = %q", j.Schedule)
	}
	// The record says when the job runs, and not an interval that it does not
	// go by.
	group := record(t, j)
	if group["schedule"] != "0 2 * * 1-5" {
		t.Errorf("schedule recorded as %v", group["schedule"])
	}
	if v, ok := group["poll_interval"]; ok {
		t.Errorf("poll_interval recorded as %v for a job with a schedule", v)
	}
}

// A schedule that comes out empty must not turn a nightly job into one that
// runs every five seconds.
func TestLoadRefusesAScheduleThatComesOutEmpty(t *testing.T) {
	t.Setenv("GOFT_TEST_WHEN", "")
	for _, value := range []string{"${GOFT_TEST_WHEN}", `"  "`} {
		_, err := loadJob(writeConfig(t, scheduledBody+value+"\n"))
		if err == nil || !strings.Contains(err.Error(), "schedule must not be empty") {
			t.Errorf("schedule: %s: Load() = %v, want it refused", value, err)
		}
	}
}

func TestEveryScheduleTheSchemaShowsIsOneGoftTakes(t *testing.T) {
	setting := node(t, schemaDoc(t), "definitions", "job", "properties", "schedule")
	examples, _ := setting["examples"].([]any)
	if len(examples) == 0 {
		t.Fatal("the schema shows no examples of a schedule")
	}
	for _, e := range examples {
		j := validJob(t.TempDir())
		j.Schedule = e.(string)
		if err := Validate(configOf(j)); err != nil {
			t.Errorf("%v: %v", e, err)
		}
	}
}
