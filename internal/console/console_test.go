package console

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/engine"
	"github.com/Max0n-1027/goft/internal/scan"
)

func newTestConsole(buf *bytes.Buffer, level slog.Level, dir config.Direction) *Console {
	return New(Options{
		Writer:    buf,
		Level:     level,
		Job:       "invoice",
		Direction: dir,
		Local:     "/data/out",
		Remote:    "sftp://host/upload",
	})
}

func TestHeaderShowsTheDirection(t *testing.T) {
	for _, tc := range []struct {
		dir  config.Direction
		want string
	}{
		{config.DirSend, "/data/out -> sftp://host/upload"},
		{config.DirRecv, "/data/out <- sftp://host/upload"},
	} {
		var buf bytes.Buffer
		c := newTestConsole(&buf, slog.LevelInfo, tc.dir)
		c.Plan(engine.Plan{Files: []scan.File{{Path: "a.csv", Size: 10}}, Bytes: 10})

		if !strings.Contains(buf.String(), tc.want) {
			t.Errorf("header = %q, want it to contain %q", buf.String(), tc.want)
		}
	}
}

func TestQuietCycleProducesNoOutput(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)

	// A polling cycle that found nothing should not print anything at all.
	c.Plan(engine.Plan{})
	c.Summary(engine.Summary{})

	if buf.Len() != 0 {
		t.Errorf("output = %q, want nothing for an empty cycle", buf.String())
	}
}

func TestResultLinesFollowTheLevel(t *testing.T) {
	success := engine.Result{Index: 1, Total: 1, Path: "a.csv", Outcome: engine.Success}
	oversized := engine.Result{Index: 1, Total: 1, Path: "big.dat",
		Outcome: engine.Skipped, Reason: engine.ReasonSizeLimit}

	var atInfo, atWarn bytes.Buffer
	newTestConsole(&atInfo, slog.LevelInfo, config.DirSend).Result(success)
	newTestConsole(&atWarn, slog.LevelWarn, config.DirSend).Result(success)

	if atInfo.Len() == 0 {
		t.Error("info should print a line per file")
	}
	if atWarn.Len() != 0 {
		t.Errorf("warn printed %q, want per-file successes suppressed", atWarn.String())
	}

	var warnBuf bytes.Buffer
	newTestConsole(&warnBuf, slog.LevelWarn, config.DirSend).Result(oversized)
	if !strings.Contains(warnBuf.String(), "size_limit") {
		t.Errorf("output = %q, want the size limit still reported at warn", warnBuf.String())
	}
}

func TestFailureLineCarriesTheReason(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Result(engine.Result{Index: 1, Total: 1, Path: "a.csv",
		Outcome: engine.Failed, Err: errString("hash mismatch")})

	out := buf.String()
	if !strings.Contains(out, "failed") || !strings.Contains(out, "hash mismatch") {
		t.Errorf("output = %q, want the failure and its cause", out)
	}
}

func TestNoColourWhenNotATerminal(t *testing.T) {
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j", Direction: config.DirSend})
	c.Result(engine.Result{Index: 1, Total: 1, Path: "a.csv", Outcome: engine.Success})

	if strings.Contains(buf.String(), "\033[") {
		t.Errorf("output = %q, want no escape sequences when piped", buf.String())
	}
}

func TestColourKeepsColumnsAligned(t *testing.T) {
	var plain, coloured bytes.Buffer
	New(Options{Writer: &plain, Level: slog.LevelInfo}).
		Result(engine.Result{Index: 1, Total: 1, Path: "a.csv", Outcome: engine.Success, Elapsed: time.Second})
	New(Options{Writer: &coloured, Level: slog.LevelInfo, Color: true}).
		Result(engine.Result{Index: 1, Total: 1, Path: "a.csv", Outcome: engine.Success, Elapsed: time.Second})

	stripped := strings.NewReplacer("\033[32m", "", "\033[0m", "").Replace(coloured.String())
	if stripped != plain.String() {
		t.Errorf("colour changed the layout:\n plain = %q\n stripped = %q", plain.String(), stripped)
	}
}

func TestDryRunUsesItsOwnFormat(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Plan(engine.Plan{DryRun: true, Files: []scan.File{{Path: "a.csv", Size: 2048}}, Bytes: 2048})
	c.Summary(engine.Summary{Total: 1, Bytes: 2048, PlannedOnly: true})

	out := buf.String()
	// A dry run never looks at the destination, so it cannot say ok or skipped.
	for _, unwanted := range []string{"ok", "skipped", "failed"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("dry run output contains %q, which it cannot know:\n%s", unwanted, out)
		}
	}
	for _, want := range []string{"dry-run", "a.csv", "2.0 KiB", "nothing was sent"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run output is missing %q:\n%s", want, out)
		}
	}
}

