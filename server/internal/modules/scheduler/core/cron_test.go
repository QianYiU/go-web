package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func instant(t *testing.T, value string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNestPreview(t *testing.T) {
	// Fixed getNextMillis vectors from the source scheduler, including both DST boundaries.
	for _, tc := range []struct{ expr, zone, start, want string }{
		{"*/10 * * * * *", "UTC", "1970-01-01T00:00:00Z", "1970-01-01T00:00:10Z 1970-01-01T00:00:20Z"},
		{"0 * * * *", "Asia/Shanghai", "1970-01-01T00:00:00Z", "1970-01-01T01:00:00Z"},
		{"30 2 * * *", "America/New_York", "2026-03-07T05:00:00Z", "2026-03-07T07:30:00Z 2026-03-08T07:30:00Z 2026-03-09T06:30:00Z"},
		{"30 1 * * *", "America/New_York", "2026-10-31T04:00:00Z", "2026-10-31T05:30:00Z 2026-11-01T05:30:00Z 2026-11-02T06:30:00Z"},
		{"30 1 * * *", "America/New_York", "2026-11-01T05:10:00Z", "2026-11-01T05:30:00Z 2026-11-02T06:30:00Z"},
		{"30 1 * * *", "America/New_York", "2026-11-01T06:10:00Z", "2026-11-02T06:30:00Z"},
		{"1 0 1 * * *", "America/New_York", "2026-11-01T06:00:00Z", "2026-11-02T06:00:01Z"},
		{"0 1,2 * * *", "America/New_York", "2026-11-01T06:59:59Z", "2026-11-01T07:00:00Z"},
		{"0 1,2 * * *", "America/New_York", "2026-11-01T07:00:00Z", "2026-11-02T06:00:00Z"},
		{"30 * * * *", "America/New_York", "2026-11-01T06:10:00Z", "2026-11-01T06:30:00Z"},
		{"* * * * *", "America/New_York", "2026-11-01T06:10:00Z", "2026-11-01T06:11:00Z"},
		{"45 1 * * *", "Australia/Lord_Howe", "2026-04-04T15:10:00Z", "2026-04-05T15:15:00Z"},
		{"0 2 * * *", "Australia/Lord_Howe", "2026-04-04T15:10:00Z", "2026-04-04T15:30:00Z"},
		{"30 1 * * *", "Asia/Shanghai", "2026-11-01T17:10:00Z", "2026-11-01T17:30:00Z"},
		{"*/20 * * * *", "America/New_York", "2026-11-01T05:40:00Z", "2026-11-01T06:00:00Z 2026-11-01T06:20:00Z"},
		{"0 2 * * *", "America/New_York", "2026-03-08T06:59:00Z", "2026-03-08T07:00:00Z"},
		{"0 0 L * *", "America/New_York", "2026-03-08T06:59:00Z", "2026-03-31T04:00:00Z 2026-04-30T04:00:00Z"},
		{"0 0 * * 1#1", "America/New_York", "2026-03-08T06:59:00Z", "2026-04-06T04:00:00Z"},
		{"0 0 * * 5L", "UTC", "2026-03-08T06:59:00Z", "2026-03-27T00:00:00Z"},
		{"0 1 * * 7", "America/New_York", "2026-11-01T05:40:00Z", "2026-11-08T06:00:00Z"},
		{"0 0 1 1 *", "America/New_York", "2040-12-31T00:00:00Z", "2041-01-01T05:00:00Z"},
		{"0 0 29 2 *", "UTC", "2025-01-01T00:00:00Z", "2028-02-29T00:00:00Z"},
		{"0 0 29 FEB *", "UTC", "2096-02-29T00:00:00Z", "2104-02-29T00:00:00Z 2108-02-29T00:00:00Z 2112-02-29T00:00:00Z 2116-02-29T00:00:00Z 2120-02-29T00:00:00Z"},
		{"15 2 * * *", "Australia/Lord_Howe", "2026-10-03T14:45:00Z", "2026-10-04T15:15:00Z 2026-10-05T15:15:00Z 2026-10-06T15:15:00Z 2026-10-07T15:15:00Z 2026-10-08T15:15:00Z"},
		{"30 0 * * *", "America/Santiago", "2026-09-05T01:00:00Z", "2026-09-05T04:30:00Z 2026-09-07T03:30:00Z 2026-09-08T03:30:00Z 2026-09-09T03:30:00Z 2026-09-10T03:30:00Z"},
		{"0 12 30 12 *", "Pacific/Apia", "2011-12-29T16:00:00Z", "2012-12-29T22:00:00Z 2013-12-29T22:00:00Z 2014-12-29T22:00:00Z 2015-12-29T22:00:00Z 2016-12-29T22:00:00Z"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			s, err := ParseSchedule(tc.expr, tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			start := instant(t, tc.start)
			runs, err := s.Preview(start)
			if err != nil || len(runs) != 5 {
				t.Fatal(runs, err)
			}
			for i, want := range strings.Fields(tc.want) {
				if !runs[i].Equal(instant(t, want)) {
					t.Fatalf("run %d: got %v, want %s", i, runs[i], want)
				}
			}
			for _, run := range runs {
				actual, err := s.Next(start)
				if err != nil || !run.After(start) || !actual.Equal(run) {
					t.Fatal("preview and scheduler disagree", err)
				}
				start = run
			}
		})
	}
}

func TestRepeatedTimeBoundaries(t *testing.T) {
	// Lord Howe moves back from 02:00 to 01:30.
	start := instant(t, "2026-04-04T15:00:00Z")
	half := 30 * time.Minute
	for _, tc := range []struct {
		expr             string
		at               time.Time
		other, skipUntil time.Time
	}{
		{"45 1 * * *", start.Add(-half - time.Second), time.Time{}, time.Time{}},
		{"45 1 * * *", start.Add(-half), start, time.Time{}},
		{"45 1 * * *", start.Add(-time.Second), start.Add(half - time.Second), time.Time{}},
		{"45 1 * * *", start, start.Add(-half), start.Add(half)},
		{"45 1 * * *", start.Add(half - time.Second), start.Add(-time.Second), start.Add(half)},
		{"45 1 * * *", start.Add(half), time.Time{}, time.Time{}},
		{"45 * * * *", start.Add(-half), time.Time{}, time.Time{}},
		{"45 * * * *", start, time.Time{}, time.Time{}},
	} {
		s, err := ParseSchedule(tc.expr, "Australia/Lord_Howe")
		if err != nil {
			t.Fatal(err)
		}
		other, skip := s.RepeatedTime(tc.at)
		if !other.Equal(tc.other) || !skip.Equal(tc.skipUntil) {
			t.Errorf("%s at %v: partner %v, skip until %v, want %v and %v", tc.expr, tc.at, other, skip, tc.other, tc.skipUntil)
		}
	}
}

func TestNestWeekdaySteps(t *testing.T) {
	// Fixed BullMQ getNextMillis results. The starting instant is a Saturday.
	start := instant(t, "2026-12-12T01:00:00Z")
	for _, tc := range []struct{ expr, dates string }{
		{"0 0 * * 1/2", "2026-12-13 2026-12-14 2026-12-16 2026-12-18 2026-12-20"},
		{"0 0 * * 1-7/2", "2026-12-13 2026-12-14 2026-12-16 2026-12-18 2026-12-20"},
		{"0 0 0 * * MON-7/2", "2026-12-13 2026-12-14 2026-12-16 2026-12-18 2026-12-20"},
		{"0 0 * * 2-7/2", "2026-12-15 2026-12-17 2026-12-19 2026-12-22 2026-12-24"},
		{"0 0 * * 7/2", "2026-12-13 2026-12-20 2026-12-27 2027-01-03 2027-01-10"},
		{"0 0 * * 7-7", "2026-12-13 2026-12-20 2026-12-27 2027-01-03 2027-01-10"},
		{"0 0 * * 6-7/2,3", "2026-12-16 2026-12-19 2026-12-23 2026-12-26 2026-12-30"},
		{"0 0 * * 7L", "2026-12-27 2027-01-31 2027-02-28 2027-03-28 2027-04-25"},
		{"0 0 * * 7#3", "2026-12-20 2027-01-17 2027-02-21 2027-03-21 2027-04-18"},
		{"0 0 1 * */1", "2026-12-13 2026-12-14 2026-12-15 2026-12-16 2026-12-17"},
		{"0 0 1 * *", "2027-01-01 2027-02-01 2027-03-01 2027-04-01 2027-05-01"},
		{"0 0 1 * ?", "2027-01-01 2027-02-01 2027-03-01 2027-04-01 2027-05-01"},
		{"0 0 */1 * 1", "2026-12-13 2026-12-14 2026-12-15 2026-12-16 2026-12-17"},
		{"0 0 ?/1 * 1", "2026-12-13 2026-12-14 2026-12-15 2026-12-16 2026-12-17"},
		{"0 0 1,15,L * *", "2026-12-15 2026-12-31 2027-01-01 2027-01-15 2027-01-31"},
		{"0 0 * * 1L,5L", "2026-12-25 2026-12-28 2027-01-25 2027-01-29 2027-02-22"},
		{"0 0 * * MONL,FRIL", "2026-12-25 2026-12-28 2027-01-25 2027-01-29 2027-02-22"},
		{"0 0 * * 1,5L", "2026-12-14 2026-12-21 2026-12-25 2026-12-28 2027-01-04"},
		{"0 0 L * 1L,5L", "2026-12-25 2026-12-28 2026-12-31 2027-01-25 2027-01-29"},
		{"0 0 1,L FEB *", "2027-02-01 2027-02-28 2028-02-01 2028-02-29 2029-02-01"},
		{"0 0 31 2,4 MON", "2027-02-01 2027-02-08 2027-02-15 2027-02-22 2027-04-05"},
		{"0 0 30,31 2,4 *", "2027-04-30 2028-04-30 2029-04-30 2030-04-30 2031-04-30"},
		{"0 0 31,L 2 *", "2027-02-28 2028-02-29 2029-02-28 2030-02-28 2031-02-28"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			s, err := ParseSchedule(tc.expr, "UTC")
			if err != nil {
				t.Fatal(err)
			}
			runs, err := s.Preview(start)
			if err != nil || len(runs) != 5 {
				t.Fatal(runs, err)
			}
			for i, want := range strings.Fields(tc.dates) {
				if !runs[i].Equal(instant(t, want+"T00:00:00Z")) {
					t.Fatalf("run %d: got %v, want midnight UTC on %s", i, runs[i], want)
				}
			}
		})
	}
}

