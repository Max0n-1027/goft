package console

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/engine"
	"github.com/Max0n-1027/goft/internal/scan"
)

func TestPrintable(t *testing.T) {
	for in, want := range map[string]string{
		"":                          "",
		"請求書 2026.csv":              "請求書 2026.csv",
		"a\\b":                      "a\\b",
		"\x1b[2J":                   `\x1b[2J`,
		"a\nb\tc\x00\x7f":           `a\x0ab\x09c\x00\x7f`,
		"\u009b31m":                 `\u009b31m`,
		"\x9b31m":                   `\x9b31m`,
		"invoice\u202egpj.exe":      `invoice\u202egpj.exe`,
		"one\u2028two":              `one\u2028two`,
		"\ufffd is a character too": "\ufffd is a character too",
	} {
		if got := Printable(in); got != want {
			t.Errorf("Printable(%q) = %q, want %q", in, got, want)
		}
	}
	if got, want := PrintableLines("one\ntwo\x1b[A\n"), "one\ntwo\\x1b[A\n"; got != want {
		t.Errorf("PrintableLines = %q, want %q", got, want)
	}
}

func TestNamesFromTheOtherSideCannotDriveTheTerminal(t *testing.T) {
	const name = "a\x1b[1A\x1b[2K\r.csv"
	broken := errors.New("open " + name + ": no\nsuch file")

	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirRecv)
	files := []scan.File{{Path: name, Size: 1}}
	c.Plan(engine.Plan{Files: files, Deletes: files, DeleteDirs: []string{name}, DryRun: true})
	c.Plan(engine.Plan{Files: files, Bytes: 1})
	c.Result(engine.Result{Index: 1, Total: 1, Path: name, Outcome: engine.Success})
	c.Result(engine.Result{Index: 1, Total: 1, Path: name, Outcome: engine.Failed, Err: broken})
	c.Deleted(engine.Deletion{Path: name})
	c.Deleted(engine.Deletion{Path: name, Dir: true, Err: broken})
	c.CycleError(broken)
	var table Table
	table.Row("check", name, "OK")
	if _, err := table.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}

	if out := buf.String(); strings.ContainsAny(out, "\x1b\r") {
		t.Errorf("output = %q, want no control character in it", out)
	}
	if n := strings.Count(buf.String(), `a\x1b[1A\x1b[2K\x0d.csv`); n != 11 {
		t.Errorf("the name is shown %d times, want 11:\n%s", n, buf.String())
	}
}

func TestADeletionWithNothingElseToReportSaysWhichJob(t *testing.T) {
	// A directory that could not be listed is found before the plan is made,
	// which has nothing in it.
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Plan(engine.Plan{})
	c.Deleted(engine.Deletion{Path: "closed", Dir: true, Err: errors.New("550 refused")})
	c.Summary(engine.Summary{DeleteFailed: 1})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "goft invoice") || !strings.Contains(lines[1], "closed/") {
		t.Errorf("output = %q, want a header, the directory and the count", buf.String())
	}
}
