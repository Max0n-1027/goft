// Package schedule reads the cron expressions of the schedule setting and says
// when the next run is due.
package schedule

import (
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/Max0n-1027/goft/internal/i18n"
)

// names are the ready-made schedules goft takes in place of the five fields.
//
// The library knows one more, @every, which counts from when it is asked rather
// than by the clock. That is what poll_interval is for.
var names = []string{"@hourly", "@daily", "@midnight", "@weekly", "@monthly", "@yearly", "@annually"}

// Schedule is when a job runs, by the clock.
type Schedule struct {
	expr string
	spec cron.Schedule
}

// Parse reads a cron expression: five fields, as in a crontab, or one of the
// names such as @daily.
//
// Everything the library reads differently from a crontab, or does not survive
// being given, is refused here with a message that says what to write instead.
func Parse(expr string) (*Schedule, error) {
	fields := strings.Fields(expr)
	switch {
	case len(fields) == 0:
		return nil, i18n.Errorf("it is empty")
	case strings.HasPrefix(fields[0], "TZ="), strings.HasPrefix(fields[0], "CRON_TZ="):
		return nil, i18n.Errorf("a time zone cannot be given here: the times are those of this machine's clock")
	case strings.HasPrefix(fields[0], "@"):
		if len(fields) > 1 || !slices.Contains(names, fields[0]) {
			return nil, i18n.Errorf("it is not one of %s", strings.Join(names, " | "))
		}
	case len(fields) != 5:
		return nil, i18n.Errorf("it has %d fields, not the five of a crontab: minute, hour, day of the month, month and day of the week", len(fields))
	case hasSeven(fields[4]):
		return nil, i18n.Errorf("the days of the week are 0 to 6, or SUN to SAT: Sunday is 0")
	}

	spec, err := cron.ParseStandard(strings.Join(fields, " "))
	if err != nil {
		return nil, err
	}
	s := &Schedule{expr: strings.Join(fields, " "), spec: spec}
	if s.Next(time.Now()).IsZero() {
		return nil, i18n.Errorf("there is no such date, so the job would never run")
	}
	return s, nil
}

// hasSeven reports whether a day of the week is given as 7, which many crontabs
// take for Sunday. A 7 after a slash is a step, not a day.
func hasSeven(field string) bool {
	for _, item := range strings.Split(field, ",") {
		days, _, _ := strings.Cut(item, "/")
		if slices.Contains(strings.Split(days, "-"), "7") {
			return true
		}
	}
	return false
}

// Next is the first time after t that a run is due, in t's time zone. It is
// zero when there is none in the next five years.
//
// The time is one of the wall clock alone, with no reading of the monotonic
// clock that t may carry: that clock stands still while the machine sleeps, and
// does not follow when the time is set.
func (s *Schedule) Next(t time.Time) time.Time { return s.spec.Next(t.Round(0)).Round(0) }

// String is the expression, with single spaces between its fields.
func (s *Schedule) String() string { return s.expr }
