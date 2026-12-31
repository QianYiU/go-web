// Package core defines the contracts shared by scheduling, execution and HTTP.
package core

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Keep IANA zones available in minimal worker images.

	"github.com/robfig/cron/v3"
)

var parser = cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

var errNoFutureExecution = errors.New("cron expression has no future execution time")

// ErrSearchLimit means a later search may find a valid but distant occurrence.
var ErrSearchLimit = errors.New("cron search exceeded its iteration limit")

type Schedule struct {
	spec         *cron.SpecSchedule
	zone         *time.Location
	lastDay      bool
	lastWeekdays uint64
	domWildcard  bool
	dowWildcard  bool
	nthWeekday   int
}

// ParseSchedule accepts the same optional seconds field for both preview and dispatch.
// No embedded TZ prefix can override the separately validated definition timezone.
func ParseSchedule(expression, timezone string) (*Schedule, error) {
	expression, timezone = strings.TrimSpace(expression), strings.TrimSpace(timezone)
	if len(expression) > 100 || len(timezone) > 64 || timezone == "" || timezone == "Local" {
		return nil, errors.New("invalid cron expression or timezone")
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid IANA timezone: %s", timezone)
	}
	f := strings.Fields(expression)
	if len(f) != 5 && len(f) != 6 {
		return nil, errors.New("invalid cron expression: expected 5 or 6 fields")
	}
	for _, field := range f {
		if strings.ContainsAny(field, "=+@") || strings.HasPrefix(field, ",") || strings.HasSuffix(field, ",") || strings.Contains(field, ",,") {
			return nil, errors.New("invalid cron field")
		}
	}
	s := &Schedule{zone: zone}
	dom, dow := len(f)-3, len(f)-1
	// cron-parser treats only a standalone * or ? as unrestricted. */1
	// still participates in the OR between day of month and day of week.
	s.domWildcard = f[dom] == "*" || f[dom] == "?"
	s.dowWildcard = f[dow] == "*" || f[dow] == "?"
	var days []string
	for _, item := range strings.Split(f[dom], ",") {
		if item == "L" {
			if s.lastDay {
				return nil, errors.New("duplicate last day")
			}
			s.lastDay = true
			continue
		}
		days = append(days, item)
	}
	f[dom] = strings.Join(days, ",")
	if weekday, n, ok := strings.Cut(f[dow], "#"); ok {
		if len(n) != 1 || n[0] < '1' || n[0] > '5' || !singleWeekday(weekday) {
			return nil, errors.New("invalid nth weekday")
		}
		s.nthWeekday = int(n[0] - '0')
		f[dow] = weekday
	}
	f[dow], err = s.normalizeWeekdays(f[dow])
	if err != nil {
		return nil, err
	}
	// robfig requires a value even when the field contains only L terms.
	// Clear the placeholder masks after parsing the other fields.
	onlyLastDay, onlyLastWeekdays := f[dom] == "", f[dow] == ""
	if onlyLastDay {
		f[dom] = "*"
	}
	if onlyLastWeekdays {
		f[dow] = "*"
	}
	parsed, err := parser.Parse(strings.Join(f, " "))
	if err != nil {
		return nil, fmt.Errorf("invalid cron expression: %w", err)
	}
	s.spec = parsed.(*cron.SpecSchedule)
	s.spec.Location = time.UTC
	if onlyLastDay {
		s.spec.Dom = 0
	}
	if onlyLastWeekdays {
		s.spec.Dow = 0
	}
	return s, nil
}

func singleWeekday(s string) bool {
	return s != "" && !strings.ContainsAny(s, "*,?/-")
}

func weekdayNumber(value string) (int, error) {
	for day := time.Sunday; day <= time.Saturday; day++ {
		if strings.EqualFold(value, day.String()[:3]) {
			return int(day), nil
		}
	}
	n, err := strconv.ParseUint(value, 10, 8)
	if err != nil || n > 7 {
		return 0, errors.New("invalid cron weekday")
	}
	return int(n), nil
}

