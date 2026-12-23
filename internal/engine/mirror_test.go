package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/scan"
)

// recorder keeps everything an engine reports, and the log it writes.
type recorder struct {
	results   []Result
	deletions []Deletion
	plans     []Plan
	summaries []Summary
	log       bytes.Buffer
}

// records returns the JSON records logged since the last call.
func (r *recorder) records(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(r.log.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		out = append(out, rec)
	}
	r.log.Reset()
	return out
}

// engine builds an engine over src and dst that reports to rec. Unlike
// harness.run it can be kept for several cycles, as a watching job keeps
// one.
func (h *harness) engine(rec *recorder, src, dst fsys.FS, change ...func(*Options)) *Engine {
	opts := Options{
		Job:       h.cfg,
		NewSrc:    func(context.Context) (fsys.FS, error) { return src, nil },
		NewDst:    func(context.Context) (fsys.FS, error) { return dst, nil },
		Logger:    slog.New(slog.NewJSONHandler(&rec.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Single:    true,
		OnResult:  func(r Result) { rec.results = append(rec.results, r) },
		OnDelete:  func(d Deletion) { rec.deletions = append(rec.deletions, d) },
		OnPlan:    func(p Plan) { rec.plans = append(rec.plans, p) },
		OnSummary: func(s Summary) { rec.summaries = append(rec.summaries, s) },
	}
	for _, c := range change {
		c(&opts)
	}
	return New(opts)
}

// cycle runs one cycle of e and fails the test if it could not run.
func cycle(t *testing.T, e *Engine) Summary {
	t.Helper()
	s, err := e.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	return s
}

func (h *harness) chtimes(dir, name string, mt time.Time) {
	h.t.Helper()
	if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(name)), mt, mt); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) modTime(dir, name string) time.Time {
	h.t.Helper()
	fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		h.t.Fatal(err)
	}
	return fi.ModTime()
}

// coarseTimes lists times to the minute, as FTP's LIST does, and says so.
type coarseTimes struct{ fsys.FS }

func (c coarseTimes) List(ctx context.Context, dir string) ([]fsys.Entry, error) {
	entries, err := c.FS.List(ctx, dir)
	for i := range entries {
		entries[i].ModTime = entries[i].ModTime.Truncate(time.Minute)
	}
	return entries, err
}

func (coarseTimes) ListsExactTimes() bool { return false }

// past is a modification time with a fraction of a second, which the copy
// keeps or loses depending on the protocol.
var past = time.Date(2020, time.January, 2, 3, 4, 5, 600_000_000, time.Local)

func TestUpdateSendsWhatIsNewOrChangedAndGivesItTheSourceTime(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	h.write(h.srcDir, "a.csv", "one")
	h.write(h.srcDir, "b.csv", "two")
	h.chtimes(h.srcDir, "a.csv", past)
	h.chtimes(h.srcDir, "b.csv", past)

	if s := h.run(); s.Succeeded != 2 || s.Unchanged != 0 {
		t.Fatalf("first cycle = %+v, want both sent", s)
	}
	for _, name := range []string{"a.csv", "b.csv"} {
		if got := h.modTime(h.dstDir, name); !sameModTime(got, past) {
			t.Errorf("%s at the destination dated %v, want the source's %v", name, got, past)
		}
	}

	if s := h.run(); s.Total != 0 || s.Unchanged != 2 || len(h.results) != 0 {
		t.Fatalf("second cycle = %+v, results %+v: want nothing sent, both unchanged", s, h.results)
	}

	// The same size, written again: only the time tells.
	h.write(h.srcDir, "a.csv", "ONE")
	h.chtimes(h.srcDir, "a.csv", past.Add(time.Minute))
	if s := h.run(); s.Succeeded != 1 || s.Unchanged != 1 || h.result("a.csv").Outcome != Success {
		t.Fatalf("after a.csv changed = %+v, want it alone sent", s)
	}
	if got := h.read(h.dstDir, "a.csv"); got != "ONE" {
		t.Errorf("a.csv = %q, want the new content", got)
	}

	// Touched at the destination: the copy no longer looks like the source.
	h.chtimes(h.dstDir, "b.csv", time.Now())
	if s := h.run(); s.Succeeded != 1 || h.result("b.csv").Outcome != Success {
		t.Fatalf("after b.csv's copy was touched = %+v, want it sent again", s)
	}

	// Another size, the same time.
	h.write(h.srcDir, "b.csv", "longer")
	h.chtimes(h.srcDir, "b.csv", past)
	if s := h.run(); s.Succeeded != 1 || h.read(h.dstDir, "b.csv") != "longer" {
		t.Fatalf("after b.csv grew = %+v, want it sent", s)
	}
}

func TestUpdateComparesTimesToTheSecond(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	h.write(h.srcDir, "same.csv", "x")
	h.write(h.srcDir, "later.csv", "x")
	h.write(h.dstDir, "same.csv", "x")
	h.write(h.dstDir, "later.csv", "x")
	for _, name := range []string{"same.csv", "later.csv"} {
		h.chtimes(h.srcDir, name, past)
	}
	// sftp keeps whole seconds, so a copy it was given past holds this.
	h.chtimes(h.dstDir, "same.csv", past.Truncate(time.Second))
	h.chtimes(h.dstDir, "later.csv", past.Add(time.Second))

	s := h.run()
	if s.Unchanged != 1 || s.Succeeded != 1 || h.result("later.csv").Outcome != Success {
		t.Errorf("summary = %+v, results %+v: want same.csv unchanged and later.csv sent", s, h.results)
	}
}