func TestSummaryCountsEveryOutcome(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Plan(engine.Plan{Files: []scan.File{{Path: "a"}}})
	c.Summary(engine.Summary{Total: 12, Succeeded: 9, Skipped: 2, Failed: 1,
		Bytes: 22020096, Elapsed: 12400 * time.Millisecond})

	out := buf.String()
	for _, want := range []string{"12 files", "9 transferred", "21.0 MiB", "2 skipped", "1 failed", "12.4s"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary is missing %q:\n%s", want, out)
		}
	}
}

func TestHumanBytes(t *testing.T) {
	for _, tc := range []struct {
		in   int64
		want string
	}{
		{512, "512 B"},
		{2048, "2.0 KiB"},
		{22020096, "21.0 MiB"},
		{2147483648, "2.0 GiB"},
	} {
		if got := humanBytes(tc.in); got != tc.want {
			t.Errorf("humanBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestWatchingRunStaysSilentWhenNothingMoved(t *testing.T) {
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j",
		Direction: config.DirSend, Buffered: true})

	// A poll where every file was already on the other side. Reporting it
	// every few seconds would bury the cycles that did something.
	c.Plan(engine.Plan{Files: []scan.File{{Path: "a.csv", Size: 4}}, Bytes: 4})
	c.Result(engine.Result{Index: 1, Total: 1, Path: "a.csv",
		Outcome: engine.Skipped, Reason: engine.ReasonIdentical})
	c.Summary(engine.Summary{Total: 1, Skipped: 1})

	if buf.Len() != 0 {
		t.Errorf("output = %q, want a cycle that moved nothing to stay quiet", buf.String())
	}
}

func TestWatchingRunReportsCyclesThatDidSomething(t *testing.T) {
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j",
		Direction: config.DirSend, Buffered: true})

	c.Plan(engine.Plan{Files: []scan.File{{Path: "a.csv", Size: 4}}, Bytes: 4})
	c.Result(engine.Result{Index: 1, Total: 1, Path: "a.csv", Outcome: engine.Success, Bytes: 4})
	c.Summary(engine.Summary{Total: 1, Succeeded: 1, Bytes: 4})

	out := buf.String()
	if !strings.Contains(out, "a.csv") || !strings.Contains(out, "1 transferred") {
		t.Errorf("output = %q, want the whole cycle reported once it did something", out)
	}
}

func TestWatchingRunReportsFailuresAndWarnings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result engine.Result
	}{
		{"failure", engine.Result{Index: 1, Total: 1, Path: "a.csv",
			Outcome: engine.Failed, Err: errString("boom")}},
		{"new size limit", engine.Result{Index: 1, Total: 1, Path: "big.dat",
			Outcome: engine.Skipped, Reason: engine.ReasonSizeLimit}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j",
				Direction: config.DirSend, Buffered: true})
			c.Plan(engine.Plan{Files: []scan.File{{Path: tc.result.Path}}})
			c.Result(tc.result)
			c.Summary(engine.Summary{Total: 1})

			if buf.Len() == 0 {
				t.Error("something that needs attention must not be swallowed")
			}
		})
	}
}

func TestOneShotRunPrintsAsItGoes(t *testing.T) {
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j", Direction: config.DirSend})

	c.Plan(engine.Plan{Files: []scan.File{{Path: "a.csv", Size: 4}}, Bytes: 4})
	if buf.Len() == 0 {
		t.Error("a one-shot run should show progress immediately, not at the end")
	}
}

func TestResultLineMentionsRetries(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Result(engine.Result{Index: 1, Total: 1, Path: "a.csv", Outcome: engine.Success, Attempts: 3})

	// A file that only made it on the third go is worth noticing, even though
	// the outcome is a plain success.
	if !strings.Contains(buf.String(), "attempt 3") {
		t.Errorf("output = %q, want it to mention the retries", buf.String())
	}
}

func TestCycleErrorIsAlwaysShown(t *testing.T) {
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j",
		Direction: config.DirSend, Buffered: true})

	// A watching run failing every poll must not look like a quiet one.
	c.Plan(engine.Plan{Files: []scan.File{{Path: "a.csv"}}})
	c.CycleError(errString("dial tcp: connection refused"))

	if !strings.Contains(buf.String(), "connection refused") {
		t.Errorf("output = %q, want the failure reported", buf.String())
	}
}

