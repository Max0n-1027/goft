package config

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
)

// record logs cfg and returns the decoded configuration group.
func record(t *testing.T, cfg *Job) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("starting", "config", cfg)

	var out map[string]any
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("the record is not JSON: %v\n%s", err, buf.String())
	}
	group, ok := out["config"].(map[string]any)
	if !ok {
		t.Fatalf("no config group in %v", out)
	}
	return group
}

func TestConfigRecordNeverCarriesASecret(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.Remote.Password = Secret("hunter2")
	cfg.Remote.PrivateKeyPassphrase = Secret("open sesame")

	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("starting", "config", cfg)

	// Searching the whole line rather than the fields, because a leak anywhere
	// in the record is a leak.
	for _, secret := range []string{"hunter2", "open sesame"} {
		if strings.Contains(buf.String(), secret) {
			t.Errorf("the record leaks %q:\n%s", secret, buf.String())
		}
	}
	remote := record(t, cfg)["remote"].(map[string]any)
	if remote["password"] != redacted {
		t.Errorf("password = %v, want it reported as set but masked", remote["password"])
	}
}

func TestConfigRecordOmitsSecretsThatWereNeverSet(t *testing.T) {
	cfg := validJob(t.TempDir())

	remote := record(t, cfg)["remote"].(map[string]any)
	if _, ok := remote["password"]; ok {
		t.Error("a password that was never configured should not appear at all")
	}
}

func TestConfigRecordMakesPathsAbsolute(t *testing.T) {
	dir := t.TempDir()
	cfg := validJob(dir)
	cfg.Local.Path = "./out"
	cfg.MoveTo = "./done"
	cfg.SourceFile = filepath.Join(dir, "job.yaml")

	group := record(t, cfg)
	local := group["local"].(map[string]any)

	// A relative path tells a reader nothing months later, since the working
	// directory the command ran from is long gone.
	for key, got := range map[string]any{"local.path": local["path"], "move_to": group["move_to"]} {
		if !filepath.IsAbs(got.(string)) {
			t.Errorf("%s = %q, want an absolute path", key, got)
		}
	}
}

func TestConfigRecordShowsTheTLSSettings(t *testing.T) {
	cfg := validJob(t.TempDir())
	remote := record(t, cfg)["remote"].(map[string]any)
	for _, key := range []string{"implicit_tls", "ca_file"} {
		if _, ok := remote[key]; ok {
			t.Errorf("%s should appear only when it was set", key)
		}
	}

	cfg.Remote.Protocol, cfg.Remote.ImplicitTLS, cfg.Remote.CAFile = ProtocolFTPS, true, "ca.pem"
	remote = record(t, cfg)["remote"].(map[string]any)
	if remote["implicit_tls"] != true {
		t.Errorf("implicit_tls = %v, want true", remote["implicit_tls"])
	}
	if got, _ := remote["ca_file"].(string); !filepath.IsAbs(got) {
		t.Errorf("ca_file = %q, want an absolute path", got)
	}
}

func TestConfigRecordLeavesTildePathsAlone(t *testing.T) {
	cfg := validJob(t.TempDir())
	cfg.Remote.KnownHosts = "~/.ssh/known_hosts"

	remote := record(t, cfg)["remote"].(map[string]any)
	// It is expanded when the connection is made; rewriting it here would
	// report a path that was never configured.
	if remote["known_hosts"] != "~/.ssh/known_hosts" {
		t.Errorf("known_hosts = %v, want it as configured", remote["known_hosts"])
	}
}

func TestConfigRecordIncludesDefaultsThatWereNeverWritten(t *testing.T) {
	local := t.TempDir()
	p := writeConfig(t, "local:\n  path: "+local+"\nremote:\n  protocol: sftp\n  host: h\n  path: /p\n")
	cfg, err := loadJob(p)
	if err != nil {
		t.Fatal(err)
	}

	group := record(t, cfg)
	// A setting that was never written still decided what happened, so the
	// record has to show it.
	if group["verify"] != "hash" {
		t.Errorf("verify = %v, want the default recorded", group["verify"])
	}
	if group["workers"] != float64(1) {
		t.Errorf("workers = %v, want the default recorded", group["workers"])
	}
	retry := group["retry"].(map[string]any)
	if retry["max_attempts"] != float64(3) {
		t.Errorf("retry.max_attempts = %v, want the default recorded", retry["max_attempts"])
	}
}

func TestConfigRecordShowsTheSSHAgentSettings(t *testing.T) {
	cfg := validJob(t.TempDir())
	remote := record(t, cfg)["remote"].(map[string]any)
	if _, ok := remote["use_ssh_agent"]; ok {
		t.Error("use_ssh_agent should appear only when the agent was turned off")
	}

	off := false
	cfg.Remote.UseSSHAgent = &off
	cfg.Remote.SSHAgent = `\\.\pipe\openssh-ssh-agent`
	remote = record(t, cfg)["remote"].(map[string]any)
	if remote["use_ssh_agent"] != false {
		t.Errorf("use_ssh_agent = %v, want false recorded", remote["use_ssh_agent"])
	}
	// A pipe is not a file, so it is recorded as written rather than made
	// absolute against the working directory.
	if remote["ssh_agent"] != `\\.\pipe\openssh-ssh-agent` {
		t.Errorf("ssh_agent = %v, want it recorded as written", remote["ssh_agent"])
	}
}

func TestConfigRecordShowsADeclaredCase(t *testing.T) {
	cfg := validJob(t.TempDir())
	remote := record(t, cfg)["remote"].(map[string]any)
	if _, ok := remote["case_insensitive"]; ok {
		t.Error("case_insensitive should appear only when it was set")
	}
	off := false
	cfg.Remote.CaseInsensitive = &off
	remote = record(t, cfg)["remote"].(map[string]any)
	if remote["case_insensitive"] != false {
		t.Errorf("case_insensitive = %v, want false recorded", remote["case_insensitive"])
	}
}

func TestConfigRecordShowsTheBandwidthLimit(t *testing.T) {
	cfg := validJob(t.TempDir())
	// Recorded at 0 too: no limit decided how fast the run went as much as
	// a limit would have.
	remote := record(t, cfg)["remote"].(map[string]any)
	if remote["bandwidth_limit_mibs"] != float64(0) {
		t.Errorf("bandwidth_limit_mibs = %v, want 0 recorded", remote["bandwidth_limit_mibs"])
	}

	cfg.Remote = Remote{Protocol: ProtocolLocal, Path: t.TempDir(), BandwidthLimitMiBs: 0.5}
	remote = record(t, cfg)["remote"].(map[string]any)
	if remote["bandwidth_limit_mibs"] != 0.5 {
		t.Errorf("bandwidth_limit_mibs = %v, want 0.5 recorded for a local copy too", remote["bandwidth_limit_mibs"])
	}
}

func TestConfigRecordShowsWhatKeepsACopyInStep(t *testing.T) {
	cfg := validJob(t.TempDir())
	group := record(t, cfg)
	if group["delete_extraneous"] != false || group["remove_empty_dirs"] != false {
		t.Errorf("record = %v, want both switches recorded off", group)
	}
	if _, ok := group["max_delete"]; ok {
		t.Errorf("max_delete = %v, want it left out while nothing is deleted", group["max_delete"])
	}

	cfg.OnExists, cfg.DeleteExtraneous, cfg.MaxDelete = OnExistsUpdate, true, 50
	group = record(t, cfg)
	if group["on_exists"] != "update" || group["delete_extraneous"] != true || group["max_delete"] != float64(50) {
		t.Errorf("record = %v, want update, delete_extraneous and its limit", group)
	}
}
