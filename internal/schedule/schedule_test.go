package schedule

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // Windows has no time zone data that Go reads by name
)

func TestNext(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*60*60)
	friday := time.Date(2026, time.December, 25, 2, 0, 0, 0, tokyo)
	for _, tc := range []struct {
		expr string
		from time.Time
		want string
	}{
		{"0 2 * * 1-5", friday.Add(-time.Second), "2026-12-25 02:00"},
		// The time itself is not after itself, and the weekend is left out.
		{"0 2 * * 1-5", friday, "2026-12-28 02:00"},
		{"0 2 * * MON-FRI", friday, "2026-12-28 02:00"},
		{"  0   2 * * 1-5 ", friday, "2026-12-28 02:00"},
		{"*/15 9-17 * * *", friday, "2026-12-25 09:00"},
		{"0 0 1 1 *", friday, "2027-01-01 00:00"},
		{"0 0 29 2 *", friday, "2028-02-29 00:00"},
		// Either the 13th or a Friday, as in a crontab.
		{"0 0 13 * 5", friday, "2027-01-01 00:00"},
		{"*/7 * * * */7", friday, "2026-12-27 00:00"},
		{"@daily", friday, "2026-12-26 00:00"},
		{"@hourly", friday, "2026-12-25 03:00"},
	} {
		s, err := Parse(tc.expr)
		if err != nil {
			t.Errorf("Parse(%q): %v", tc.expr, err)
			continue
		}
		if got := s.Next(tc.from).Format("2006-01-02 15:04"); got != tc.want {
			t.Errorf("%q after %v = %s, want %s", tc.expr, tc.from, got, tc.want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for expr, want := range map[string]string{
		"":                       "empty",
		" \t":                    "empty",
		"0 2 * *":                "4 fields",
		"0 0 2 * * *":            "6 fields",
		"60 * * * *":             "above maximum",
		"0 24 * * *":             "above maximum",
		"*/0 * * * *":            "positive",
		"a * * * *":              "a",
		"0 0 L * *":              "L",
		"0 0 * * 7":              "Sunday is 0",
		"0 0 * * 5-7":            "Sunday is 0",
		"0 0 * * 1,7/2":          "Sunday is 0",
		"0 0 30 2 *":             "no such date",
		"0 0 31 4,6 *":           "no such date",
		"@every 1h":              "@daily",
		"@reboot":                "@daily",
		"@daily 5":               "@daily",
		"TZ=Asia/Tokyo":          "time zone", // the library panics on this one
		"TZ=UTC 0 2 * * *":       "time zone",
		"CRON_TZ=UTC 0 2 * * *":  "time zone",
		"0 2 * * 1-5 /bin/goft ": "6 fields",
	} {
		s, err := Parse(expr)
		if err == nil {
			t.Errorf("Parse(%q) = %v, want it refused", expr, s)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q): %q does not mention %q", expr, err, want)
		}
	}
}

// What happens on the days the clocks change is documented, so it is pinned
// here: a time that is skipped is not made up for, and one that comes twice is
// two runs.
func TestNextWhenTheClocksChange(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	list := func(expr string, from time.Time, n int) string {
		s, err := Parse(expr)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for range n {
			from = s.Next(from)
			out = append(out, from.Format("01-02 15:04 MST"))
		}
		return strings.Join(out, ", ")
	}
	for _, tc := range []struct {
		expr string
		from time.Time
		want string
	}{
		{"30 2 * * *", time.Date(2027, time.March, 13, 12, 0, 0, 0, ny), "03-15 02:30 EDT, 03-16 02:30 EDT"},
		{"0 * * * *", time.Date(2027, time.March, 14, 1, 0, 0, 0, ny), "03-14 03:00 EDT, 03-14 04:00 EDT"},
		{"30 1 * * *", time.Date(2027, time.November, 6, 12, 0, 0, 0, ny), "11-07 01:30 EDT, 11-07 01:30 EST"},
	} {
		if got := list(tc.expr, tc.from, 2); got != tc.want {
			t.Errorf("%q = %s, want %s", tc.expr, got, tc.want)
		}
	}
}

func TestNextIsATimeOfTheWallClockAlone(t *testing.T) {
	s, err := Parse("* * * * *")
	if err != nil {
		t.Fatal(err)
	}
	if next := s.Next(time.Now()); strings.Contains(next.String(), "m=") {
		t.Errorf("Next() = %v, which carries a reading of the monotonic clock", next)
	}
}

func TestStringIsTheExpressionTidied(t *testing.T) {
	s, err := Parse(" 0  2 * * 1-5")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.String(); got != "0 2 * * 1-5" {
		t.Errorf("String() = %q", got)
	}
}

// Whatever a configuration holds, it is read or refused: a service that panics
// takes every other job with it.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"0 2 * * 1-5", "*/5 1,2-4/2 ? jan-MAR sun", "@daily", "TZ=", "TZ=UTC", "@every 1s", "- , / * ?", "1-2-3 1/2/3 , * *"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, expr string) {
		s, err := Parse(expr)
		if err != nil {
			return
		}
		from := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
		if next := s.Next(from); !next.IsZero() && !next.After(from) {
			t.Errorf("Next of %q = %v, which is not after %v", expr, next, from)
		}
	})
}
