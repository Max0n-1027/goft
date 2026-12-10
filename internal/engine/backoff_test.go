package engine

import (
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
)

func TestCycleWaitBacksOffWhileCyclesFail(t *testing.T) {
	e := &Engine{cfg: &config.Job{PollInterval: time.Second}}

	for _, tc := range []struct {
		failures int
		want     time.Duration
	}{
		{0, time.Second},     // healthy: the configured interval
		{1, 2 * time.Second}, // doubling while the server stays away
		{2, 4 * time.Second},
		{5, 32 * time.Second},
		{20, 5 * time.Minute}, // capped, so it never goes silent for hours
	} {
		if got := e.cycleWait(tc.failures); got != tc.want {
			t.Errorf("cycleWait(%d) = %v, want %v", tc.failures, got, tc.want)
		}
	}
}

func TestCycleWaitNeverGoesBelowThePollInterval(t *testing.T) {
	// A job that polls less often than the cap is already gentle enough; the
	// backoff must not speed it up.
	e := &Engine{cfg: &config.Job{PollInterval: 30 * time.Minute}}

	if got := e.cycleWait(0); got != 30*time.Minute {
		t.Errorf("cycleWait(0) = %v, want the configured interval", got)
	}
	if got := e.cycleWait(10); got < 30*time.Minute {
		t.Errorf("cycleWait(10) = %v, want at least the configured interval", got)
	}
}

func TestCycleWaitReturnsToNormalAfterASuccess(t *testing.T) {
	e := &Engine{cfg: &config.Job{PollInterval: time.Second}}

	// Serve resets the counter on a successful cycle, so a brief outage costs
	// nothing once it clears.
	if got := e.cycleWait(0); got != time.Second {
		t.Errorf("cycleWait(0) = %v, want the interval restored", got)
	}
}

func TestRateIsWhatTheFileMovedAt(t *testing.T) {
	for _, tc := range []struct {
		r    Result
		want float64
	}{
		{Result{Bytes: 4 << 20, Elapsed: 2 * time.Second}, 2},
		{Result{Bytes: 1 << 19, Elapsed: time.Second}, 0.5},
		// A file handled in no measurable time has no rate rather than an
		// infinite one.
		{Result{Bytes: 1 << 20}, 0},
	} {
		if got := tc.r.RateMiBs(); got != tc.want {
			t.Errorf("RateMiBs(%d bytes in %v) = %v, want %v", tc.r.Bytes, tc.r.Elapsed, got, tc.want)
		}
	}
}