func TestCycleErrorShowsWhatTheCycleHadFound(t *testing.T) {
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j",
		Direction: config.DirSend, Local: "/out", Remote: "sftp://host/in", Buffered: true})

	// The header had already been written when the destination turned out to
	// be unreachable. Both halves of that story are useful.
	c.Plan(engine.Plan{Files: []scan.File{{Path: "a.csv"}, {Path: "b.csv"}}, Bytes: 20})
	c.CycleError(errString("dial tcp: connection refused"))

	out := buf.String()
	if !strings.Contains(out, "2 files") {
		t.Errorf("output = %q, want it to keep what the cycle had found", out)
	}
	if !strings.Contains(out, "connection refused") {
		t.Errorf("output = %q, want the failure", out)
	}
}

func TestDebugShowsARateOnlyForAFileThatMoved(t *testing.T) {
	// A file skipped as identical still carries its digests, which debug shows,
	// but nothing was sent: its bytes are the size of a file that stayed put and
	// its time is how long the comparison took, so a rate made of the two
	// describes nothing. The log stopped writing one; the console did not.
	sent := engine.Result{Index: 1, Total: 2, Path: "a.csv", Bytes: 2 << 20,
		Elapsed: time.Second, Outcome: engine.Success, Hashed: true, DstHash: 0xabc}
	identical := engine.Result{Index: 2, Total: 2, Path: "b.csv", Bytes: 2 << 20,
		Elapsed: time.Millisecond, Outcome: engine.Skipped, Reason: engine.ReasonIdentical,
		Hashed: true, DstHash: 0xabc}

	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelDebug, config.DirSend)
	c.Result(sent)
	c.Result(identical)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("output = %q, want two lines", buf.String())
	}
	if !strings.Contains(lines[0], "MiB/s") {
		t.Errorf("transferred: %q, want a rate", lines[0])
	}
	if strings.Contains(lines[1], "MiB/s") {
		t.Errorf("identical: %q, want no rate for a file that was not sent", lines[1])
	}
	if !strings.Contains(lines[1], "0000000000000abc") {
		t.Errorf("identical: %q, want the digest still shown", lines[1])
	}
}

func TestAnInterruptedCycleSaysSo(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Summary(engine.Summary{Total: 1, Succeeded: 1, Bytes: 3, Interrupted: true, NotStarted: 2})

	out := buf.String()
	for _, want := range []string{"3 files", "1 transferred", "2 not started", "interrupted"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary = %q, want it to mention %q", out, want)
		}
	}
}

func TestAWatchingRunShowsAnInterruptedCycle(t *testing.T) {
	// Being stopped part way is worth seeing even when nothing had moved yet.
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "invoice", Buffered: true})
	c.Plan(engine.Plan{Files: []scan.File{{Path: "a.csv"}}})
	c.Summary(engine.Summary{Interrupted: true, NotStarted: 1})
	if !strings.Contains(buf.String(), "interrupted") {
		t.Errorf("output = %q, want the interrupted cycle shown", buf.String())
	}
}