func TestNestSparseSchedules(t *testing.T) {
	// getNextMillis finds the fifth Monday of February 2044 from 2025.
	// The next occurrence in 2072 exceeds cron-parser's search budget.
	s, err := ParseSchedule("0 0 * 2 MON#5", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	start := instant(t, "2025-01-01T00:00:00Z")
	got, err := s.Next(start)
	if err != nil || !got.Equal(instant(t, "2044-02-29T00:00:00Z")) {
		t.Fatal(got, err)
	}
	if _, err := s.Next(got); err == nil {
		t.Fatal("expected search limit")
	}
	if runs, err := s.Preview(start); err == nil || runs != nil {
		t.Fatal("unexpected partial preview", runs, err)
	}
	// Fixed getNextMillis boundary for the same occurrence.
	if _, err := s.Next(instant(t, "2044-07-07T00:00:00Z")); err == nil {
		t.Fatal("unexpected execution before the search window reaches 2072")
	}
	got, err = s.Next(instant(t, "2044-07-08T00:00:00Z"))
	if err != nil || !got.Equal(instant(t, "2072-02-29T00:00:00Z")) {
		t.Fatal(got, err)
	}
}

func TestSparseSearchLimitDiffersFromInvalidDate(t *testing.T) {
	start := instant(t, "2028-02-28T00:00:00Z")
	s, err := ParseSchedule("0 0 * 2 TUE#5", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	at, err := s.Next(start)
	if err != nil || !at.Equal(instant(t, "2028-02-29T00:00:00Z")) {
		t.Fatal(at, err)
	}
	_, limit := s.Next(at.Add(time.Second))
	if !errors.Is(limit, ErrSearchLimit) {
		t.Fatalf("expected a distinct search limit, got %v", limit)
	}
	if runs, err := s.Preview(start); runs != nil || !errors.Is(err, limit) {
		t.Fatal(runs, err)
	}
	impossible, err := ParseSchedule("0 0 31 2 *", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := impossible.Next(start); !errors.Is(err, errNoFutureExecution) {
		t.Fatal(err)
	}
}

func BenchmarkScheduleNext(b *testing.B) {
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, expr := range []string{"* * * * * *", "0 0 1,15,L * *", "0 0 * 2 MON#5", "* * * 31 2,4 *"} {
		b.Run(expr, func(b *testing.B) {
			s, err := ParseSchedule(expr, "America/New_York")
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				_, _ = s.Next(start)
			}
		})
	}
}