// cron-parser applies steps over 0..7 before folding Sunday onto 0. robfig
// stops at 6, so e.g. 1/2 would otherwise lose Sunday while 2-7/2 would fail.
func (s *Schedule) normalizeWeekdays(field string) (string, error) {
	// Only a standalone wildcard changes how day-of-month and weekday combine.
	if field == "*" || field == "?" {
		return field, nil
	}
	var days []string
	for _, item := range strings.Split(field, ",") {
		if value, last := strings.CutSuffix(item, "L"); last {
			day, err := weekdayNumber(value)
			if err != nil || s.nthWeekday != 0 || s.lastWeekdays&(1<<day) != 0 {
				return "", errors.New("invalid last weekday")
			}
			s.lastWeekdays |= 1 << day
			continue
		}
		span, stride, stepped := strings.Cut(item, "/")
		step := 1
		if stepped {
			n, err := strconv.Atoi(stride)
			if err != nil || n <= 0 {
				return "", errors.New("invalid cron weekday step")
			}
			step = n
		}
		first, last := 0, 7
		if span != "*" && span != "?" {
			lo, hi, ranged := strings.Cut(span, "-")
			var err error
			first, err = weekdayNumber(lo)
			if err != nil {
				return "", err
			}
			if ranged {
				last, err = weekdayNumber(hi)
				if err != nil || last < first {
					return "", errors.New("invalid cron weekday range")
				}
			} else if !stepped {
				last = first
			}
		}
		for day := first; day <= last; day++ {
			if (day-first)%step == 0 {
				days = append(days, strconv.Itoa(day%7))
			}
		}
	}
	if s.lastWeekdays&(1<<7) != 0 {
		s.lastWeekdays |= 1 // Sunday
	}
	return strings.Join(days, ","), nil
}

func (s *Schedule) matchesDay(t time.Time) bool {
	day := s.spec.Dom&(1<<t.Day()) != 0
	weekday := s.spec.Dow&(1<<t.Weekday()) != 0
	if s.lastDay {
		day = day || t.AddDate(0, 0, 1).Day() == 1
	}
	if s.lastWeekdays&(1<<t.Weekday()) != 0 {
		weekday = weekday || t.AddDate(0, 0, 7).Month() != t.Month()
	}
	if s.nthWeekday > 0 {
		weekday = weekday && (t.Day()-1)/7+1 == s.nthWeekday
	}
	if s.domWildcard || s.dowWildcard {
		return day && weekday
	}
	return day || weekday
}

// Avoid scanning the entire search window for e.g. the 31st of February
// or April. L or a restricted weekday can still satisfy the expression.
func (s *Schedule) possibleDate() bool {
	first := bits.TrailingZeros64(s.spec.Dom)
	if first <= 29 || s.lastDay || !s.dowWildcard {
		return true
	}
	for m := time.January; m <= time.December; m++ {
		if s.spec.Month&(1<<m) != 0 && first <= time.Date(2000, m+1, 0, 0, 0, 0, 0, time.UTC).Day() {
			return true
		}
	}
	return false
}

// calendarStep returns either a matching time today or the start of the
// next date to examine. As in cron-parser, a day mismatch advances one day,
// while a matching day outside the allowed months skips the rest of the month.
func (s *Schedule) calendarStep(clock *cron.SpecSchedule, first time.Time) (time.Time, bool) {
	y, m, d := first.Date()
	if s.matchesDay(first) {
		if s.spec.Month&(1<<m) == 0 {
			return time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC), false
		}
		next := clock.Next(first.Add(-time.Second))
		if next.Day() == d {
			return next, true
		}
	}
	return time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC), false
}

func (s *Schedule) restrictedHour() bool {
	return s.spec.Hour&0xffffff != 0xffffff
}

