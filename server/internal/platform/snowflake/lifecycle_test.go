package snowflake

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

type testRegistry struct {
	floor      int64
	reserveFn  func(int64) (int64, error)
	releases   int
	releaseErr error
}

func (r *testRegistry) claim(context.Context) (int64, error) { return r.floor, nil }
func (r *testRegistry) reserve(_ context.Context, target int64) (int64, error) {
	return r.reserveFn(target)
}
func (r *testRegistry) release(context.Context) error { r.releases++; return r.releaseErr }

func TestCloseDiscardsLateRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.UnixMilli(sample)))
		ctx := t.Context()
		calls := 0
		response := make(chan struct{})
		r := &testRegistry{floor: epoch - 1, reserveFn: func(target int64) (int64, error) {
			calls++
			if calls == 2 {
				<-response
			}
			return target, nil
		}}
		g, err := open(ctx, Config{}, r)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if calls != 2 {
			t.Fatal(calls)
		}
		requireID(t, g, encode(sample+500, 0, 0)) // Pending DB call does not hold g.mu.
		time.Sleep(600 * time.Millisecond)
		requireRejected(t, g, ErrExhausted)
		closeResult := make(chan error, 1)
		go func() { closeResult <- g.Close(ctx) }()
		synctest.Wait()
		if len(closeResult) != 0 || r.releases != 0 || calls != 2 {
			t.Fatal("Close or renewal raced pending response")
		}
		requireRejected(t, g, ErrNotRegistered)
		close(response)
		if err = <-closeResult; err != nil {
			t.Fatal(err)
		}
		if g.until != sample+999 || g.Status().ReservationsTotal != 1 || r.releases != 1 {
			t.Fatal("late response reactivated closed generator")
		}
	})
}

func TestBackgroundRecoveryAndReleaseRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.UnixMilli(sample)))
		ctx := t.Context()
		r := &testRegistry{floor: epoch - 1, releaseErr: ErrReleaseFailed, reserveFn: func(target int64) (int64, error) {
			if target > sample+999 && target < sample+2099 {
				return 0, ErrReservationFailed
			}
			return target, nil
		}}
		g, err := open(ctx, Config{}, r)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if g.Status().ReservationFailures != 6 {
			t.Fatal(g.Status())
		}
		requireRejected(t, g, ErrExhausted)
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		requireID(t, g, encode(sample+1100, 0, 0))
		if err = g.Close(ctx); !errors.Is(err, ErrReleaseFailed) {
			t.Fatal(err)
		}
		requireRejected(t, g, ErrNotRegistered)
		r.releaseErr = nil
		if err = g.Close(ctx); err != nil || r.releases != 2 {
			t.Fatal(err)
		}
	})
}

func TestReservationClockAndCeiling(t *testing.T) {
	g := fixture(t, Config{}, sample, encode(sample, 0, 0))
	var target int64
	g.registry = &testRegistry{reserveFn: func(h int64) (int64, error) { target = h; return h, nil }}
	g.now = func() (int64, int64) { return sample + 2000, sample }
	if err := g.renew(t.Context()); err != nil || target != sample+2999 {
		t.Fatal(err, target)
	}
	requireID(t, g, encode(sample, 0, 0)) // Wall clock ahead of library time.
	g.now = func() (int64, int64) { return sample, sample + 5000 }
	if err := g.renew(t.Context()); err != nil || target != sample+5999 {
		t.Fatal(err, target)
	}
	g.last = encode(sample+6000, 0, 0)
	g.now = func() (int64, int64) { return sample + 2000, sample + 2000 }
	if err := g.renew(t.Context()); err != nil || target != sample+6999 {
		t.Fatal(err, target)
	}
	g.now = func() (int64, int64) { return maxTimestamp - 1, maxTimestamp - 1 }
	if err := g.renew(t.Context()); err != nil || target != maxTimestamp {
		t.Fatal(err, target)
	}
}

func TestStartupRequiresLiveReservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.UnixMilli(sample)))
		r := &testRegistry{floor: epoch - 1, releaseErr: ErrReleaseFailed, reserveFn: func(target int64) (int64, error) {
			time.Sleep(time.Second)
			return target, nil
		}}
		g, err := open(t.Context(), Config{}, r)
		if g != nil || !errors.Is(err, ErrExhausted) || !errors.Is(err, ErrReleaseFailed) || r.releases != 1 {
			t.Fatal(err)
		}
	})
}
