package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Max0n-1027/goft/internal/fsys"
)

// clock is the time of a bubble's fake clock, which starts at midnight UTC on
// 2000-01-01, a Saturday, and which put moves as setting a machine's clock, or
// waking it, does: timers do not notice.
type clock struct{ offset atomic.Int64 }

func (c *clock) now() time.Time      { return time.Now().UTC().Add(time.Duration(c.offset.Load())) }
func (c *clock) put(d time.Duration) { c.offset.Add(int64(d)) }

// at is a time on the first days of the bubble's clock.
func at(day, hour, minute int) time.Time {
	return time.Date(2000, time.January, day, hour, minute, 0, 0, time.UTC)
}

// scheduledRun is a service running one scheduled job in a bubble.
type scheduledRun struct {
	t     *testing.T
	clock *clock
	stop  context.CancelFunc
	done  chan error
	// open, when set, decides whether the source can be reached.
	open func() error

	mu     sync.Mutex
	starts []time.Time // when each cycle began

	// rec holds what was logged, and errs the failures the console was told
	// of. Both are for after the end.
	rec  *recorder
	errs []error
}

// startScheduled serves h's job by the schedule expr. It is to be called in a
// bubble.
func startScheduled(t *testing.T, h *harness, expr string, open func() error) *scheduledRun {
	t.Helper()
	h.cfg.Schedule = expr
	s := &scheduledRun{t: t, clock: &clock{}, rec: &recorder{}, done: make(chan error, 1), open: open}
	e := h.engine(s.rec, h.src, h.dst, func(o *Options) {
		o.Single = false
		o.Now = s.clock.now
		o.OnCycleError = func(err error) { s.errs = append(s.errs, err) }
		o.NewSrc = func(context.Context) (fsys.FS, error) {
			s.mu.Lock()
			s.starts = append(s.starts, s.clock.now())
			s.mu.Unlock()
			if s.open != nil {
				if err := s.open(); err != nil {
					return nil, err
				}
			}
			return h.src, nil
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	s.stop = cancel
	go func() { s.done <- e.Serve(ctx) }()
	return s
}

// until lets the fake clock run on to when, as the job's clock reads it.
func (s *scheduledRun) until(when time.Time) {
	s.t.Helper()
	time.Sleep(when.Sub(s.clock.now()))
	synctest.Wait()
}

// end stops the service, which must stop at once and without an error.
func (s *scheduledRun) end() {
	s.t.Helper()
	before := time.Now()
	s.stop()
	if err := <-s.done; err != nil {
		s.t.Errorf("Serve() = %v, want a clean stop", err)
	}
	if took := time.Since(before); took != 0 {
		s.t.Errorf("Serve took %v to stop", took)
	}
}

// cycles are the times the cycles so far began.
func (s *scheduledRun) cycles() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.starts)
}

// began checks when the cycles so far began.
func (s *scheduledRun) began(want ...time.Time) {
	s.t.Helper()
	if got := s.cycles(); !slices.EqualFunc(got, want, time.Time.Equal) {
		s.t.Errorf("cycles began at %v, want %v", got, want)
	}
}

// logged returns those of recs that have a message.
func logged(recs []map[string]any, msg string) []map[string]any {
	return slices.DeleteFunc(slices.Clone(recs), func(r map[string]any) bool { return r["msg"] != msg })
}

func TestAScheduledJobRunsWhenItIsDue(t *testing.T) {
	h := newHarness(t)
	h.cfg.StableDuration = 3 * time.Second
	h.write(h.srcDir, "a.csv", "hello")
	synctest.Test(t, func(t *testing.T) {
		s := startScheduled(t, h, "0 2 * * *", nil)

		s.until(at(1, 1, 59))
		s.began() // nothing at the start, unlike a job that polls
		// The file is new to the job, and arrives in the first run all the
		// same: waiting for the next would take a day.
		s.until(at(1, 2, 1))
		s.began(at(1, 2, 0))
		if got := h.read(h.dstDir, "a.csv"); got != "hello" {
			t.Errorf("destination = %q, want hello", got)
		}
		s.until(at(3, 12, 0))
		s.began(at(1, 2, 0), at(2, 2, 0), at(3, 2, 0))
		s.end()

		var next []any
		for _, r := range logged(s.rec.records(t), "waiting for the next run") {
			if r["level"] != "INFO" || r["event"] != "lifecycle" {
				t.Errorf("record %v, want an INFO lifecycle one", r)
			}
			next = append(next, r["next_run"])
		}
		want := []any{"2000-01-01T02:00:00Z", "2000-01-02T02:00:00Z", "2000-01-03T02:00:00Z", "2000-01-04T02:00:00Z"}
		if !slices.Equal(next, want) {
			t.Errorf("next runs recorded = %v, want %v", next, want)
		}
	})
}

// A file still being written when the run looks a second time is left for the
// next one, as --run-once leaves it.
func TestAScheduledRunLeavesAFileStillBeingWritten(t *testing.T) {
	h := newHarness(t)
	h.cfg.StableDuration = 10 * time.Second
	h.write(h.srcDir, "a.csv", "half")
	h.write(h.srcDir, "b.csv", "done")
	synctest.Test(t, func(t *testing.T) {
		s := startScheduled(t, h, "0 2 * * *", nil)
		s.until(at(1, 2, 0).Add(5 * time.Second))
		h.write(h.srcDir, "a.csv", "half and more")
		s.until(at(1, 3, 0))
		if h.exists(h.dstDir, "a.csv") || !h.exists(h.dstDir, "b.csv") {
			t.Error("want b.csv sent and a.csv, which grew, left alone")
		}
		s.until(at(2, 3, 0))
		if got := h.read(h.dstDir, "a.csv"); got != "half and more" {
			t.Errorf("a.csv = %q after the next run", got)
		}
		s.end()
	})
}

// Whether last night's run took place is a question for the log at its
// standard level, even when there was nothing for it to do.
func TestAScheduledRunWithNothingToDoIsRecorded(t *testing.T) {
	h := newHarness(t)
	synctest.Test(t, func(t *testing.T) {
		s := startScheduled(t, h, "@daily", nil)
		s.until(at(2, 1, 0))
		s.end()
		recs := logged(s.rec.records(t), "nothing to transfer")
		if len(recs) != 1 || recs[0]["level"] != "INFO" {
			t.Errorf("records = %v, want one at INFO", recs)
		}
	})
}

var errDown = errors.New("server is down")

func TestAFailedRunIsTriedAgainUntilItWorks(t *testing.T) {
	h := newHarness(t)
	h.write(h.srcDir, "a.csv", "hello")
	synctest.Test(t, func(t *testing.T) {
		tries := 0
		s := startScheduled(t, h, "0 2 * * *", func() error {
			if tries++; tries <= 3 {
				return errDown
			}
			return nil
		})
		s.until(at(2, 1, 0))
		first := at(1, 2, 0)
		s.began(first, first.Add(10*time.Second), first.Add(30*time.Second), first.Add(70*time.Second))
		if !h.exists(h.dstDir, "a.csv") {
			t.Error("the file was not sent once the server was back")
		}
		s.end()
		if len(s.errs) != 3 {
			t.Errorf("the console heard of %d failures, want 3", len(s.errs))
		}

		recs := logged(s.rec.records(t), "transfer cycle failed")
		if len(recs) != 3 {
			t.Fatalf("%d failures recorded, want 3", len(recs))
		}
		for i, want := range []float64{10_000, 20_000, 40_000} {
			if recs[i]["retry_in_ms"] != want || recs[i]["consecutive_failures"] != float64(i+1) {
				t.Errorf("failure %d = %v, want retry_in_ms %v", i+1, recs[i], want)
			}
		}
	})
}

func TestAFailedRunIsGivenUpAfterAnHour(t *testing.T) {
	h := newHarness(t)
	synctest.Test(t, func(t *testing.T) {
		s := startScheduled(t, h, "0 2 * * *", func() error { return errDown })
		s.until(at(2, 1, 59))
		tries := s.cycles()
		n := len(tries)
		if last := tries[n-1]; n < 5 || last.Before(at(1, 2, 50)) || !last.Before(at(1, 3, 0)) {
			t.Errorf("%d tries, the last at %v, want them to go on for just under an hour", n, last)
		}
		// The next night starts over.
		s.until(at(2, 2, 1))
		if got := s.cycles(); len(got) != n+1 || !got[n].Equal(at(2, 2, 0)) {
			t.Errorf("cycles after the next night = %v, want one more at 2:00", got[n:])
		}
		s.end()
		for i, r := range logged(s.rec.records(t), "transfer cycle failed")[:n] {
			if _, again := r["retry_in_ms"]; again != (i < n-1) {
				t.Errorf("failure %d of %d is recorded as %v; retry_in_ms belongs to all but the last", i+1, n, r)
			}
		}
	})
}

// A job that runs every minute does not add tries of its own once a server has
// stayed away for a while.
func TestTriesInBetweenStopWhenRunsAreClose(t *testing.T) {
	h := newHarness(t)
	synctest.Test(t, func(t *testing.T) {
		s := startScheduled(t, h, "* * * * *", func() error { return errDown })
		s.until(at(1, 0, 10).Add(time.Second))
		// Runs at 0:01 to 0:10, and tries at 0:01:10 and 0:01:30.
		if got := s.cycles(); len(got) != 12 {
			t.Errorf("%d cycles in ten minutes: %v", len(got), got)
		}
		s.end()
		if m := logged(s.rec.records(t), "scheduled run missed"); len(m) != 0 {
			t.Errorf("runs recorded as missed: %v", m)
		}
	})
}

// A run that comes due while another is under way is left out, not run later.
func TestARunDueDuringAnotherIsLeftOut(t *testing.T) {
	h := newHarness(t)
	synctest.Test(t, func(t *testing.T) {
		slow := true
		s := startScheduled(t, h, "*/10 * * * *", func() error {
			if slow {
				slow = false
				time.Sleep(25 * time.Minute)
			}
			return nil
		})
		s.until(at(1, 0, 45))
		s.began(at(1, 0, 10), at(1, 0, 40))
		s.end()
		recs := logged(s.rec.records(t), "scheduled run missed")
		if len(recs) != 1 || recs[0]["level"] != "WARN" || recs[0]["due"] != "2000-01-01T00:20:00Z" {
			t.Errorf("records = %v, want one WARN about the run of 0:20", recs)
		}
	})
}

func TestAScheduledJobFollowsTheClockWhenItJumps(t *testing.T) {
	for _, tc := range []struct {
		name   string
		when   time.Time // when the clock is moved
		by     time.Duration
		until  time.Time
		want   []time.Time
		missed string
	}{
		// Asleep over the run, and awake soon enough after to have it.
		{"woken shortly after", at(1, 1, 30), time.Hour, at(1, 5, 0), []time.Time{at(1, 2, 31)}, ""},
		// Awake too late: this is no longer the middle of the night.
		{"woken much later", at(1, 1, 30), 6 * time.Hour, at(2, 3, 0), []time.Time{at(2, 2, 0)}, "2000-01-01T02:00:00Z"},
		// Corrected by a little just after the run, which is not had twice.
		{"put back a little", at(1, 2, 5), -10 * time.Minute, at(1, 5, 0), []time.Time{at(1, 2, 0)}, ""},
		// Set right after having been two days ahead.
		{"put back a lot", at(3, 1, 0), -48 * time.Hour, at(1, 5, 0), []time.Time{at(1, 2, 0), at(2, 2, 0), at(1, 2, 0)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			synctest.Test(t, func(t *testing.T) {
				s := startScheduled(t, h, "0 2 * * *", nil)
				s.until(tc.when)
				s.clock.put(tc.by)
				s.until(tc.until)
				s.began(tc.want...)
				s.end()
				recs := logged(s.rec.records(t), "scheduled run missed")
				switch {
				case tc.missed == "" && len(recs) != 0:
					t.Errorf("recorded as missed: %v", recs)
				case tc.missed != "" && (len(recs) != 1 || recs[0]["due"] != tc.missed):
					t.Errorf("recorded as missed: %v, want the run of %s", recs, tc.missed)
				}
			})
		})
	}
}

// The 29th of February is eight years off after that of 2096, as 2100 is not a
// leap year, which is further ahead than the library looks.
func TestAScheduleWithNoDateLeftWaitsToBeStopped(t *testing.T) {
	h := newHarness(t)
	synctest.Test(t, func(t *testing.T) {
		s := startScheduled(t, h, "0 0 29 2 *", nil)
		s.until(at(1, 1, 0))
		s.clock.put(time.Date(2096, time.March, 1, 0, 0, 0, 0, time.UTC).Sub(at(1, 1, 0)))
		time.Sleep(24 * time.Hour)
		s.began()
		s.end()
	})
}

// Asleep while waiting to try again, and awake when it is too late to.
func TestAFailedRunIsNotTriedAgainAfterALongSleep(t *testing.T) {
	h := newHarness(t)
	synctest.Test(t, func(t *testing.T) {
		s := startScheduled(t, h, "0 2 * * *", func() error { return errDown })
		s.until(at(1, 2, 0).Add(5 * time.Second))
		s.clock.put(6 * time.Hour)
		s.until(at(1, 12, 0))
		s.began(at(1, 2, 0))
		s.end()
	})
}

func TestAScheduledJobStopsWhateverItIsDoing(t *testing.T) {
	for name, tc := range map[string]struct {
		when time.Time
		open func() error
	}{
		"waiting for the run":  {at(1, 1, 0), nil},
		"waiting to try again": {at(1, 2, 0).Add(5 * time.Second), func() error { return errDown }},
		"settling":             {at(1, 2, 0).Add(time.Second), nil},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.cfg.StableDuration = time.Minute
			h.write(h.srcDir, "a.csv", "hello")
			synctest.Test(t, func(t *testing.T) {
				s := startScheduled(t, h, "0 2 * * *", tc.open)
				s.until(tc.when)
				s.end()
			})
		})
	}
}

// The schedule is for the service. Run by hand, the job runs at once and says
// no more than any other.
func TestAJobWithAScheduleCanBeRunByHand(t *testing.T) {
	h := newHarness(t)
	h.cfg.Schedule = "0 2 * * *"
	h.write(h.srcDir, "a.csv", "hello")
	rec := &recorder{}
	e := h.engine(rec, h.src, h.dst)
	if s := cycle(t, e); s.Succeeded != 1 {
		t.Errorf("summary = %+v, want the file sent", s)
	}
	if err := os.Remove(filepath.Join(h.srcDir, "a.csv")); err != nil {
		t.Fatal(err)
	}
	rec.records(t)
	cycle(t, e)
	if recs := logged(rec.records(t), "nothing to transfer"); len(recs) != 1 || recs[0]["level"] != "DEBUG" {
		t.Errorf("records = %v, want one at DEBUG", recs)
	}
}
