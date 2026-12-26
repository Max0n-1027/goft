package cmd

import (
	"bytes"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Max0n-1027/goft/internal/config"
)

// values are the settings of a job without what tells the defaults apart.
func values(settings []config.Setting) map[string]any {
	out := map[string]any{}
	for _, s := range settings {
		if s.Section != nil {
			out[s.Key] = values(s.Section)
			continue
		}
		out[s.Key] = s.Value
	}
	return out
}

func TestJobsShowsTheSettingsOfTheNamedJobs(t *testing.T) {
	f := newFleet(t)
	// In the order named, each once, in any case, and switched off or not.
	code, out, stderr := run(t, "--lang", "en", "jobs", "GAMMA", "alpha", "gamma", "-c", f.cfgPath)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, line := range []string{
		`enabled: false`,
		`enabled: true +# default`,
		`poll_interval: 50ms`,
		`workers: 1 +# default`,
	} {
		if !regexp.MustCompile(`(?m)^ {4}` + line + `$`).MatchString(out) {
			t.Errorf("no line matches %q:\n%s", line, out)
		}
	}
	if !strings.Contains(out, "  # "+f.path("jobs.d/gamma.yaml")+"\n  - name: gamma\n") {
		t.Errorf("gamma is not shown under the file it is in:\n%s", out)
	}

	// What is shown is a configuration of the same jobs.
	before := f.config()
	f.writeFile("shown.yaml", out)
	f.cfgPath = f.path("shown.yaml")
	after := f.config()
	if len(after.Jobs) != 2 || after.Jobs[0].Name != "gamma" || after.Jobs[1].Name != "alpha" {
		t.Fatalf("want gamma, then alpha:\n%s", out)
	}
	for _, j := range after.Jobs {
		was, _ := before.Job(j.Name)
		if got, want := values(j.Settings()), values(was.Settings()); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: read back as\n%v\nwant\n%v", j.Name, got, want)
		}
	}

	_, ja, _ := run(t, "--lang", "ja", "jobs", "alpha", "-c", f.cfgPath)
	if !strings.Contains(ja, "name: alpha\n") || strings.Contains(ja, "gamma\n") {
		t.Errorf("want alpha alone:\n%s", ja)
	}
	f.cfgPath = f.path("goft.yaml")
	if _, ja, _ = run(t, "--lang", "ja", "jobs", "alpha", "-c", f.cfgPath); !strings.Contains(ja, "# 既定値\n") {
		t.Errorf("the defaults are not marked in Japanese:\n%s", ja)
	}
}

func TestJobsShowsNoPassword(t *testing.T) {
	f := newFleet(t)
	t.Setenv("GOFT_TEST_PASSWORD", "hunter2")
	f.writeFile("goft.yaml", `jobs:
  - name: alpha
    direction: send
    local: {path: alpha/src}
    remote: {protocol: ftp, host: h, path: /in, user: u, password: "${GOFT_TEST_PASSWORD}"}
`)
	code, out, stderr := run(t, "--lang", "en", "jobs", "alpha", "-c", f.cfgPath)
	if code != 0 || !strings.Contains(out, "      password: REDACTED\n") {
		t.Errorf("exit %d, stderr %q; want the password shown as REDACTED:\n%s", code, stderr, out)
	}
	if strings.Contains(out+stderr, "hunter2") {
		t.Errorf("the password is shown:\n%s%s", out, stderr)
	}
}

func TestJobsShowsTheLevelOfTheCommandLine(t *testing.T) {
	f := newFleet(t)
	_, out, _ := run(t, "--lang", "en", "jobs", "alpha", "-c", f.cfgPath, "--log-level", "debug")
	if !regexp.MustCompile(`(?m)^ {6}level: debug +# --log-level$`).MatchString(out) {
		t.Errorf("the level is not shown as given by --log-level:\n%s", out)
	}
}

func TestJobsRefusesAJobThatIsNotConfigured(t *testing.T) {
	f := newFleet(t)
	code, out, stderr := run(t, "--lang", "en", "jobs", "alpha", "delta", "-c", f.cfgPath)
	if code != 2 || out != "" || !strings.Contains(stderr, `no job called "delta" is configured`) {
		t.Errorf("exit %d, stdout %q, stderr %q; want 2 and delta named", code, out, stderr)
	}
}

func TestJobSettingsComeWithTheNextRun(t *testing.T) {
	f := newFleet(t)
	f.writeFile("goft.yaml", strings.Replace(fleetMain, "poll_interval: 50ms", `schedule: "0 2 * * 1-5"`, 1))
	cfg := f.config()
	now := time.Date(2026, time.December, 25, 2, 0, 0, 0, time.Local) // a Friday

	var out bytes.Buffer
	if err := showJobs(&out, cfg.Jobs, now); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), "2026-12-28 02:00\n  - name: alpha\n"); got != 1 {
		t.Errorf("the next run is not above alpha:\n%s", &out)
	}
	// beta and gamma go by poll_interval, so there is no time to give.
	if got := strings.Count(out.String(), "2026-12-28"); got != 1 {
		t.Errorf("%d jobs have a next run, want 1:\n%s", got, &out)
	}

	broken := errors.New("broken pipe")
	if err := showJobs(failingWriter{broken}, cfg.Jobs, now); !errors.Is(err, broken) {
		t.Errorf("err = %v, want the error of the writer", err)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestYAMLValueIsOneLineThatReadsBackTheSame(t *testing.T) {
	long := strings.Repeat("long name ", 30) + "*.csv"
	for _, v := range []any{
		"plain", "", "true", "0123", "1.5", "~", "2026-12-26", "a: b", "a #b", "- a", "*.csv", "日本語 の名前",
		`C:\data\out`, `\\server\share`, "two\nlines", "tab\there", " spaces ", `"quoted"`, "it's", long,
		true, 3, int64(5), 0.25, 2.0,
		[]string{}, []string{"*"}, []string{"a, b", "[c]", "{d}", "two\nlines", "#e"}, []string{long, long},
	} {
		got, err := yamlValue(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "\n") {
			t.Errorf("%#v is written on more than one line:\n%s", v, got)
		}
		// Read as it is shown: after a key and before a comment.
		var line struct{ Key yaml.Node }
		if err := yaml.Unmarshal([]byte("key: "+got+"  # default"), &line); err != nil {
			t.Errorf("%#v is written as %s, which is not YAML: %v", v, got, err)
			continue
		}
		back := reflect.New(reflect.TypeOf(v))
		if err := line.Key.Decode(back.Interface()); err != nil || !reflect.DeepEqual(back.Elem().Interface(), v) {
			t.Errorf("%#v is written as %s and read back as %#v (%v)", v, got, back.Elem().Interface(), err)
		}
		// Without being told the type, a string must not read as a number.
		if _, ok := v.(string); ok && line.Key.ShortTag() != "!!str" {
			t.Errorf("%#v is written as %s, which YAML reads as %s", v, got, line.Key.ShortTag())
		}
	}
}