// TestUpdateAsksForTheTimeWhereAListingIsNotExact is an FTP server without
// MLSD: its listing gives the minute, so two copies a few seconds apart look
// the same there, and only Stat tells them apart.
func TestUpdateAsksForTheTimeWhereAListingIsNotExact(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	minute := time.Date(2020, time.January, 2, 3, 4, 0, 0, time.UTC)
	for _, name := range []string{"same.csv", "touched.csv", "new.csv"} {
		h.write(h.srcDir, name, "x")
		h.chtimes(h.srcDir, name, minute.Add(30*time.Second))
	}
	h.write(h.dstDir, "same.csv", "x")
	h.chtimes(h.dstDir, "same.csv", minute.Add(30*time.Second))
	h.write(h.dstDir, "touched.csv", "x")
	h.chtimes(h.dstDir, "touched.csv", minute.Add(40*time.Second))

	src := fsys.NewErrFS(coarseTimes{fsys.NewLocal(h.srcDir)})
	dst := fsys.NewErrFS(coarseTimes{fsys.NewLocal(h.dstDir)})
	rec := &recorder{}
	s := cycle(t, h.engine(rec, src, dst))

	if s.Unchanged != 1 || s.Succeeded != 2 {
		t.Fatalf("summary = %+v, want same.csv unchanged and the other two sent", s)
	}
	// The destination is asked only about copies the same size as their
	// source: a new file has no copy, and a size that differs settles it.
	if n := dst.Count(fsys.OpStat); n != 2 {
		t.Errorf("destination Stat calls = %d, want 2", n)
	}
	for _, name := range []string{"touched.csv", "new.csv"} {
		if got := h.modTime(h.dstDir, name); got.Unix() != minute.Add(30*time.Second).Unix() {
			t.Errorf("%s dated %v, want the source's time to the second, not its listing's", name, got)
		}
	}
}

func TestUpdateLeavesUnpublishedACopyThatCannotTakeATime(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	h.cfg.Retry.MaxAttempts = 3
	h.write(h.srcDir, "a.csv", "x")
	h.dst.FailOp(fsys.OpSetTime, fmt.Errorf("%w: no MFMT here", errors.ErrUnsupported))

	s := h.run()
	r := h.result("a.csv")
	if s.Failed != 1 || !errors.Is(r.Err, errors.ErrUnsupported) {
		t.Fatalf("result = %+v, want the file failed for want of a time", r)
	}
	if r.Attempts != 1 {
		t.Errorf("attempts = %d, want 1: a server that cannot set times will not on the next attempt", r.Attempts)
	}
	if h.exists(h.dstDir, "a.csv") || h.exists(h.dstDir, "a.csv"+fsys.TempSuffix) {
		t.Error("a copy without the source's time was left at the destination")
	}
}

// TestUpdateComparesAgainInTheWorker covers a file whose time could not be
// read before the transfers. It is kept in the plan, undecided, and its
// worker makes the comparison, where a failure is the file's own.
func TestUpdateComparesAgainInTheWorker(t *testing.T) {
	setup := func(t *testing.T, copied bool) (*harness, *fsys.ErrFS, *recorder) {
		h := newHarness(t)
		h.cfg.OnExists = config.OnExistsUpdate
		h.write(h.srcDir, "a.csv", "x")
		h.chtimes(h.srcDir, "a.csv", past)
		if copied {
			h.write(h.dstDir, "a.csv", "x")
			h.chtimes(h.dstDir, "a.csv", past)
		}
		return h, fsys.NewErrFS(coarseTimes{fsys.NewLocal(h.srcDir)}), &recorder{}
	}
	transient := errors.New("connection reset by peer")

	t.Run("and finds it unchanged", func(t *testing.T) {
		h, src, rec := setup(t, true)
		src.FailOpTimes(fsys.OpStat, transient, 1)
		s := cycle(t, h.engine(rec, src, h.dst))
		if s.Skipped != 1 || len(rec.results) != 1 || rec.results[0].Reason != ReasonUnchanged {
			t.Fatalf("summary = %+v, results %+v: want a.csv skipped as unchanged by its worker", s, rec.results)
		}
		if rec.results[0].Level() != slog.LevelDebug {
			t.Errorf("an unchanged file is reported at %v, want debug", rec.results[0].Level())
		}
	})
	t.Run("and sends a new file with the source's time", func(t *testing.T) {
		h, src, rec := setup(t, false)
		src.FailOpTimes(fsys.OpStat, transient, 1)
		if s := cycle(t, h.engine(rec, src, h.dst)); s.Succeeded != 1 {
			t.Fatalf("summary = %+v, want a.csv sent", s)
		}
		if got := h.modTime(h.dstDir, "a.csv"); !sameModTime(got, past) {
			t.Errorf("a.csv dated %v, want %v", got, past)
		}
	})
	t.Run("and reports a file whose time cannot be read", func(t *testing.T) {
		h, src, rec := setup(t, false)
		src.FailOp(fsys.OpStat, fs.ErrPermission)
		s := cycle(t, h.engine(rec, src, h.dst))
		if s.Failed != 1 || !errors.Is(rec.results[0].Err, fs.ErrPermission) {
			t.Fatalf("summary = %+v, results %+v: want a.csv failed", s, rec.results)
		}
	})
	t.Run("and refuses a time that is not there", func(t *testing.T) {
		h, src, rec := setup(t, false)
		src.OverrideStat("a.csv", func() (fsys.FileInfo, error) { return fsys.FileInfo{Size: 1}, nil })
		s := cycle(t, h.engine(rec, src, h.dst))
		if s.Failed != 1 || !strings.Contains(rec.results[0].Err.Error(), "gives no modification time for a.csv") {
			t.Fatalf("summary = %+v, results %+v: want a.csv failed for want of a time", s, rec.results)
		}
	})
}

