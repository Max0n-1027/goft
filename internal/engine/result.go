/*
Package engine runs transfer cycles.

The engine is direction agnostic. It is handed a sending [fsys.FS] and a
receiving one and moves files between them the same way whichever of them is
local, so upload and download are the same code path. The direction is used
only to name things: each log record gives a file's full location on the
machine it is on. The post-transfer move, which only send allows, is ruled out
for recv when the configuration is validated.

A cycle scans the sending side, waits for each file to stop changing, lists the
receiving directories once to decide what is already there, and then hands the
files to a pool of workers. Cycles run one at a time: [Engine.Serve] starts the
next one only after the previous has finished, which is what makes it
impossible for a file to be picked up again while it is still being sent, and
removes the need to track anything in flight.

Each file is written to the destination under a temporary name, verified, and
only then renamed onto its real name, so a name on the receiving side never
refers to a partial file. A failure is reported as a [Result] rather than
returned, so that one bad file does not end the cycle; failures that could
plausibly go differently next time are retried over a rebuilt connection, which
[Retryable] decides. The source is looked at before it is read, afterwards and
once more before it is deleted or moved, so that a file still being written is
neither published nor lost. A temporary file whose connection was gone before it
could be removed is removed over a later one.

A job keeping a copy in step adds two things to a cycle. With on_exists:
update, the files whose copy already has the same size and modification time
are taken out before the transfers, and a copy that is sent is given the
source's time before it is renamed into place. With delete_extraneous, the
receiving side is walked with the job's own filters once the transfers are
done, and what the sending side does not have is deleted: files first, then
the directories that leaves empty. max_delete holds every deletion back when
there would be more than it allows, and so does a directory that could not be
listed. Each deletion is reported as a [Deletion].
*/
package engine

import (
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/scan"
)

// Outcome is what happened to one file.
type Outcome string

// Possible outcomes.
const (
	Success Outcome = "success"
	Skipped Outcome = "skipped"
	Failed  Outcome = "failed"
)

// Reason explains a skip.
type Reason string

// Skip reasons.
//
// ReasonUnchanged is on_exists: update finding the copy the same size and
// modification time as the source. It is the usual state of every file such a
// job looks at, so it is recorded at debug level only.
const (
	ReasonAlreadyExists Reason = "already_exists"
	ReasonIdentical     Reason = "identical"
	ReasonSizeLimit     Reason = "size_limit"
	ReasonUnchanged     Reason = "unchanged"
)

// Result describes the handling of a single file.
type Result struct {
	// Index is the file's 1-based position within the cycle and Total the
	// number of files in it, so that progress can be shown as 3/12.
	Index int
	Total int
	// Path is the file relative to the sending root.
	Path string
	// Bytes is what was actually transferred, which for a file that was
	// skipped or that failed is the size it would have been. The cycle
	// [Summary] counts only the bytes that did move, so the two differ after a
	// failure and are meant to.
	Bytes int64
	// Elapsed covers the attempt that settled the outcome, from deciding what
	// to do about the file to its post-transfer action. Earlier attempts and
	// the pauses between them are left out, so that the rate worked out from
	// it is the rate the file actually moved at.
	Elapsed time.Duration
	// Outcome is what happened, and Reason why, when a file was skipped.
	Outcome Outcome
	Reason  Reason
	// Err explains a failure.
	Err error
	// SrcHash and DstHash are the digests that were compared, valid only when
	// Hashed is set. They match on success by definition.
	SrcHash uint64
	DstHash uint64
	// Hashed marks a transfer that was verified by digest.
	Hashed bool
	// Attempts counts the tries this file took, including the one that worked.
	Attempts int
	// postActionFailed marks a file that arrived intact but whose source could
	// not be tidied up afterwards, so that it is not sent all over again.
	postActionFailed bool
	// Recurring marks a condition that was already reported on an earlier
	// cycle, so it can be logged once loudly and quietly from then on.
	Recurring bool
}

// sourceGone reports whether the post-transfer action took the file off the
// sending side.
//
// A skip for a file that is already at the destination is not one of these: no
// transfer happened, so the source was left alone, and the directory holding it
// is no emptier than it was.
func (r Result) sourceGone() bool {
	if r.postActionFailed {
		return false
	}
	return r.Outcome == Success || (r.Outcome == Skipped && r.Reason == ReasonIdentical)
}

// RateMiBs is how fast the file moved, in MiB/s. It means something only for a
// file that was sent: a skip's bytes are the size of a file that stayed put,
// and its time is how long deciding took.
func (r Result) RateMiBs() float64 {
	if r.Elapsed <= 0 {
		return 0
	}
	return float64(r.Bytes) / (1 << 20) / r.Elapsed.Seconds()
}

