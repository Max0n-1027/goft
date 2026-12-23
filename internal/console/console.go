// Package console prints a human readable account of a run to stdout, separate
// from the JSON log.
package console

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/engine"
	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/verify"
)

// Console renders transfer progress for a person rather than for a log parser.
//
// Its verbosity follows log.level: there is no separate console setting, so
// raising --log-level makes both outputs more detailed at once.
type Console struct {
	mu    sync.Mutex
	w     io.Writer
	p     *i18n.Printer
	level slog.Level
	color bool

	job       string
	direction config.Direction
	local     string
	remote    string

	// A watching run reports a cycle only once it is over, so that polls where
	// nothing actually moved stay silent. A one-shot run prints as it goes,
	// because someone is waiting to watch it happen.
	buffered bool
	pending  []string
	notable  bool

	// headed is whether this cycle's header has been printed, and total how
	// many files it named, which sets the width of each line's counter.
	headed bool
	total  int
}

// Options configures a console.
type Options struct {
	// Writer is where the output goes, normally stdout.
	Writer io.Writer
	// Printer is the language to write in. Nil means English.
	Printer *i18n.Printer
	// Level follows log.level: it decides which results are worth a line.
	Level slog.Level
	// Color turns on ANSI colouring, and should only be set for a terminal.
	Color bool
	// Job names the job in the header.
	Job string
	// Direction picks the arrow drawn between the two locations.
	Direction config.Direction
	// Local and Remote are the two ends, printed either side of the arrow.
	Local  string
	Remote string

	// Buffered holds a cycle's output back until the cycle ends, and drops it
	// if nothing was transferred and nothing needs attention. Set it for a
	// job the service runs, not for one-shot runs.
	Buffered bool
}

// New builds a console.
func New(o Options) *Console {
	p := o.Printer
	if p == nil {
		p = i18n.English
	}
	return &Console{
		w:         o.Writer,
		p:         p,
		level:     o.Level,
		color:     o.Color,
		job:       o.Job,
		direction: o.Direction,
		local:     o.Local,
		remote:    o.Remote,
		buffered:  o.Buffered,
	}
}

// emit prints a line, or holds it back until the cycle is judged worth showing.
func (c *Console) emit(line string) {
	if c.buffered {
		c.pending = append(c.pending, line)
		return
	}
	fmt.Fprintln(c.w, line)
}

// Plan prints the header for a cycle, and for a dry run the list of files that
// would be transferred.
func (c *Console) Plan(p engine.Plan) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.pending, c.notable = nil, false
	c.headed, c.total = false, len(p.Files)

	// A polling cycle that found nothing stays silent.
	if len(p.Files) == 0 && len(p.Deletes) == 0 && len(p.DeleteDirs) == 0 && !p.DryRun {
		return
	}

	if p.DryRun {
		c.notable, c.headed = true, true
		c.emit(c.p.Sprintf("goft %s  %s  (dry-run)", c.job, c.route()))
		for _, f := range p.Files {
			c.emit(fmt.Sprintf("  %s %10s", padRight(Printable(f.Path), 40), humanBytes(f.Size)))
		}
		del := c.p.Text(i18n.N("delete"))
		for _, f := range p.Deletes {
			c.emit(fmt.Sprintf("  %s %10s  %s", padRight(Printable(f.Path), 40), humanBytes(f.Size), del))
		}
		for _, d := range p.DeleteDirs {
			c.emit(fmt.Sprintf("  %s %10s  %s", padRight(Printable(d)+"/", 40), "", del))
		}
		return
	}
	c.header(len(p.Files), p.Bytes)
}

// header prints the line a cycle's report opens with.
func (c *Console) header(files int, bytes int64) {
	c.headed = true
	c.emit(c.p.Sprintf("goft %s  %s  (%d files, %s)", c.job, c.route(), files, humanBytes(bytes)))
}

func (c *Console) route() string {
	return fmt.Sprintf("%s %s %s", c.local, c.direction.Arrow(), c.remote)
}