func TestUpdateStillRefusesNamesThatCollideOnAFoldingDestination(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	h.write(h.srcDir, "A.csv", "upper\n")
	src := extraListing{FS: h.src, added: map[string][]fsys.Entry{"": {listedFile("a.csv")}}}

	rec := &recorder{}
	s := cycle(t, h.engine(rec, src, foldingFS{h.dst}))
	if s.Failed != 2 {
		t.Fatalf("summary = %+v, want both names failed", s)
	}
	for _, r := range rec.results {
		if !errors.Is(r.Err, fs.ErrInvalid) {
			t.Errorf("%s: %v, want the collision named", r.Path, r.Err)
		}
	}
}

// TestAMirroringJobWithNothingToDoStaysQuiet is the usual poll of a job
// keeping a copy in step: every file unchanged, nothing to delete. It writes
// nothing above debug level, and the console hears only the count.
func TestAMirroringJobWithNothingToDoStaysQuiet(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	h.cfg.DeleteExtraneous = true
	h.write(h.srcDir, "a.csv", "x")
	rec := &recorder{}
	e := h.engine(rec, h.src, h.dst)
	cycle(t, e)
	rec.records(t)
	rec.summaries = nil

	s := cycle(t, e)
	if s.Unchanged != 1 || s.Total != 0 {
		t.Errorf("summary = %+v, want a.csv unchanged and nothing else", s)
	}
	for _, r := range rec.records(t) {
		if r["level"] != "DEBUG" {
			t.Errorf("record %v, want nothing above debug", r)
		}
	}
	if len(rec.summaries) != 1 || rec.summaries[0].Unchanged != 1 {
		t.Errorf("console summaries = %+v, want one counting a.csv unchanged", rec.summaries)
	}
}

