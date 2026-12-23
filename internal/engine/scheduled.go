package engine

import (
	"context"
	"time"

	"github.com/Max0n-1027/goft/internal/logging"
)

const (
	// maxLateness is how long after its time a scheduled run may still start,
	// or be tried again when it failed. A nightly job is often one that must
	// not run by day, so a run that cannot be had near its time is given up on.
	maxLateness = time.Hour
	// scheduledRetry is the pause before a failed run is first tried again.
	scheduledRetry = 10 * time.Second
	// clockCheck is how often the clock is looked at while waiting.
	clockCheck = time.Minute
)

// scheduled reports whether the cycles are ones a schedule makes due. A job
// with a schedule that is run by hand is run at once, like any other.
func (e *Engine) scheduled() bool { return e.schedule != nil && !e.opts.Single }

// serveScheduled is [Engine.Serve] for a job with a schedule: a cycle runs when
// one is due rather than poll_interval after the last, and none runs at the
// start.
//
// Runs never overlap. One that comes due while another is under way is left
// out, as is one whose time passed while the machine slept, unless it woke soon
// enough after.
func (e *Engine) serveScheduled(ctx context.Context) error {
	var last time.Time // when the run last dealt with was due
	failures := 0
	for {
		from := e.wallClock()
		if ahead := last.Sub(from); ahead > 0 && ahead <= maxLateness {
			// The clock was put back a little, as it is when it is corrected.
			// The run it has gone back to before has been had.
			from = last
		}
		due := e.schedule.Next(from)
		if due.IsZero() {
			// No date fits the schedule for years to come, which one did when
			// the job started. There is nothing left to do but be stopped.
			<-ctx.Done()
			return nil
		}
		if missed := e.schedule.Next(last); !last.IsZero() && missed.Before(due) {
			e.warnMissed(missed)
		}

		e.base.Info("waiting for the next run",
			logging.KeyEvent, logging.EventLifecycle, "next_run", due.Format(time.RFC3339))
		if !e.waitUntil(ctx, due) {
			return nil
		}
		switch late := e.wallClock().Sub(due); {
		case late < 0:
			// The clock was put back a long way, so that the run waited for
			// may be years off. Which one is next has to be asked again.
			last = time.Time{}
			continue
		case late > maxLateness:
			e.warnMissed(due)
		default:
			if failures = e.runScheduled(ctx, due, failures); ctx.Err() != nil {
				return nil
			}
		}
		last = due
	}
}

// warnMissed records that the run due at due was left out.
func (e *Engine) warnMissed(due time.Time) {
	e.base.Warn("scheduled run missed",
		logging.KeyEvent, logging.EventLifecycle,
		"due", due.Format(time.RFC3339), "late_ms", e.wallClock().Sub(due).Milliseconds())
}

// runScheduled runs the cycle that was due at due. One that could not run at
// all, as when the server cannot be reached, is tried again until maxLateness
// has passed or the next run is due: that one may be a day away, and a server
// is often back within minutes.
//
// failures is how many cycles in a row have failed so far, and what is returned
// is how many have now. The pauses grow with it, from one run to the next as
// well: a job that runs every minute settles for its runs while a server stays
// away, and does not add tries of its own in between.
func (e *Engine) runScheduled(ctx context.Context, due time.Time, failures int) int {
	giveUp := due.Add(maxLateness)
	if next := e.schedule.Next(due); !next.IsZero() && next.Before(giveUp) {
		giveUp = next
	}
	for {
		_, err := e.RunOnce(ctx)
		if err == nil || ctx.Err() != nil {
			return 0
		}
		failures++
		wait := scheduledWait(failures)
		again := e.wallClock().Add(wait)
		if !again.Before(giveUp) {
			e.cycleFailed(err, failures)
			return failures
		}
		e.cycleFailed(err, failures, "retry_in_ms", wait.Milliseconds())
		if !e.waitUntil(ctx, again) || !e.wallClock().Before(giveUp) {
			// Stopped, or the machine slept through what time there was.
			return failures
		}
	}
}

// scheduledWait is the pause after the failures-th failure in a row, twice as
// long each time up to maxCycleBackoff.
func scheduledWait(failures int) time.Duration {
	wait := scheduledRetry
	for i := 1; i < failures && wait < maxCycleBackoff; i++ {
		wait *= 2
	}
	return min(wait, maxCycleBackoff)
}

// waitUntil waits for the clock to reach at, and reports whether the job goes
// on rather than having been stopped. It also returns when the clock is put
// back by more than maxLateness, since at then no longer means what it did.
//
// The wait is made of short ones, with a look at the clock after each. A timer
// runs on a clock that stands still while the machine sleeps, on some systems,
// and does not follow when the time is set, so one set for tonight could go off
// tomorrow at noon.
func (e *Engine) waitUntil(ctx context.Context, at time.Time) bool {
	last := e.wallClock()
	for {
		now := e.wallClock()
		if !now.Before(at) || last.Sub(now) > maxLateness {
			return ctx.Err() == nil
		}
		last = now
		if !sleep(ctx, min(at.Sub(now), clockCheck)) {
			return false
		}
	}
}

// wallClock is the time without a reading of the monotonic clock, which would
// otherwise be what two times are compared by.
func (e *Engine) wallClock() time.Time { return e.now().Round(0) }
