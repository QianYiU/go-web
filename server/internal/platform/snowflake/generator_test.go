package snowflake

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const sample int64 = 1710000000000

func encode(ms, node, seq int64) int64 { return (ms-epoch)<<22 | node<<12 | seq }

func fixture(t *testing.T, cfg Config, now int64, id int64) *Generator {
	t.Helper()
	g, err := newGenerator(cfg, epoch-1, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.now = func() (int64, int64) { return now, now }
	g.candidate = func() int64 { return id }
	g.until = now
	return g
}

func requireRejected(t *testing.T, g *Generator, want Code) {
	t.Helper()
	before := g.Status().GeneratedTotal
	if id, err := g.NextID(); id != 0 || !errors.Is(err, want) {
		t.Fatalf("got %d, %v; want no ID and %v", id, err, want)
	}
	if s := g.Status(); s.GeneratedTotal != before || s.Failures[want] == 0 {
		t.Fatalf("invalid failure counters %+v", s)
	}
}

func requireID(t *testing.T, g *Generator, want int64) {
	t.Helper()
	if id, err := g.NextID(); err != nil || id != want {
		t.Fatalf("got %d, %v; want %d", id, err, want)
	}
}

func TestNestVectors(t *testing.T) {
	for _, v := range []struct {
		ms      int64
		cfg     Config
		seq, id int64
	}{
		{1704067200001, Config{0, 0}, 0, 4194304},
		{1710000000000, Config{23, 17}, 1, 24883966774284289},
		{3903090455551, Config{31, 31}, 4095, math.MaxInt64},
	} {
		g := fixture(t, v.cfg, v.ms, encode(v.ms, v.cfg.node(), v.seq))
		requireID(t, g, v.id)
		if v.id == math.MaxInt64 && g.Status().Status != "down" {
			t.Fatal("reported ready beyond 41 bits")
		}
	}
	for _, cfg := range []Config{{-1, 0}, {32, 0}, {0, -1}, {0, 32}} {
		if _, err := Open(t.Context(), cfg, nil); !errors.Is(err, ErrInvalidIdentity) {
			t.Fatal(err)
		}
	}
}

func TestInvalidCandidatesStopPermanently(t *testing.T) {
	for name, id := range map[string]int64{
		"zero": 0, "negative": -1, "overflow": math.MinInt64, "node": encode(sample, 1, 0),
		"floor": encode(sample-1, 0, 4095), "duplicate": encode(sample, 0, 9), "backwards": encode(sample, 0, 8),
	} {
		t.Run(name, func(t *testing.T) {
			g := fixture(t, Config{}, sample, id)
			g.floor = sample - 1
			if name == "duplicate" || name == "backwards" {
				g.last = encode(sample, 0, 9)
			}
			requireRejected(t, g, ErrInvalidCandidate)
			g.candidate = func() int64 { return encode(sample, 0, 10) }
			requireRejected(t, g, ErrInvalidCandidate)
			if g.Status().Status != "down" {
				t.Fatal("invalid candidate failed to stop generation")
			}
		})
	}
}

func TestWindowAndSequence(t *testing.T) {
	ms := sample
	g := fixture(t, Config{}, ms, encode(ms, 0, 4095))
	g.floor = ms - 1
	requireID(t, g, encode(ms, 0, 4095)) // F+1, also the inclusive H.
	if s := g.Status(); s.Status != "down" || s.RemainingMs != 0 {
		t.Fatal(s)
	}
	g.candidate = func() int64 { return encode(ms+1, 0, 0) }
	requireRejected(t, g, ErrExhausted)
	g.until++
	g.candidate = func() int64 { return encode(ms+1, 0, 1) }
	requireID(t, g, encode(ms+1, 0, 1))

	// Wall clock crosses H while upstream is generating a still-valid ID.
	now := ms
	g.now = func() (int64, int64) { return now, ms }
	g.candidate = func() int64 { now = ms + 2; return encode(ms+1, 0, 2) }
	requireRejected(t, g, ErrExhausted)
	g.candidate = func() int64 { t.Fatal("generator called outside reservation"); return 0 }
	requireRejected(t, g, ErrExhausted)
	now = epoch - 1
	requireRejected(t, g, ErrInvalidTimestamp)
	now = maxTimestamp + 1
	requireRejected(t, g, ErrInvalidTimestamp)
}

func TestClockDriftAndReadOnlyStatus(t *testing.T) {
	g := fixture(t, Config{}, sample, encode(sample, 0, 1))
	now := sample - 5000
	g.now = func() (int64, int64) { return now, sample }
	requireID(t, g, encode(sample, 0, 1))
	if s := g.Status(); s.Status != "up" || s.ClockDriftMs != 5000 {
		t.Fatal(s)
	}
	now--
	requireRejected(t, g, ErrClockDrift)
	if err := g.renew(t.Context()); !errors.Is(err, ErrClockDrift) {
		t.Fatal(err)
	}
	s := g.Status()
	if s.Status != "down" || s.ClockDriftMs != 5001 {
		t.Fatal(s)
	}
	s.Failures[ErrClockDrift] = 99
	*s.LastErrorCode = ErrInvalidIdentity
	now = sample
	g.candidate = func() int64 { now -= 5001; return encode(sample, 0, 2) }
	requireRejected(t, g, ErrClockDrift)
	now = sample
	g.candidate = func() int64 { return encode(sample, 0, 3) }
	requireID(t, g, encode(sample, 0, 3))
	s = g.Status()
	if s.Status != "up" || s.Failures[ErrClockDrift] != 2 || *s.LastErrorCode != ErrClockDrift || s.GeneratedTotal != 2 {
		t.Fatal(s)
	}
	*s.LastErrorCode = ErrInvalidCandidate
	if *g.Status().LastErrorCode != ErrClockDrift {
		t.Fatal("snapshot exposed mutable state")
	}
	b, err := json.Marshal(s)
	var fields map[string]any
	if err != nil || json.Unmarshal(b, &fields) != nil || len(fields) != 9 {
		t.Fatal(string(b), err)
	}
	for _, name := range []string{"status", "generatedTotal", "failures", "clockDriftMs", "remainingMs", "reservationsTotal", "reservationFailures", "reservationDurationMs", "lastErrorCode"} {
		if _, ok := fields[name]; !ok {
			t.Fatal(name)
		}
	}
}

func TestRealLibraryConcurrent(t *testing.T) {
	g, err := newGenerator(Config{23, 17}, epoch-1, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.until = maxTimestamp
	start := time.Now().UnixMilli()
	const count = 32 * 1024
	ids := make(chan int64, count)
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			var last int64
			for range 1024 {
				id, err := g.NextID()
				if err != nil || id <= last || (id>>12)&1023 != 23<<5|17 || timestamp(id) < start || timestamp(id) > time.Now().UnixMilli()+1 {
					t.Errorf("invalid real ID %d after %d (%v)", id, last, err)
					return
				}
				ids <- id
				last = id
			}
		})
	}
	wg.Wait()
	close(ids)
	all := make([]int64, 0, count)
	for id := range ids {
		all = append(all, id)
	}
	slices.Sort(all)
	if len(slices.Compact(all)) != count || g.Status().GeneratedTotal != count {
		t.Fatal("missing or repeated IDs")
	}
}

func TestRealLibraryFixedMillisecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.UnixMilli(sample)))
		var nodes []*Generator
		for _, cfg := range []Config{{0, 0}, {0, 31}, {31, 0}, {31, 31}, {23, 17}} {
			g, err := newGenerator(cfg, epoch-1, nil)
			if err != nil {
				t.Fatal(err)
			}
			nodes = append(nodes, g)
			g.until = sample + 1
			for seq := range int64(4096) {
				requireID(t, g, encode(sample, cfg.node(), seq))
			}
		}
		time.Sleep(time.Millisecond)
		for _, g := range nodes {
			requireID(t, g, encode(sample+1, g.node, 0))
		}
	})
}

func TestWaitBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := waitForWindow(t.Context(), start.UnixMilli()+5000); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 5*time.Second {
			t.Fatal(err)
		}
		if err := waitForWindow(t.Context(), maxTimestamp); !errors.Is(err, ErrInvalidTimestamp) {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := waitForWindow(ctx, start.UnixMilli()); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}