func TestDeletionsAreShownAsTheyHappen(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Plan(engine.Plan{Deletes: []scan.File{{Path: "old.csv", Size: 2048}}, DeleteDirs: []string{"gone"}})
	c.Deleted(engine.Deletion{Path: "old.csv", Size: 2048})
	c.Deleted(engine.Deletion{Path: "gone", Dir: true, Err: errString("directory not empty")})
	c.Summary(engine.Summary{Deleted: 1, DeleteFailed: 1, Unchanged: 7})

	out := buf.String()
	for _, want := range []string{
		"(0 files, 0 B)",
		"[-]   old.csv",
		"2.0 KiB  deleted\n",
		"[-]   gone/",
		"failed    directory not empty",
		"1 files and 0 directories deleted, 1 could not be",
		"7 files unchanged",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
}

func TestADeletionAtTooQuietALevelIsNotShown(t *testing.T) {
	var buf bytes.Buffer
	newTestConsole(&buf, slog.LevelWarn, config.DirSend).Deleted(engine.Deletion{Path: "old.csv"})
	if buf.Len() != 0 {
		t.Errorf("output = %q, want a deletion that went well left to info", buf.String())
	}
}

func TestADryRunListsWhatWouldBeDeleted(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Plan(engine.Plan{DryRun: true,
		Files:      []scan.File{{Path: "new.csv", Size: 1}},
		Deletes:    []scan.File{{Path: "gone/old.csv", Size: 3}},
		DeleteDirs: []string{"gone"}})
	c.Summary(engine.Summary{PlannedOnly: true, Total: 1, Bytes: 1, Unchanged: 4, Deleted: 1, DeletedDirs: 1})

	out := buf.String()
	for _, want := range []string{"gone/old.csv", "3 B  delete", "gone/", "1 files and 1 directories would be deleted", "4 files unchanged"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}

	buf.Reset()
	c.Summary(engine.Summary{PlannedOnly: true, DeleteRefused: 9, DeleteLimit: 5})
	if want := "9 files to delete, more than max_delete 5 allows: none would be deleted"; !strings.Contains(buf.String(), want) {
		t.Errorf("output = %q, want %q", buf.String(), want)
	}
}

func TestAWatchingRunShowsDeletionsAndANewRefusal(t *testing.T) {
	watch := func() (*bytes.Buffer, *Console) {
		var buf bytes.Buffer
		return &buf, New(Options{Writer: &buf, Level: slog.LevelInfo, Job: "j",
			Direction: config.DirSend, Buffered: true})
	}

	buf, c := watch()
	c.Plan(engine.Plan{Deletes: []scan.File{{Path: "old.csv"}}})
	c.Deleted(engine.Deletion{Path: "old.csv"})
	c.Summary(engine.Summary{Deleted: 1})
	if !strings.Contains(buf.String(), "old.csv") {
		t.Errorf("output = %q, want a cycle that deleted something shown", buf.String())
	}

	buf, c = watch()
	c.Plan(engine.Plan{Deletes: []scan.File{{Path: "a"}, {Path: "b"}}, DeleteRefused: true})
	c.Summary(engine.Summary{DeleteRefused: 2, DeleteLimit: 1})
	if want := "2 files to delete, more than max_delete 1 allows: none was deleted"; !strings.Contains(buf.String(), want) {
		t.Errorf("output = %q, want %q", buf.String(), want)
	}

	buf, c = watch()
	c.Plan(engine.Plan{Deletes: []scan.File{{Path: "a"}, {Path: "b"}}, DeleteRefused: true})
	c.Summary(engine.Summary{DeleteRefused: 2, DeleteLimit: 1, RefusalRecurring: true, Unchanged: 3})
	if buf.Len() != 0 {
		t.Errorf("output = %q, want a refusal that stands, and files unchanged, left quiet", buf.String())
	}
}

func TestDeletionLinesLineUpWithTheTransfers(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	files := make([]scan.File, 12)
	c.Plan(engine.Plan{Files: files})
	c.Result(engine.Result{Index: 3, Total: 12, Path: "a.csv", Bytes: 10, Outcome: engine.Success})
	c.Deleted(engine.Deletion{Path: "b.csv", Size: 10})

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	sent, deleted := lines[1], lines[2]
	if strings.Index(sent, "a.csv") != strings.Index(deleted, "b.csv") ||
		strings.Index(sent, "10 B") != strings.Index(deleted, "10 B") {
		t.Errorf("columns differ:\n%s\n%s", sent, deleted)
	}
	if strings.HasSuffix(deleted, " ") {
		t.Errorf("line %q ends in a space", deleted)
	}
}

func TestAOneShotRunWithEverythingUpToDateSaysWhichJob(t *testing.T) {
	var buf bytes.Buffer
	c := newTestConsole(&buf, slog.LevelInfo, config.DirSend)
	c.Plan(engine.Plan{})
	c.Summary(engine.Summary{Unchanged: 3})
	want := "goft invoice  /data/out -> sftp://host/upload  (0 files, 0 B)\n3 files unchanged\n"
	if buf.String() != want {
		t.Errorf("output = %q, want %q", buf.String(), want)
	}
}

func TestADeletionIsColouredOnATerminal(t *testing.T) {
	var buf bytes.Buffer
	c := New(Options{Writer: &buf, Level: slog.LevelInfo, Color: true, Job: "j", Direction: config.DirSend})
	c.Deleted(engine.Deletion{Path: "a.csv"})
	c.Deleted(engine.Deletion{Path: "b.csv", Err: errString("refused")})
	out := buf.String()
	if !strings.Contains(out, ansiYellow+"deleted"+ansiReset) || !strings.Contains(out, ansiRed+"failed  "+ansiReset) {
		t.Errorf("output = %q, want deleted in yellow and failed in red", out)
	}
}