// RepeatedTime returns the other instant with the same wall time for a
// restricted hour. Only the second copy has a nonzero skipUntil. Hourly jobs
// run in both copies and return two zero values, as do ordinary instants.
func (s *Schedule) RepeatedTime(at time.Time) (other, skipUntil time.Time) {
	if !s.restrictedHour() {
		return time.Time{}, time.Time{}
	}
	local := at.In(s.zone)
	start, next := local.ZoneBounds()
	_, offset := local.Zone()
	if !start.IsZero() {
		_, before := start.Add(-time.Second).Zone()
		width := time.Duration(before-offset) * time.Second
		if width > 0 && at.Before(start.Add(width)) {
			return at.UTC().Add(-width), start.UTC().Add(width)
		}
	}
	if !next.IsZero() && at.Before(next) {
		_, after := next.Zone()
		width := time.Duration(offset-after) * time.Second
		if width > 0 && !at.Before(next.Add(-width)) {
			return at.UTC().Add(width), time.Time{}
		}
	}
	return time.Time{}, time.Time{}
}

// Next maps local calendar candidates to instants one zone interval at a time.
// Calendar arithmetic stays in UTC so a nonexistent local time is not silently
// normalized by time.Date. Only ask robfig for a time of day: its five-year
// horizon cannot cross a non-leap century or find a distant fifth weekday.
func (s *Schedule) Next(from time.Time) (time.Time, error) {
	if !s.possibleDate() {
		return time.Time{}, errNoFutureExecution
	}
	clock := *s.spec
	clock.Month, clock.Dom, clock.Dow = ^uint64(0), ^uint64(0), ^uint64(0)
	cursor := from.UTC().Truncate(time.Second)
	// Recovery can start inside the second copy of a local time, without
	// crossing the transition in the loop below.
	if _, end := s.RepeatedTime(cursor); !end.IsZero() {
		cursor = end.Add(-time.Second)
	}
	// cron-parser checks day before month and stops at 10,000 iterations.
	// Reject an entire unmatched date at once even for a per-second job.
	for step := 1; step < 10000; step++ {
		local := cursor.In(s.zone)
		_, offset := local.Zone()
		_, transition := local.ZoneBounds()
		// Beyond explicit tzdata, Go may end the last interval of a leap
		// year one day early. Always advance across that synthetic boundary.
		if !transition.IsZero() && !transition.After(cursor) {
			transition = time.Date(cursor.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC).In(s.zone)
		}
		shift := time.Duration(offset) * time.Second
		calendar, matched := s.calendarStep(&clock, cursor.Add(shift+time.Second))
		candidate := calendar.Add(-shift)
		if transition.IsZero() || candidate.Before(transition) {
			if matched {
				return candidate, nil
			}
			cursor = candidate.Add(-time.Second)
			continue
		}
		_, nextOffset := transition.Zone()
		delta := time.Duration(nextOffset-offset) * time.Second
		// Only an in-day jump over a whole hour carries the skipped
		// hour forward. Recheck partial hours and skipped dates in the
		// new calendar, as well as a day whose midnight does not exist.
		if matched && delta >= time.Hour && delta < 24*time.Hour &&
			transition.UTC().Add(shift).Hour() != 0 && candidate.Before(transition.Add(delta)) {
			return candidate, nil
		}
		// A restricted hour runs once across a fall fold. Hourly jobs
		// and every other transition include the first second after it.
		cursor = transition.UTC()
		if delta < 0 && s.restrictedHour() {
			cursor = cursor.Add(-delta)
		}
		first := cursor.Add(time.Duration(nextOffset) * time.Second)
		if s.spec.Month&(1<<first.Month()) != 0 && s.matchesDay(first) && clock.Next(first.Add(-time.Second)).Equal(first) {
			return cursor, nil
		}
	}
	return time.Time{}, ErrSearchLimit
}

func (s *Schedule) Preview(from time.Time) ([]time.Time, error) {
	runs := make([]time.Time, 5)
	for i := range runs {
		next, err := s.Next(from)
		if err != nil {
			return nil, err
		}
		runs[i], from = next, next
	}
	return runs, nil
}