func TestDeleteExtraneousDeletesWhatTheSourceDoesNotHave(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.Exclude = []string{".*"}
	h.cfg.DeleteExtraneous = true
	h.write(h.srcDir, "a.csv", "a")
	h.write(h.srcDir, "sub/b.csv", "b")
	h.write(h.srcDir, "empty/.keep", "")

	h.write(h.dstDir, "a.csv", "a")
	h.write(h.dstDir, "old.csv", "old")
	h.write(h.dstDir, "sub/b.csv", "b")
	h.write(h.dstDir, "sub/old.csv", "old")
	h.write(h.dstDir, "gone/x.csv", "x")
	h.write(h.dstDir, "gone/deeper/y.csv", "y")
	h.write(h.dstDir, "kept/.hidden", "excluded, so not the job's to delete")
	h.write(h.dstDir, "kept/z.csv", "z")
	h.write(h.dstDir, ".dotdir/w.csv", "under a directory the filters prune")
	h.write(h.dstDir, "stale.csv"+fsys.TempSuffix, "left by an interrupted run")
	if err := os.MkdirAll(filepath.Join(h.dstDir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	rec := &recorder{}
	s := cycle(t, h.engine(rec, h.src, h.dst))

	if s.Deleted != 5 || s.DeletedDirs != 2 || s.DeleteFailed != 0 {
		t.Errorf("summary = %+v, want 5 files and 2 directories deleted", s)
	}
	for _, gone := range []string{"old.csv", "sub/old.csv", "gone", "kept/z.csv"} {
		if h.exists(h.dstDir, gone) {
			t.Errorf("%s is still at the destination", gone)
		}
	}
	for _, kept := range []string{"a.csv", "sub/b.csv", "kept/.hidden", ".dotdir/w.csv", "stale.csv" + fsys.TempSuffix, "empty"} {
		if !h.exists(h.dstDir, kept) {
			t.Errorf("%s was deleted, want it kept", kept)
		}
	}

	var got []string
	for _, d := range rec.deletions {
		got = append(got, d.Path)
	}
	want := []string{"gone/deeper/y.csv", "gone/x.csv", "kept/z.csv", "old.csv", "sub/old.csv", "gone/deeper", "gone"}
	if !slices.Equal(got, want) {
		t.Errorf("deleted %v, want %v: files first, then directories deepest first", got, want)
	}
	if p := rec.plans[0]; len(p.Deletes) != 5 || !slices.Equal(p.DeleteDirs, []string{"gone/deeper", "gone"}) {
		t.Errorf("plan = %+v, want the deletions in it", p)
	}
}

func TestDeleteExtraneousKeepsFilesTheSourceHasButDoesNotSend(t *testing.T) {
	h := newHarness(t)
	h.cfg.DeleteExtraneous = true
	h.cfg.MaxFileSizeMB = 1
	h.cfg.StableDuration = time.Hour
	h.write(h.srcDir, "writing.csv", "still being written")
	h.write(h.srcDir, "huge.bin", strings.Repeat("x", 2<<20))
	for _, name := range []string{"writing.csv", "huge.bin", "extra.csv"} {
		h.write(h.dstDir, name, "an older copy")
	}

	rec := &recorder{}
	// A watching job: nothing has had an hour to settle.
	s := cycle(t, h.engine(rec, h.src, h.dst, func(o *Options) { o.Single = false }))
	if s.Deleted != 1 || h.exists(h.dstDir, "extra.csv") {
		t.Errorf("summary = %+v, want extra.csv alone deleted", s)
	}
	for _, kept := range []string{"writing.csv", "huge.bin"} {
		if !h.exists(h.dstDir, kept) {
			t.Errorf("%s was deleted, though the source has it", kept)
		}
	}
}

func TestDeleteExtraneousWithoutRecursionLooksOnlyAtTheRoot(t *testing.T) {
	h := newHarness(t)
	h.cfg.DeleteExtraneous = true
	h.write(h.dstDir, "old.csv", "x")
	h.write(h.dstDir, "sub/old.csv", "x")

	s := cycle(t, h.engine(&recorder{}, h.src, h.dst))
	if s.Deleted != 1 || h.exists(h.dstDir, "old.csv") || !h.exists(h.dstDir, "sub/old.csv") {
		t.Errorf("summary = %+v, want old.csv deleted and sub/ left alone", s)
	}
}

func TestDeleteExtraneousOnAFoldingDestination(t *testing.T) {
	h := newHarness(t)
	h.cfg.DeleteExtraneous = true
	h.cfg.Recursive = true
	h.write(h.srcDir, "Dir/A.csv", "x")
	h.write(h.dstDir, "dir/a.csv", "x")

	s := cycle(t, h.engine(&recorder{}, h.src, foldingFS{h.dst}))
	if s.Deleted != 0 || s.DeletedDirs != 0 || !h.exists(h.dstDir, "dir/a.csv") {
		t.Errorf("summary = %+v, want dir/a.csv kept: the destination holds it for Dir/A.csv", s)
	}
}

func TestDeleteExtraneousBeforeTheDestinationExists(t *testing.T) {
	h := newHarness(t)
	h.cfg.DeleteExtraneous = true
	h.write(h.srcDir, "a.csv", "x")
	dstDir := filepath.Join(h.dstDir, "not-yet")
	dst := fsys.NewLocal(dstDir)

	s := cycle(t, h.engine(&recorder{}, h.src, dst))
	if s.Succeeded != 1 || s.Deleted != 0 {
		t.Errorf("summary = %+v, want a.csv sent and nothing deleted", s)
	}
}

// TestDeleteExtraneousSortsOutATypeConflict is a name that is a file on one
// side and a directory on the other. Neither can be fixed by a transfer, and
// deleting what the source does not have clears the way for the next cycle.
func TestDeleteExtraneousSortsOutATypeConflict(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.DeleteExtraneous = true
	h.write(h.srcDir, "x", "a file")
	h.write(h.dstDir, "x/y.csv", "a directory holding a file")

	e := h.engine(&recorder{}, h.src, h.dst)
	if s := cycle(t, e); s.Succeeded != 0 || s.Deleted != 1 || s.DeletedDirs != 1 {
		t.Fatalf("first cycle = %+v, want x not sent, and x/y.csv and x/ deleted", s)
	}
	if s := cycle(t, e); s.Succeeded != 1 || h.read(h.dstDir, "x") != "a file" {
		t.Fatalf("second cycle = %+v, want x sent", s)
	}
}

func TestMaxDeleteRefusesEverythingAndSaysSoOnce(t *testing.T) {
	h := newHarness(t)
	h.cfg.DeleteExtraneous = true
	h.cfg.MaxDelete = 2
	for _, name := range []string{"a.csv", "b.csv", "c.csv"} {
		h.write(h.dstDir, name, "x")
	}
	rec := &recorder{}
	e := h.engine(rec, h.src, h.dst, func(o *Options) { o.Single = false })

	errorsLogged := func() int {
		n := 0
		for _, r := range rec.records(t) {
			if r["level"] == "ERROR" && r["msg"] == "too many files to delete, so none was deleted" {
				n++
				if r["files"] != 3.0 && r["files"] != 4.0 || r["max_delete"] != 2.0 {
					t.Errorf("record = %v, want the count and the limit", r)
				}
			}
		}
		return n
	}

	s := cycle(t, e)
	if s.DeleteRefused != 3 || s.DeleteLimit != 2 || s.RefusalRecurring || s.Deleted != 0 {
		t.Fatalf("first cycle = %+v, want all three refused", s)
	}
	if !rec.plans[0].DeleteRefused {
		t.Error("the plan does not say the deletions are refused")
	}
	if n := errorsLogged(); n != 1 {
		t.Errorf("first cycle logged %d errors about it, want 1", n)
	}

	// The same refusal again is not news.
	rec.summaries = nil
	s = cycle(t, e)
	if s.DeleteRefused != 3 || !s.RefusalRecurring {
		t.Fatalf("second cycle = %+v, want the refusal marked as standing", s)
	}
	if n := errorsLogged(); n != 0 {
		t.Errorf("second cycle logged %d errors about it, want none", n)
	}
	if len(rec.summaries) != 1 || !rec.summaries[0].RefusalRecurring {
		t.Errorf("console summaries = %+v, want the standing refusal", rec.summaries)
	}

	// A different number is a different refusal.
	h.write(h.dstDir, "d.csv", "x")
	if s = cycle(t, e); s.DeleteRefused != 4 || s.RefusalRecurring || errorsLogged() != 1 {
		t.Fatalf("third cycle = %+v, want a new refusal reported", s)
	}

	// Within the limit, the deletions go ahead.
	for _, name := range []string{"a.csv", "b.csv"} {
		if err := os.Remove(filepath.Join(h.dstDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if s = cycle(t, e); s.Deleted != 2 || s.DeleteRefused != 0 {
		t.Fatalf("fourth cycle = %+v, want both remaining files deleted", s)
	}
	if e.refused != 0 {
		t.Errorf("a cycle within the limit left refused = %d, want it forgotten", e.refused)
	}
}

func TestDeletionFailures(t *testing.T) {
	setup := func(t *testing.T) *harness {
		h := newHarness(t)
		h.cfg.Recursive = true
		h.cfg.DeleteExtraneous = true
		h.cfg.Retry = config.Retry{MaxAttempts: 2, Interval: 0, Backoff: 1}
		h.write(h.dstDir, "gone/old.csv", "x")
		return h
	}

	t.Run("a transient one is retried", func(t *testing.T) {
		h := setup(t)
		h.dst.FailOpTimes(fsys.OpRemove, errors.New("connection reset by peer"), 1)
		rec := &recorder{}
		s := cycle(t, h.engine(rec, h.src, h.dst))
		if s.Deleted != 1 || s.DeletedDirs != 1 || s.DeleteFailed != 0 {
			t.Errorf("summary = %+v, want both deleted on the second attempt", s)
		}
		var retried bool
		for _, r := range rec.records(t) {
			retried = retried || r["msg"] == "retrying delete"
		}
		if !retried {
			t.Error("the retry was not logged")
		}
	})
	t.Run("a permanent one is reported, and its directory kept", func(t *testing.T) {
		h := setup(t)
		h.dst.FailOp(fsys.OpRemove, fs.ErrPermission)
		rec := &recorder{}
		s := cycle(t, h.engine(rec, h.src, h.dst))
		if s.DeleteFailed != 1 || s.Deleted != 0 || s.DeletedDirs != 0 {
			t.Errorf("summary = %+v, want the file failed and its directory left alone", s)
		}
		if h.dst.Count(fsys.OpRemove) != 1 {
			t.Errorf("Remove called %d times, want once: permission denied is permanent", h.dst.Count(fsys.OpRemove))
		}
		if len(rec.deletions) != 1 || !errors.Is(rec.deletions[0].Err, fs.ErrPermission) || rec.deletions[0].Level() != slog.LevelError {
			t.Errorf("deletions = %+v, want the failure reported at error level", rec.deletions)
		}
	})
	t.Run("a directory that cannot be removed", func(t *testing.T) {
		h := setup(t)
		h.write(h.dstDir, "gone/old.csv", "x")
		rec := &recorder{}
		e := h.engine(rec, h.src, h.dst, func(o *Options) {
			o.OnDelete = func(d Deletion) {
				rec.deletions = append(rec.deletions, d)
				if !d.Dir {
					h.dst.FailOp(fsys.OpRemove, fs.ErrPermission)
				}
			}
		})
		if s := cycle(t, e); s.Deleted != 1 || s.DeleteFailed != 1 {
			t.Errorf("summary = %+v, want the file deleted and its directory failed", s)
		}
	})
	t.Run("the connection cannot be rebuilt", func(t *testing.T) {
		h := setup(t)
		h.dst.FailOpTimes(fsys.OpRemove, errors.New("connection reset by peer"), 1)
		opens := 0
		e := h.engine(&recorder{}, h.src, h.dst, func(o *Options) {
			o.NewDst = func(context.Context) (fsys.FS, error) {
				if opens++; opens > 1 {
					return nil, errors.New("connection refused")
				}
				return h.dst, nil
			}
		})
		if s := cycle(t, e); s.DeleteFailed == 0 {
			t.Errorf("summary = %+v, want the deletion failed", s)
		}
	})
}

func TestDeletionLeavesADirectoryWrittenToMeanwhile(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.DeleteExtraneous = true
	h.write(h.dstDir, "gone/old.csv", "x")
	rec := &recorder{}
	e := h.engine(rec, h.src, h.dst, func(o *Options) {
		o.OnDelete = func(d Deletion) {
			rec.deletions = append(rec.deletions, d)
			h.write(h.dstDir, "gone/new.csv", "arrived after the walk")
		}
	})
	if s := cycle(t, e); s.Deleted != 1 || s.DeletedDirs != 0 || !h.exists(h.dstDir, "gone/new.csv") {
		t.Errorf("summary = %+v, want gone/ kept for what arrived in it", s)
	}
}

func TestDeletionStopsWhenTheRunIsStopped(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.DeleteExtraneous = true
	h.write(h.dstDir, "a.csv", "x")
	h.write(h.dstDir, "b.csv", "x")
	h.write(h.dstDir, "gone/c.csv", "x")

	for _, stopAfter := range []string{"a.csv", "gone/c.csv"} {
		t.Run(stopAfter, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rec := &recorder{}
			e := h.engine(rec, h.src, h.dst, func(o *Options) {
				o.OnDelete = func(d Deletion) {
					rec.deletions = append(rec.deletions, d)
					if d.Path == stopAfter {
						cancel()
					}
				}
			})
			s, err := e.RunOnce(ctx)
			if !errors.Is(err, context.Canceled) || !s.Interrupted {
				t.Fatalf("RunOnce = %+v, %v: want it interrupted", s, err)
			}
			if last := rec.deletions[len(rec.deletions)-1].Path; last != stopAfter {
				t.Errorf("deleted up to %s, want nothing after %s", last, stopAfter)
			}
		})
	}
}

func TestADryRunOfAMirroringJobSaysWhatWouldChange(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.OnExists = config.OnExistsUpdate
	h.cfg.DeleteExtraneous = true
	h.write(h.srcDir, "same.csv", "x")
	h.write(h.srcDir, "new.csv", "x")
	h.chtimes(h.srcDir, "same.csv", past)
	h.write(h.dstDir, "same.csv", "x")
	h.chtimes(h.dstDir, "same.csv", past)
	h.write(h.dstDir, "gone/old.csv", "old")

	rec := &recorder{}
	s := cycle(t, h.engine(rec, h.src, h.dst, func(o *Options) { o.DryRun = true }))

	p := rec.plans[0]
	if len(p.Files) != 1 || p.Files[0].Path != "new.csv" {
		t.Errorf("plan files = %+v, want new.csv alone", p.Files)
	}
	if len(p.Deletes) != 1 || p.Deletes[0].Path != "gone/old.csv" || !slices.Equal(p.DeleteDirs, []string{"gone"}) {
		t.Errorf("plan = %+v, want gone/old.csv and gone/ to be deleted", p)
	}
	if !s.PlannedOnly || s.Total != 1 || s.Unchanged != 1 || s.Deleted != 1 || s.DeletedDirs != 1 {
		t.Errorf("summary = %+v, want what would happen counted", s)
	}
	if h.exists(h.dstDir, "new.csv") || !h.exists(h.dstDir, "gone/old.csv") {
		t.Error("a dry run changed the destination")
	}

	h.cfg.MaxDelete = 1
	h.write(h.dstDir, "gone/older.csv", "older")
	if s := cycle(t, h.engine(&recorder{}, h.src, h.dst, func(o *Options) { o.DryRun = true })); s.DeleteRefused != 2 || s.Deleted != 0 {
		t.Errorf("summary = %+v, want the deletions refused", s)
	}
}

func TestAMirroringJobRecordsWhatItDid(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.OnExists = config.OnExistsUpdate
	h.cfg.DeleteExtraneous = true
	h.write(h.srcDir, "same.csv", "x")
	h.chtimes(h.srcDir, "same.csv", past)
	h.write(h.dstDir, "same.csv", "x")
	h.chtimes(h.dstDir, "same.csv", past)
	h.write(h.dstDir, "gone/old.csv", "old")

	rec := &recorder{}
	cycle(t, h.engine(rec, h.src, h.dst))

	var deletes, unchanged []map[string]any
	var summary map[string]any
	for _, r := range rec.records(t) {
		switch {
		case r["event"] == "delete":
			deletes = append(deletes, r)
		case r["reason"] == "unchanged":
			unchanged = append(unchanged, r)
		case r["msg"] == "cycle complete":
			summary = r
		}
	}
	if len(deletes) != 2 {
		t.Fatalf("delete records = %v, want the file and its directory", deletes)
	}
	file, dir := deletes[0], deletes[1]
	if file["msg"] != "delete" || file["dst"] != filepath.Join(h.cfg.Remote.Describe(), "gone/old.csv") && file["dst"] != h.cfg.Remote.Describe()+"/gone/old.csv" ||
		file["bytes"] != 3.0 || file["result"] != "success" || file["level"] != "INFO" {
		t.Errorf("file record = %v", file)
	}
	if dir["dir"] != true || dir["result"] != "success" || dir["bytes"] != nil {
		t.Errorf("directory record = %v", dir)
	}
	if len(unchanged) != 1 || unchanged[0]["level"] != "DEBUG" || unchanged[0]["result"] != "skipped" {
		t.Errorf("unchanged records = %v, want same.csv at debug level", unchanged)
	}
	if summary["unchanged"] != 1.0 || summary["deleted"] != 1.0 || summary["deleted_dirs"] != 1.0 {
		t.Errorf("summary record = %v, want what was kept and deleted counted", summary)
	}
	if _, ok := summary["delete_failed"]; ok {
		t.Errorf("summary record = %v, want no delete_failed when nothing failed", summary)
	}
}

func TestFindExtraneousIgnoresWhatTheWalkCannotReach(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.DeleteExtraneous = true
	e := h.engine(&recorder{}, h.src, h.dst)
	broken := errors.New("listing refused")
	h.dst.FailOp(fsys.OpList, broken)
	if _, _, err := e.findExtraneous(context.Background(), h.dst, scan.Tree{}); !errors.Is(err, broken) {
		t.Errorf("findExtraneous = %v, want the listing's failure", err)
	}
}

func TestAnUpdateJobWithNothingToCompareLeavesTheDestinationAlone(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	if s := h.run(); s.Total != 0 || h.dstOpens != 0 {
		t.Errorf("summary = %+v, destination opened %d times: want it never opened for an empty source", s, h.dstOpens)
	}
}

func TestAMirroringCycleThatCannotLookAtTheDestinationFails(t *testing.T) {
	broken := errors.New("broken")
	for _, tc := range []struct {
		name  string
		setup func(h *harness, o *Options)
	}{
		{"cannot connect", func(h *harness, o *Options) {
			o.NewDst = func(context.Context) (fsys.FS, error) { return nil, broken }
		}},
		{"cannot list for update", func(h *harness, o *Options) {
			h.cfg.DeleteExtraneous = false
			h.dst.FailOp(fsys.OpList, broken)
		}},
		{"cannot list for delete_extraneous", func(h *harness, o *Options) {
			h.cfg.OnExists = config.OnExistsSkip
			h.dst.FailOp(fsys.OpList, broken)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.cfg.OnExists = config.OnExistsUpdate
			h.cfg.DeleteExtraneous = true
			h.write(h.srcDir, "a.csv", "x")
			e := h.engine(&recorder{}, h.src, h.dst, func(o *Options) { tc.setup(h, o) })
			if _, err := e.RunOnce(context.Background()); !errors.Is(err, broken) {
				t.Errorf("RunOnce = %v, want the cycle failed", err)
			}
		})
	}
}

func TestUpdateKeepsAFileWhoseCopysTimeCannotBeRead(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsUpdate
	h.write(h.srcDir, "a.csv", "x")
	h.write(h.dstDir, "a.csv", "x")
	dst := fsys.NewErrFS(coarseTimes{fsys.NewLocal(h.dstDir)})
	dst.FailOp(fsys.OpStat, fs.ErrPermission)
	rec := &recorder{}
	if s := cycle(t, h.engine(rec, h.src, dst)); s.Failed != 1 || !errors.Is(rec.results[0].Err, fs.ErrPermission) {
		t.Errorf("summary = %+v, results %+v: want a.csv failed by its worker", s, rec.results)
	}
}

func TestDirectoriesAreDeletedDeepestFirstThenByName(t *testing.T) {
	dirs := []string{"a", "b/c", "b", "a/z/y", "a/x"}
	sortDeepestFirst(dirs)
	if want := []string{"a/z/y", "a/x", "b/c", "a", "b"}; !slices.Equal(dirs, want) {
		t.Errorf("order = %v, want %v", dirs, want)
	}
}

func TestDeletingAFileAlreadyGoneCountsAsDeleted(t *testing.T) {
	h := newHarness(t)
	h.cfg.DeleteExtraneous = true
	h.write(h.dstDir, "old.csv", "x")
	h.dst.FailOp(fsys.OpRemove, fmt.Errorf("remove: %w", fs.ErrNotExist))
	if s := cycle(t, h.engine(&recorder{}, h.src, h.dst)); s.Deleted != 1 || s.DeleteFailed != 0 {
		t.Errorf("summary = %+v, want old.csv counted as deleted", s)
	}
}

// stopOnRemove fails a removal the way a dropped connection does, and stops
// the run while the retry waits.
type stopOnRemove struct {
	fsys.FS
	stop context.CancelFunc
}

func (s stopOnRemove) Remove(context.Context, string) error {
	s.stop()
	return errors.New("connection reset by peer")
}

func TestARetriedDeletionGivesUpWhenTheRunIsStopped(t *testing.T) {
	h := newHarness(t)
	h.cfg.DeleteExtraneous = true
	h.cfg.Retry = config.Retry{MaxAttempts: 3, Interval: time.Hour, Backoff: 1}
	h.write(h.dstDir, "old.csv", "x")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &recorder{}
	e := h.engine(rec, h.src, stopOnRemove{FS: h.dst, stop: cancel})
	if _, err := e.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("RunOnce = %v", err)
	}
	if len(rec.deletions) != 1 || rec.deletions[0].Err == nil {
		t.Errorf("deletions = %+v, want old.csv failed without waiting an hour", rec.deletions)
	}
}

func TestDeleteExtraneousKeepsTheCopyOfWhatBecameALink(t *testing.T) {
	// goft sends no links, but the source still has the name: whoever moved the
	// file elsewhere and left a link to it did not ask for the copy to go.
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.DeleteExtraneous = true
	h.write(h.dstDir, "report.csv", "the only copy there is")
	h.write(h.dstDir, "archive/2025/a.csv", "copied before archive became a link")
	h.write(h.dstDir, "reports.csv", "extraneous, and not below report.csv")
	elsewhere := t.TempDir()
	h.write(elsewhere, "real.csv", "x")
	for name, target := range map[string]string{"report.csv": "real.csv", "archive": "."} {
		if err := os.Symlink(filepath.Join(elsewhere, target), filepath.Join(h.srcDir, name)); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
	}

	s := cycle(t, h.engine(&recorder{}, h.src, h.dst))

	if s.Deleted != 1 || s.DeletedDirs != 0 || h.exists(h.dstDir, "reports.csv") {
		t.Errorf("summary = %+v, want reports.csv alone deleted", s)
	}
	for _, kept := range []string{"report.csv", "archive/2025/a.csv"} {
		if !h.exists(h.dstDir, kept) {
			t.Errorf("%s was deleted, though the source has a link of that name", kept)
		}
	}
}

// unlistable answers for one directory as a server does that will not list it.
type unlistable struct {
	fsys.FS
	dir string
	err error
}

func (u unlistable) List(ctx context.Context, dir string) ([]fsys.Entry, error) {
	if dir == u.dir {
		return nil, u.err
	}
	return u.FS.List(ctx, dir)
}

func TestADirectoryThatCannotBeListedStopsTheDeletionAndSaysSo(t *testing.T) {
	// FTP says 550 for a directory the account may not read as for one that is
	// not there. It was taken for the destination not existing yet, so nothing
	// was ever deleted and nothing was ever said.
	for _, refusal := range []error{fs.ErrNotExist, fs.ErrPermission} {
		h := newHarness(t)
		h.cfg.Recursive = true
		h.cfg.DeleteExtraneous = true
		h.write(h.srcDir, "a.csv", "new")
		h.write(h.dstDir, "old.csv", "old")
		h.write(h.dstDir, "closed/x.csv", "x")
		dst := unlistable{FS: h.dst, dir: "closed", err: fmt.Errorf("550: %w", refusal)}

		rec := &recorder{}
		s := cycle(t, h.engine(rec, h.src, dst))

		if s.Succeeded != 1 || s.DeleteFailed != 1 || s.Deleted != 0 {
			t.Errorf("%v: summary = %+v, want a.csv sent and one deletion failed", refusal, s)
		}
		if !h.exists(h.dstDir, "old.csv") {
			t.Errorf("%v: old.csv was deleted without all of the destination known", refusal)
		}
		if len(rec.deletions) != 1 || rec.deletions[0].Path != "closed" || !errors.Is(rec.deletions[0].Err, refusal) {
			t.Errorf("%v: deletions = %+v, want the directory named with the reason", refusal, rec.deletions)
		}

		// With nothing to send there is still something to report.
		if s := cycle(t, h.engine(rec, h.src, dst)); s.DeleteFailed != 1 {
			t.Errorf("%v: next summary = %+v, want it reported again", refusal, s)
		}
		// A dry run cannot say what would be deleted.
		dry := h.engine(rec, h.src, dst, func(o *Options) { o.DryRun = true })
		if _, err := dry.RunOnce(context.Background()); !errors.Is(err, refusal) {
			t.Errorf("dry run = %v, want %v", err, refusal)
		}
	}
}

func TestADirectoryLostWithTheConnectionFailsTheCycle(t *testing.T) {
	h := newHarness(t)
	h.cfg.Recursive = true
	h.cfg.DeleteExtraneous = true
	h.write(h.dstDir, "sub/x.csv", "x")
	dst := unlistable{FS: h.dst, dir: "sub", err: errLinkDown}
	if _, err := h.engine(&recorder{}, h.src, dst).RunOnce(context.Background()); !errors.Is(err, errLinkDown) {
		t.Errorf("RunOnce = %v, want the cycle failed", err)
	}
}

func TestADirectoryTheDestinationCannotNameFailsOnlyItsFiles(t *testing.T) {
	for _, onExists := range []config.OnExists{config.OnExistsSkip, config.OnExistsUpdate} {
		h := newHarness(t)
		h.cfg.Recursive = true
		h.cfg.OnExists = onExists
		h.write(h.srcDir, "bad/a.csv", "a")
		h.write(h.srcDir, "b.csv", "b")
		refused := fmt.Errorf("cannot be named: %w", fs.ErrInvalid)
		dst := unnameable{unlistable{FS: h.dst, dir: "bad", err: refused}}

		rec := &recorder{}
		if s := cycle(t, h.engine(rec, h.src, dst)); s.Succeeded != 1 || s.Failed != 1 {
			t.Errorf("%s: summary = %+v, want b.csv sent and bad/a.csv failed", onExists, s)
		}
	}
}

// unnameable refuses to make the directory it refuses to list.
type unnameable struct{ unlistable }

func (u unnameable) MkdirAll(ctx context.Context, dir string) error {
	if dir == u.dir {
		return u.err
	}
	return u.unlistable.MkdirAll(ctx, dir)
}