// Level is the severity this result is reported at. Both the JSON log and the
// console use it, which is what keeps the single verbosity knob honest.
func (r Result) Level() slog.Level {
	switch {
	case r.Outcome == Failed:
		return slog.LevelError
	case r.Reason == ReasonSizeLimit && r.Recurring, r.Reason == ReasonUnchanged:
		return slog.LevelDebug
	case r.Reason == ReasonSizeLimit:
		return slog.LevelWarn
	default:
		return slog.LevelInfo
	}
}

// Summary aggregates the results of one cycle.
type Summary struct {
	// Total is every file the cycle considered, and the three counts below
	// divide it up.
	Total     int
	Succeeded int
	Skipped   int
	Failed    int

	// Bytes counts only what was actually transferred.
	Bytes int64
	// Elapsed is how long the cycle took from scan to summary.
	Elapsed time.Duration
	// DirsRemoved counts the directories the cycle emptied and then removed,
	// which only happens with remove_empty_dirs.
	DirsRemoved int
	// Unchanged counts the files on_exists: update found already up to date,
	// which were therefore never part of the cycle's plan and are not in
	// Total.
	Unchanged int
	// Deleted counts the files delete_extraneous deleted from the receiving
	// side, or in a dry run would have, and DeletedDirs the directories.
	// DeleteFailed counts both kinds it could not delete.
	Deleted      int
	DeletedDirs  int
	DeleteFailed int
	// DeleteRefused counts the files delete_extraneous found and left alone,
	// because there were more than DeleteLimit, the job's max_delete.
	// RefusalRecurring marks the same refusal an earlier cycle already
	// reported, which is not news.
	DeleteRefused    int
	DeleteLimit      int
	RefusalRecurring bool
	// Interrupted marks a cycle that was asked to stop part way. The files
	// under way were finished; NotStarted counts the ones never begun.
	Interrupted bool
	NotStarted  int
	// PlannedOnly marks a dry run, where nothing was sent and the counts
	// describe what would have been.
	PlannedOnly bool
}

// Collector accumulates results from the workers.
type Collector struct {
	mu sync.Mutex
	s  Summary
	// emptied holds the directories a file was taken out of, which is where an
	// empty one can have appeared.
	emptied map[string]bool
}

// Add folds one result into the summary.
func (c *Collector) Add(r Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.s.Total++
	switch r.Outcome {
	case Success:
		c.s.Succeeded++
		c.s.Bytes += r.Bytes
	case Skipped:
		c.s.Skipped++
	case Failed:
		c.s.Failed++
	}
	if r.sourceGone() {
		if dir := fsys.Dir(r.Path); dir != "" {
			if c.emptied == nil {
				c.emptied = map[string]bool{}
			}
			c.emptied[dir] = true
		}
	}
}

// Emptied lists the directories the cycle took a file out of, deepest first so
// that a parent is considered only once its children have been dealt with.
//
// Every directory on the way up to the root is included, because removing the
// last subdirectory of a directory empties that one too.
func (c *Collector) Emptied() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	all := map[string]bool{}
	for dir := range c.emptied {
		for d := dir; d != ""; d = fsys.Dir(d) {
			all[d] = true
		}
	}

	dirs := slices.Collect(maps.Keys(all))
	sortDeepestFirst(dirs)
	return dirs
}

// Summary returns the aggregate so far.
func (c *Collector) Summary() Summary {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.s
}

// Plan is the set of files a cycle is about to handle, reported before any
// transfer starts so that the console can print a header.
type Plan struct {
	// Files are the transfer candidates, and Bytes their combined size.
	Files []scan.File
	Bytes int64
	// Deletes are the files on the receiving side that delete_extraneous
	// will delete once the transfers are done, and DeleteDirs the directories
	// that leaves empty. DeleteRefused marks a plan with more of them than
	// max_delete allows, so that none will be.
	Deletes       []scan.File
	DeleteDirs    []string
	DeleteRefused bool
	// DryRun marks a plan that will not be acted on.
	DryRun bool
}

// Deletion is what became of one file or directory that delete_extraneous
// deleted from the receiving side, or tried to.
type Deletion struct {
	// Path is relative to the receiving root, and Dir marks a directory.
	Path string
	Dir  bool
	// Size is the size of a file, which is gone once Err is nil.
	Size int64
	// Err explains a failure.
	Err error
}

// Level is the severity this deletion is reported at.
func (d Deletion) Level() slog.Level {
	if d.Err != nil {
		return slog.LevelError
	}
	return slog.LevelInfo
}
