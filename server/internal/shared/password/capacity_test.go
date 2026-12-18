package password

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestScryptCapacityIsProcessWideAndRecovers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stop := make(chan struct{})
	defer close(stop)

	const slots = maxActive + maxWaiting
	started := make(chan int, slots+1)
	completed := make([]chan error, slots+1)
	results := make([]chan error, slots+1)
	start := func(id int, jobCtx context.Context) {
		completed[id] = make(chan error, 1)
		results[id] = make(chan error, 1)
		h := NewHasher(WriteModeScryptV1)
		h.scryptKey = func([]byte, []byte, int, int, int, int) ([]byte, error) {
			started <- id
			select {
			case err := <-completed[id]:
				return make([]byte, 32), err
			case <-stop:
				return nil, context.Canceled
			}
		}
		go func() {
			_, err := h.Hash(jobCtx, fmt.Sprintf("password: %d", id))
			results[id] <- err
		}()
	}
	expectStart := func(id int) {
		t.Helper()
		select {
		case got := <-started:
			if got != id {
				t.Fatalf("job %d started before job %d", got, id)
			}
		case <-ctx.Done():
			t.Fatalf("job %d did not start", id)
		}
	}
	expectResult := func(id int, want error) {
		t.Helper()
		select {
		case got := <-results[id]:
			if !errors.Is(got, want) {
				t.Fatalf("job %d returned %v, want %v", id, got, want)
			}
		case <-ctx.Done():
			t.Fatalf("job %d did not finish", id)
		}
	}

	activeCtx, cancelActive := context.WithCancel(ctx)
	defer cancelActive()
	waitingCtx, cancelWaiting := context.WithCancel(ctx)
	defer cancelWaiting()

	start(0, activeCtx)
	expectStart(0)
	start(1, ctx)
	expectStart(1)
	start(2, waitingCtx)
	waitCapacity(t, ctx, 2, 1)
	for id := 3; id < slots; id++ {
		start(id, ctx)
		waitCapacity(t, ctx, 2, id-1)
	}

	overflow := NewHasher(WriteModeLegacy)
	overflow.bcryptCompare = func([]byte, []byte) error {
		t.Fatal("bcrypt ran while scrypt capacity was full")
		return nil
	}
	result, err := overflow.VerifyForLogin(ctx, "guess", "")
	if result.Valid || !errors.Is(err, ErrBusy) {
		t.Fatalf("saturated login = %+v, %v, want ErrBusy", result, err)
	}

	cancelWaiting()
	expectResult(2, context.Canceled)
	waitCapacity(t, ctx, 2, maxWaiting-1)
	start(slots, ctx)
	waitCapacity(t, ctx, 2, maxWaiting)

	cancelActive()
	waitCapacity(t, ctx, 2, maxWaiting)
	select {
	case unexpected := <-started:
		t.Fatalf("job %d started before the canceled KDF returned", unexpected)
	default:
	}
	completed[0] <- nil
	expectResult(0, context.Canceled)
	expectStart(3)

	unavailable := errors.New("KDF unavailable")
	completed[1] <- unavailable
	expectResult(1, unavailable)
	expectStart(4)

	for id := 3; id <= slots; id++ {
		completed[id] <- nil
		expectResult(id, nil)
		if id+2 <= slots {
			expectStart(id + 2)
		}
	}
	waitCapacity(t, ctx, 0, 0)
}

func waitCapacity(t *testing.T, ctx context.Context, wantActive, wantWaiting int) {
	t.Helper()
	timer := time.NewTicker(time.Millisecond)
	defer timer.Stop()
	for {
		processCapacity.mu.Lock()
		active, waiting := processCapacity.active, len(processCapacity.waiting)
		processCapacity.mu.Unlock()
		if active == wantActive && waiting == wantWaiting {
			return
		}
		select {
		case <-timer.C:
		case <-ctx.Done():
			t.Fatalf("capacity at %d active, %d waiting, want %d active, %d waiting",
				active, waiting, wantActive, wantWaiting)
		}
	}
}
