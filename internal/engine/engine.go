package engine

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
	"golang.org/x/sync/errgroup"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/logging"
	"github.com/Max0n-1027/goft/internal/scan"
	"github.com/Max0n-1027/goft/internal/schedule"
)

// Options wires an engine to a job and its outputs.
type Options struct {
	// Job is what to transfer, including which way.
	Job *config.Job

	// NewSrc and NewDst open one connection each. A cycle calls them once per
	// worker, and again to rebuild a worker's connection before a retry, so
	// the number of live connections never exceeds workers.
	NewSrc func(context.Context) (fsys.FS, error)
	NewDst func(context.Context) (fsys.FS, error)

	// Logger records what happened. When nil the default logger is used.
	Logger *slog.Logger

	// OnPlan is called once per cycle before any transfer, OnResult once per
	// file, and OnSummary once the cycle is complete. They exist for the
	// console; the engine itself does not care whether anyone is listening.
	//
	// Files are transferred in parallel, but these calls are serialised, so an
	// implementation needs no locking of its own.
	OnPlan    func(Plan)
	OnResult  func(Result)
	OnSummary func(Summary)
	// OnDelete is called once for each file or directory delete_extraneous
	// deleted, or failed to, after the transfers.
	OnDelete func(Deletion)
	// OnCycleError reports a cycle that could not run at all, which the
	// service otherwise only records in the log.
	OnCycleError func(error)

	// DryRun reports what would be transferred without changing the receiving
	// side. Only a job that compares the two sides first — on_exists: update or
	// delete_extraneous — reads it, to say what would be sent and deleted.
	DryRun bool

	// Single marks a one-shot run (--run-once). Without a previous cycle to
	// compare against, settling has to be established by observing twice.
	Single bool

	// Now supplies the clock, so that settling can be tested without waiting.
	// When nil, time.Now is used.
	Now func() time.Time
}

// Engine performs transfer cycles for one job. Build one with [New] and drive
// it with [Engine.RunOnce] or [Engine.Serve].
type Engine struct {
	opts   Options
	cfg    *config.Job
	filter *scan.Filter
	stab   *scan.Stabilizer
	// base is the process logger; log is base with the current cycle's id
	// attached, so that every record a cycle produces carries it without the
	// id having to be threaded through each call.
	//
	// Cycles never overlap: log is written before a cycle's workers start and
	// only read while they run.
	base   *slog.Logger
	log    *slog.Logger
	fields config.LogFieldSet
	now    func() time.Time
	// schedule is when cycles are due, or nil for a job that polls.
	schedule *schedule.Schedule

	// oversize remembers the files already reported as too large to send, so
	// that the report is made once per file rather than once per cycle. Only
	// collect touches it, and cycles never overlap.
	oversize map[string]scan.File

	// refused is how many files delete_extraneous last found and left,
	// because there were more than max_delete, so that a refusal standing
	// from one cycle to the next is reported once. Zero when the last cycle
	// refused nothing.
	refused int

	// left are the temporary files still to be removed at the destination.
	left leftovers

	// reportMu serialises result reporting so that the collector, the log and
	// the console see one result at a time and in a consistent order.
	reportMu sync.Mutex
}

// New builds an engine. The stabilizer is kept across cycles, which is what
// lets a watching job accumulate the settle duration over several polls.
func New(opts Options) *Engine {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	// Neither a bad level nor a bad schedule can reach here: the configuration
	// is validated first.
	level, _ := config.ParseLevel(opts.Job.Log.Level)
	var due *schedule.Schedule
	if opts.Job.Schedule != "" {
		due, _ = schedule.Parse(opts.Job.Schedule)
	}
	return &Engine{
		opts:     opts,
		cfg:      opts.Job,
		filter:   scan.NewFilter(opts.Job.Include, opts.Job.Exclude),
		stab:     scan.NewStabilizer(opts.Job.StableDuration, now),
		base:     log,
		log:      log,
		fields:   opts.Job.LogFields(level),
		now:      now,
		schedule: due,
		oversize: map[string]scan.File{},
	}
}

