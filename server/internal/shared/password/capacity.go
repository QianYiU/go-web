package password

import (
	"context"
	"errors"
	"slices"
	"sync"
)

const (
	maxActive  = 2
	maxWaiting = 32
)

// ErrBusy signals scrypt saturation. Callers can map it to HTTP 503.
var ErrBusy = errors.New("password processing is busy; try again later")

var processCapacity scryptCapacity

// scryptCapacity hands released permits directly to the oldest waiter.
type scryptCapacity struct {
	mu      sync.Mutex
	active  int
	waiting []chan struct{}
}

func (c *scryptCapacity) acquire(ctx context.Context) error {
	c.mu.Lock()
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return err
	}
	if c.active < maxActive {
		c.active++
		c.mu.Unlock()
		return nil
	}
	if len(c.waiting) == maxWaiting {
		c.mu.Unlock()
		return ErrBusy
	}
	ready := make(chan struct{})
	c.waiting = append(c.waiting, ready)
	c.mu.Unlock()

	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		index := slices.Index(c.waiting, ready)
		if index >= 0 {
			c.waiting = slices.Delete(c.waiting, index, index+1)
		}
		c.mu.Unlock()
		if index < 0 {
			// The permit was already handed to this waiter.
			c.release()
		}
		return ctx.Err()
	}
}

func (c *scryptCapacity) release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.waiting) == 0 {
		c.active--
		return
	}
	close(c.waiting[0])
	c.waiting = slices.Delete(c.waiting, 0, 1)
}