// Result prints one file's outcome, if the current level admits it.
func (c *Console) Result(r engine.Result) {
	if r.Level() < c.level {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	digits := len(fmt.Sprint(r.Total))
	status := c.paint(r)

	line := fmt.Sprintf("[%*d/%d] %s %10s  %s %6.1fs",
		digits, r.Index, r.Total, padRight(Printable(r.Path), 40), humanBytes(r.Bytes), status, r.Elapsed.Seconds())

	switch {
	case r.Err != nil:
		line += "  " + c.cause(r.Err)
	case r.Reason != "":
		line += "  " + c.reason(r.Reason)
	}
	if r.Attempts > 1 {
		line += "  " + c.p.Sprintf("(attempt %d)", r.Attempts)
	}
	if c.level <= slog.LevelDebug {
		if r.Hashed {
			line += "  " + verify.Format(r.DstHash)
		}
		// Only a file that was sent has a rate. A skip's bytes are the size of
		// a file that stayed put, and its time is how long deciding took.
		if r.Outcome == engine.Success {
			line += fmt.Sprintf("  %.1f MiB/s", r.RateMiBs())
		}
	}

	// A cycle is worth showing if something moved, or if something needs
	// attention. Repeatedly skipping the same files is neither.
	if r.Outcome != engine.Skipped || r.Level() >= slog.LevelWarn {
		c.notable = true
	}
	c.emit(line)
}

// Deleted prints what became of a file or directory delete_extraneous
// deleted, or failed to.
func (c *Console) Deleted(d engine.Deletion) {
	if d.Level() < c.level {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.headed {
		// A directory that could not be listed is no part of the plan, which
		// may then have had nothing in it.
		c.header(c.total, 0)
	}
	name, size := Printable(d.Path), humanBytes(d.Size)
	if d.Dir {
		name, size = name+"/", ""
	}
	// The marker takes the width of the transfers' counters, [1/2] or
	// [ 1/10], so that names and sizes line up with theirs.
	digits := len(fmt.Sprint(c.total))
	marker := padRight("[-]", 2*digits+3)
	line := fmt.Sprintf("%s %s %10s  ", marker, padRight(name, 40), size)
	if d.Err != nil {
		line += c.label(i18n.N("failed"), ansiRed) + "  " + c.cause(d.Err)
	} else {
		line += c.paintWord(c.p.Text(i18n.N("deleted")), ansiYellow)
	}
	// Deleting is something moving, as much as sending is.
	c.notable = true
	c.emit(line)
}

// CycleError reports a cycle that never got going, such as a remote that
// cannot be reached. Without this a watching run with the console on would show
// nothing at all while failing every poll.
func (c *Console) CycleError(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Whatever the cycle had already reported — the header naming the files it
	// found — is worth seeing alongside the reason it got no further, so the
	// two go out together.
	c.pending = append(c.pending, fmt.Sprintf("goft %s  %s", c.job, c.cause(err)))
	c.flush()
}

// flush writes out anything the cycle has been holding back and starts afresh.
//
// It is written in one piece: with several jobs sharing stdout, a cycle's
// lines would otherwise be interleaved with another job's.
func (c *Console) flush() {
	if len(c.pending) > 0 {
		io.WriteString(c.w, strings.Join(c.pending, "\n")+"\n")
	}
	c.pending, c.notable = nil, false
}

// Summary closes out a cycle.
func (c *Console) Summary(s engine.Summary) {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch {
	case s.PlannedOnly:
		c.emit(c.p.Sprintf("%d files, %s would be transferred (nothing was sent)",
			s.Total, humanBytes(s.Bytes)))
	case s.Interrupted:
		// Worth seeing even when nothing had moved yet: the run was stopped,
		// and what it left undone is part of the answer.
		c.notable = true
		c.emit(c.p.Sprintf("%d files: %d transferred (%s), %d skipped, %d failed, %d not started  interrupted after %.1fs",
			s.Total+s.NotStarted, s.Succeeded, humanBytes(s.Bytes), s.Skipped, s.Failed, s.NotStarted, s.Elapsed.Seconds()))
	case s.Total > 0:
		c.emit(c.p.Sprintf("%d files: %d transferred (%s), %d skipped, %d failed  in %.1fs",
			s.Total, s.Succeeded, humanBytes(s.Bytes), s.Skipped, s.Failed, s.Elapsed.Seconds()))
	}
	c.mirrorSummary(s)

	if c.buffered {
		if c.notable {
			c.flush()
		}
		c.pending, c.notable = nil, false
	}
}

// mirrorSummary adds what a job keeping a copy in step found to the summary:
// the files already up to date, and what was deleted or refused.
//
// A cycle that found every file up to date and nothing to delete has printed
// no header, so one is printed first: a count on its own would not say which
// job it was about.
func (c *Console) mirrorSummary(s engine.Summary) {
	if !c.headed && s.Unchanged+s.DeleteRefused > 0 {
		c.header(0, 0)
	}
	switch {
	case s.PlannedOnly && s.DeleteRefused > 0:
		c.emit(c.p.Sprintf("%d files to delete, more than max_delete %d allows: none would be deleted",
			s.DeleteRefused, s.DeleteLimit))
	case s.PlannedOnly && s.Deleted+s.DeletedDirs > 0:
		c.emit(c.p.Sprintf("%d files and %d directories would be deleted", s.Deleted, s.DeletedDirs))
	case s.DeleteRefused > 0:
		// Worth seeing the first time; while it stands it is not news.
		if !s.RefusalRecurring {
			c.notable = true
		}
		c.emit(c.p.Sprintf("%d files to delete, more than max_delete %d allows: none was deleted",
			s.DeleteRefused, s.DeleteLimit))
	}
	if !s.PlannedOnly && s.Deleted+s.DeletedDirs+s.DeleteFailed > 0 {
		c.emit(c.p.Sprintf("%d files and %d directories deleted, %d could not be", s.Deleted, s.DeletedDirs, s.DeleteFailed))
	}
	if s.Unchanged > 0 {
		c.emit(c.p.Sprintf("%d files unchanged", s.Unchanged))
	}
}

// ANSI colours, used only when stdout is a terminal.
const (
	ansiReset  = "\033[0m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiRed    = "\033[31m"
)

func (c *Console) paint(r engine.Result) string {
	label, color := i18n.N("ok"), ansiGreen
	switch r.Outcome {
	case engine.Skipped:
		label, color = i18n.N("skipped"), ansiYellow
	case engine.Failed:
		label, color = i18n.N("failed"), ansiRed
	}
	return c.label(label, color)
}

// cause renders an error, which may quote a file's name or a server's reply, for
// the end of a line.
func (c *Console) cause(err error) string { return Printable(c.p.Error(err)) }

// label renders a status word in its colour.
func (c *Console) label(label, color string) string {
	// Pad before colouring: escape sequences would otherwise be counted as
	// characters and throw the column alignment off.
	return c.paintWord(padRight(c.p.Text(label), 8), color)
}

// paintWord colours a word, when the console is in colour.
func (c *Console) paintWord(word, color string) string {
	if !c.color {
		return word
	}
	return color + word + ansiReset
}

// reasons are the words a skip is explained with. In English they are the
// values the log records in its reason field, so that a line on the screen and
// a record in the log can be matched up by eye.
var reasons = map[engine.Reason]string{
	engine.ReasonAlreadyExists: i18n.N("already_exists"),
	engine.ReasonIdentical:     i18n.N("identical"),
	engine.ReasonSizeLimit:     i18n.N("size_limit"),
	engine.ReasonUnchanged:     i18n.N("unchanged"),
}

func (c *Console) reason(r engine.Reason) string {
	if key, ok := reasons[r]; ok {
		return c.p.Text(key)
	}
	return string(r)
}

// humanBytes renders a size the way a person reads it.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}