// Serve runs cycles until ctx is cancelled: when the job's schedule says so, or
// for a job without one, poll_interval apart.
//
// The loop is deliberately serial: the next cycle only starts once the previous
// one has finished, so a file being transferred can never be picked up a second
// time and no in-flight bookkeeping is needed.
func (e *Engine) Serve(ctx context.Context) error {
	if e.schedule != nil {
		return e.serveScheduled(ctx)
	}
	failures := 0
	for {
		_, err := e.RunOnce(ctx)
		if err != nil && ctx.Err() != nil {
			return nil
		}
		if err == nil {
			failures = 0
		} else {
			failures++
		}
		wait := e.cycleWait(failures)

		if err != nil {
			// A cycle that could not start at all is logged and tried again
			// rather than killing the daemon.
			e.cycleFailed(err, failures, "retry_in_ms", wait.Milliseconds())
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

// cycleFailed records a cycle that could not run at all, the failures-th in a
// row, with attrs to say what happens next.
func (e *Engine) cycleFailed(err error, failures int, attrs ...any) {
	e.log.Error("transfer cycle failed", append([]any{
		logging.KeyEvent, logging.EventSummary,
		logging.KeyError, err.Error(),
		"consecutive_failures", failures}, attrs...)...)
	if e.opts.OnCycleError != nil {
		e.opts.OnCycleError(err)
	}
}

// maxCycleBackoff bounds how far apart cycles drift while they keep failing.
const maxCycleBackoff = 5 * time.Minute

// cycleWait is the pause before the next cycle.
//
// While cycles are failing outright — an unreachable server, say — the pause
// doubles. A job polling every second against a server that has gone for good
// would otherwise write tens of thousands of identical errors a day and hammer
// the network doing it. The interval returns to normal the moment a cycle
// succeeds, so a brief outage costs nothing.
//
// The pause never drops below poll_interval, and never grows past
// maxCycleBackoff unless poll_interval is already longer than that.
func (e *Engine) cycleWait(failures int) time.Duration {
	wait := e.cfg.PollInterval
	longest := max(maxCycleBackoff, wait)
	for i := 0; i < failures && wait < longest; i++ {
		wait *= 2
	}
	return min(wait, longest)
}

// newCycleID names a cycle that started at start.
//
// It is a ULID: 26 characters that begin with the time the cycle started, to
// the millisecond, followed by randomness. Sorting cycle ids therefore sorts
// the cycles by when they started — within one process strictly, even for
// cycles of several jobs started in the same millisecond — and the time can
// be read back from the id alone.
func newCycleID(start time.Time) string {
	return ulid.MustNewDefault(start).String()
}

// RunOnce performs a single cycle.
//
// Every record the cycle produces carries a fresh cycle id, so that one pass
// can be picked out of a log that a watching process has been appending to for
// days.
func (e *Engine) RunOnce(ctx context.Context) (Summary, error) {
	start := e.now()
	e.log = e.base.With(logging.KeyCycleID, newCycleID(start))

	src, err := e.opts.NewSrc(ctx)
	if err != nil {
		return Summary{}, err
	}
	// The scanning connection becomes worker 0's, paired with the receiving
	// side once something needs it, so the cycle never holds more than
	// `workers` connections per side.
	conns := []*conn{{e: e, ctx: ctx, src: src}}
	defer func() {
		for _, c := range conns {
			c.close()
		}
	}()
	first := conns[0]

	tree, targets, err := e.collect(ctx, src)
	if err != nil {
		return Summary{}, err
	}

	var mirror *mirrorPlan
	if e.mirrors() {
		if mirror, targets, err = e.planMirror(ctx, first, tree, targets); err != nil {
			return Summary{}, err
		}
	}

	plan := Plan{DryRun: e.opts.DryRun}
	for _, t := range targets {
		plan.Files = append(plan.Files, t.file)
		plan.Bytes += t.file.Size
	}
	if mirror != nil {
		plan.Deletes, plan.DeleteDirs, plan.DeleteRefused = mirror.deletes, mirror.dirs, mirror.refused
	}
	if e.opts.OnPlan != nil {
		e.opts.OnPlan(plan)
	}

	if e.opts.DryRun {
		return e.dryRunSummary(start, plan, mirror), nil
	}

	if len(targets) == 0 && !mirror.pending() {
		// A job keeping a copy in step finds every file unchanged on most
		// polls, which is no more news than an empty directory is. A scheduled
		// run is: someone will want to know whether last night's took place.
		attrs := []any{logging.KeyEvent, logging.EventScan}
		s := Summary{Elapsed: e.now().Sub(start)}
		if mirror != nil {
			s.Unchanged = mirror.unchanged
			attrs = append(attrs, "unchanged", s.Unchanged)
			if mirror.refused {
				// Reported once already; noted again quietly.
				_ = e.deleteExtraneous(ctx, first, mirror, &s)
			}
		}
		level := slog.LevelDebug
		if e.scheduled() {
			level = slog.LevelInfo
		}
		e.log.Log(ctx, level, "nothing to transfer", attrs...)
		if mirror != nil && e.opts.OnSummary != nil {
			e.opts.OnSummary(s)
		}
		return s, nil
	}

	// Files the size cap turns away are reported here, before anything is
	// opened. They need nothing from the destination, and a file that will
	// never be sent can sit in the source directory for weeks: a watcher
	// connecting on every poll just to say so again was pure cost.
	collector := &Collector{}
	sendable := make([]target, 0, len(targets))
	for i, t := range targets {
		t.index, t.total = i+1, len(targets)
		if t.overSizeCap {
			e.report(ctx, collector, Result{
				Index: t.index, Total: t.total, Path: t.file.Path, Bytes: t.file.Size,
				Outcome: Skipped, Reason: ReasonSizeLimit, Recurring: t.recurring,
			})
			continue
		}
		sendable = append(sendable, t)
	}

	s := collector.Summary()
	if len(sendable) > 0 {
		if s, err = e.transferAll(ctx, &conns, sendable, mirror, collector); err != nil {
			if ctx.Err() != nil {
				// Asked to stop: the files under way were finished and nothing
				// after them was started. What the cycle did get through is
				// still worth a summary, and so is what it left.
				s.Interrupted = true
				s.NotStarted = len(targets) - s.Total
				s = e.finishCycle(start, s)
			}
			return s, err
		}
	}

	if mirror != nil {
		s.Unchanged = mirror.unchanged
		if err := e.deleteExtraneous(ctx, first, mirror, &s); err != nil {
			s.Interrupted = true
			return e.finishCycle(start, s), err
		}
	}
	return e.finishCycle(start, s), nil
}

// transferAll opens a connection for each worker and hands them the files.
func (e *Engine) transferAll(ctx context.Context, conns *[]*conn, sendable []target, mirror *mirrorPlan, collector *Collector) (Summary, error) {
	first := (*conns)[0]
	if first.dst == nil {
		dst, err := e.opts.NewDst(ctx)
		if err != nil {
			return Summary{}, err
		}
		first.dst = dst
	}
	var err error
	if *conns, err = e.openConnections(ctx, *conns, len(sendable)); err != nil {
		return Summary{}, err
	}

	var idx *destIndex
	if mirror != nil {
		idx = mirror.idx
	}
	if idx == nil {
		if idx, err = buildDestIndex(ctx, first.dst, targetDirs(sendable)); err != nil {
			return Summary{}, err
		}
	}
	if idx.caseInsensitive {
		markCaseCollisions(sendable)
	}
	return e.dispatch(ctx, *conns, sendable, idx, collector)
}

// dryRunSummary records and reports what a dry run found, which is all a dry
// run does.
func (e *Engine) dryRunSummary(start time.Time, plan Plan, mirror *mirrorPlan) Summary {
	s := Summary{Total: len(plan.Files), Bytes: plan.Bytes, Elapsed: e.now().Sub(start), PlannedOnly: true}
	attrs := []any{logging.KeyEvent, logging.EventSummary, "files", s.Total, logging.KeyBytes, s.Bytes}
	if mirror != nil {
		s.Unchanged = mirror.unchanged
		attrs = append(attrs, "unchanged", s.Unchanged)
		if e.cfg.DeleteExtraneous {
			if mirror.refused {
				s.DeleteRefused, s.DeleteLimit = len(mirror.deletes), e.cfg.MaxDelete
				attrs = append(attrs, "delete_refused", s.DeleteRefused, "max_delete", s.DeleteLimit)
			} else {
				s.Deleted, s.DeletedDirs = len(mirror.deletes), len(mirror.dirs)
				attrs = append(attrs, "deleted", s.Deleted, "deleted_dirs", s.DeletedDirs)
			}
		}
	}
	e.log.Info("dry run complete", attrs...)
	if e.opts.OnSummary != nil {
		e.opts.OnSummary(s)
	}
	return s
}

// finishCycle records the summary of a cycle that ran to the end, or of one
// that was asked to stop part way, which is logged as interrupted with the
// count of files it never started.
func (e *Engine) finishCycle(start time.Time, s Summary) Summary {
	s.Elapsed = e.now().Sub(start)
	summary := []any{
		logging.KeyEvent, logging.EventSummary,
		"files", s.Total, "succeeded", s.Succeeded, "skipped", s.Skipped, "failed", s.Failed,
		logging.KeyBytes, s.Bytes, logging.KeyDurationMS, s.Elapsed.Milliseconds(),
	}
	if s.DirsRemoved > 0 {
		// Only when it happened: a job that does not prune should not carry a
		// zero for it in every summary it ever writes.
		summary = append(summary, "dirs_removed", s.DirsRemoved)
	}
	// A job keeping a copy in step always says how much was already in
	// step and how much it deleted, zero included: those are its results.
	if e.cfg.OnExists == config.OnExistsUpdate {
		summary = append(summary, "unchanged", s.Unchanged)
	}
	if e.cfg.DeleteExtraneous {
		summary = append(summary, "deleted", s.Deleted, "deleted_dirs", s.DeletedDirs)
		if s.DeleteFailed > 0 {
			summary = append(summary, "delete_failed", s.DeleteFailed)
		}
		if s.DeleteRefused > 0 {
			summary = append(summary, "delete_refused", s.DeleteRefused)
		}
	}
	if s.Interrupted {
		summary = append(summary, "not_started", s.NotStarted)
		e.log.Warn("cycle interrupted", summary...)
	} else {
		e.log.Info("cycle complete", summary...)
	}
	if e.opts.OnSummary != nil {
		e.opts.OnSummary(s)
	}
	return s
}

// openConnections gives each worker its own pair, adding to conns, whose
// first pair is the one the cycle already holds for scanning and for the
// destination listing.
//
// There is no point in more workers than files, and the count is what bounds
// how many connections a cycle holds open at once.
func (e *Engine) openConnections(ctx context.Context, conns []*conn, targets int) ([]*conn, error) {
	workers := min(e.cfg.Workers, targets)
	for len(conns) < workers {
		s, err := e.opts.NewSrc(ctx)
		if err != nil {
			return conns, err
		}
		d, err := e.opts.NewDst(ctx)
		if err != nil {
			_ = s.Close()
			return conns, err
		}
		conns = append(conns, &conn{e: e, ctx: ctx, src: s, dst: d})
	}
	return conns, nil
}

// dispatch hands the targets to the workers and waits for them to finish.
//
// A file that fails is reported rather than returned, so one bad file does not
// end the cycle; that includes a connection that could not be rebuilt for it.
// Only a cancelled run comes back as an error.
func (e *Engine) dispatch(ctx context.Context, conns []*conn, targets []target, idx *destIndex, collector *Collector) (Summary, error) {
	jobs := make(chan target)

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		defer close(jobs)
		for _, t := range targets {
			select {
			case jobs <- t:
			case <-gctx.Done():
				return gctx.Err()
			}
		}
		return nil
	})
	for _, c := range conns {
		g.Go(func() error {
			for t := range jobs {
				if err := gctx.Err(); err != nil {
					return err
				}
				e.report(gctx, collector, e.attempt(gctx, c, t, idx))
			}
			return nil
		})
	}

	err := g.Wait()
	e.removeLeftovers(ctx, conns[0])
	if err != nil {
		return collector.Summary(), err
	}

	summary := collector.Summary()
	summary.DirsRemoved = e.pruneEmptied(ctx, conns[0], collector.Emptied())
	return summary, nil
}

// pruneEmptied removes the sending side's directories that this cycle took the
// last file out of.
//
// Only directories a file was actually moved out of are considered, and only
// while they are still empty when the time comes: a directory that was already
// empty before the cycle, or that something else has written to since, is left
// alone. The sending root is never a candidate, since a job whose own directory
// disappears has nothing to watch.
//
// Failing to remove one is a warning rather than a failure. The files reached
// the destination, which is the job; a directory that could not be tidied away
// will be tried again next cycle.
func (e *Engine) pruneEmptied(ctx context.Context, c *conn, dirs []string) int {
	if !e.cfg.RemoveEmptyDirs || e.cfg.PostAction == config.PostNone || len(dirs) == 0 {
		return 0
	}
	if err := c.ensure(); err != nil {
		e.log.Warn("could not reach the sending side to remove empty directories",
			logging.KeyEvent, logging.EventPostAction, logging.KeyError, err.Error())
		return 0
	}

	removed := 0
	for _, dir := range dirs {
		entries, err := c.src.List(ctx, dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// Something else removed it first, which is the outcome anyway.
			continue
		case err != nil:
			e.log.Warn("could not list a directory to see whether it is empty",
				logging.KeyEvent, logging.EventPostAction,
				logging.KeySrc, e.source(dir), logging.KeyError, err.Error())
			continue
		case len(entries) > 0:
			continue
		}

		if err := c.src.Remove(ctx, dir); err != nil {
			e.log.Warn("could not remove an empty directory",
				logging.KeyEvent, logging.EventPostAction,
				logging.KeySrc, e.source(dir), logging.KeyError, err.Error())
			continue
		}
		removed++
		e.log.Info("removed empty directory",
			logging.KeyEvent, logging.EventPostAction, logging.KeySrc, e.source(dir))
	}
	return removed
}

// conn is one worker's pair of connections, which it can rebuild.
//
// Rebuilding matters for retrying: a dropped connection is the likeliest reason
// a transfer failed, and trying again over the same dead one would fail in the
// same way.
type conn struct {
	e *Engine
	// ctx is the cycle's context, which every connection is opened with,
	// including one rebuilt from inside a worker. A connection may keep that
	// context for as long as it lives — an SMB share does, and fails every call
	// once it is done — so it must not be the worker group's, which ends as
	// soon as the workers do: worker 0's connection is used after that, to
	// remove the directories the cycle emptied.
	ctx context.Context
	src fsys.FS
	dst fsys.FS
}

// ensure opens whatever is not currently connected.
func (c *conn) ensure() error {
	if c.src != nil && c.dst != nil {
		return nil
	}
	c.close()

	src, err := c.e.opts.NewSrc(c.ctx)
	if err != nil {
		return err
	}
	dst, err := c.e.opts.NewDst(c.ctx)
	if err != nil {
		_ = src.Close()
		return err
	}
	c.src, c.dst = src, dst
	return nil
}

// invalidate drops the connections so that the next ensure rebuilds them.
func (c *conn) invalidate() { c.close() }

func (c *conn) close() {
	if c.src != nil {
		_ = c.src.Close()
	}
	if c.dst != nil {
		_ = c.dst.Close()
	}
	c.src, c.dst = nil, nil
}

// target is a file the cycle will handle. Files rejected by the size limit are
// carried along so that they appear in the plan and in the summary, but are
// reported without being handed to a worker.
type target struct {
	file         scan.File
	overSizeCap  bool
	recurring    bool
	index, total int
	// collidesWith names another file of this cycle that the destination
	// would store under the same name, because it does not distinguish case.
	collidesWith string
	// modTime is the source's modification time to the second, which
	// on_exists: update gives the copy, and decided marks a file update has
	// already compared and found new or changed. A file it could not compare
	// before the transfers is compared again by its worker.
	modTime time.Time
	decided bool
	// before is the source as it was before any of it was read, or nil while
	// it has not been looked at or could not be; see [Engine.noteSource].
	before *fsys.FileInfo
}

// markCaseCollisions finds files that differ only in case, for a destination
// that does not tell them apart.
//
// A case sensitive source can hold A.csv and a.csv side by side; a Windows or
// macOS disk or an SMB share cannot. Sending both would leave whichever arrived
// last, report both as delivered, and with post_action delete or move take both
// sources away — one of the two files lost with nothing to show for it. Neither
// is sent: there is no telling which one the destination should end up with.
//
// Whole paths are compared, so Invoices/a.csv and invoices/a.csv collide too.
// A file the size cap turned away is not written, and collides with nothing.
func markCaseCollisions(targets []target) {
	byFolded := map[string][]int{}
	for i, t := range targets {
		if t.overSizeCap {
			continue
		}
		folded := strings.ToLower(t.file.Path)
		byFolded[folded] = append(byFolded[folded], i)
	}
	for _, group := range byFolded {
		if len(group) < 2 {
			continue
		}
		for _, i := range group {
			other := group[0]
			if other == i {
				other = group[1]
			}
			targets[i].collidesWith = targets[other].file.Path
		}
	}
}

// collect scans, waits for files to settle and applies the size limit. It
// also returns everything the last scan found, settled or not, which is what
// the sending side has as far as delete_extraneous is concerned.
func (e *Engine) collect(ctx context.Context, src fsys.FS) (scan.Tree, []target, error) {
	tree, err := scan.Walk(ctx, src, e.cfg.Recursive, e.filter)
	if err != nil {
		return scan.Tree{}, nil, err
	}
	files := tree.Files
	stable := e.stab.Observe(files)

	// Where the next cycle is not a moment away, the files are observed twice
	// with the settle duration in between. A one-shot run has no other cycle to
	// compare with, and a scheduled one would leave what is new for the next
	// run. There is nothing to wait for when every file has settled, as those
	// have that were there at the last run and are still the same.
	if (e.opts.Single || e.scheduled()) && len(stable) < len(files) {
		if !sleep(ctx, e.cfg.StableDuration) {
			return scan.Tree{}, nil, ctx.Err()
		}
		if tree, err = scan.Walk(ctx, src, e.cfg.Recursive, e.filter); err != nil {
			return scan.Tree{}, nil, err
		}
		files = tree.Files
		stable = e.stab.Observe(files)
	}

	limit := e.cfg.MaxFileSizeMB * 1024 * 1024
	targets := make([]target, 0, len(stable))
	seen := make(map[string]bool)
	for _, f := range stable {
		t := target{file: f}
		if limit > 0 && f.Size > limit {
			t.overSizeCap = true
			t.recurring = e.noteOversize(f)
			seen[f.Path] = true
		}
		targets = append(targets, t)
	}
	e.forgetOversize(seen)
	e.log.Debug("scan complete",
		logging.KeyEvent, logging.EventScan,
		"found", len(files), "settled", len(stable))
	return tree, targets, nil
}

// noteOversize records a file that exceeds the size cap, and reports whether
// the same file has already been reported. The first sighting is written at
// warn and later ones at debug, so a file that will never be sent does not
// repeat the same warning on every poll.
//
// Whether the stabilizer has just seen the file for the first time cannot
// answer this. A settled file never has been: it is not settled the first time
// it is seen, and by the time it settles it is no longer new. Keying the
// suppression off that made the warning unreachable for any job with a
// stable_duration, which is every job that is not in a test.
func (e *Engine) noteOversize(f scan.File) bool {
	prev, reported := e.oversize[f.Path]
	e.oversize[f.Path] = f
	// A file that grew, shrank or was rewritten is news again: it is not the
	// file that was reported, and staying quiet would hide that this one is
	// not moving either.
	return reported && prev.Size == f.Size && prev.ModTime.Equal(f.ModTime)
}

// forgetOversize drops files that are no longer over the cap, so that one which
// comes back is reported again and the map does not grow without end.
func (e *Engine) forgetOversize(seen map[string]bool) {
	for path := range e.oversize {
		if !seen[path] {
			delete(e.oversize, path)
		}
	}
}

func targetDirs(targets []target) []string {
	seen := map[string]bool{}
	var dirs []string
	for _, t := range targets {
		d := fsys.Dir(t.file.Path)
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	return dirs
}
