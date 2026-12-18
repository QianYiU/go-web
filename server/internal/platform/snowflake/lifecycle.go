package snowflake

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"go-web/server/internal/platform/store"
)

// Only one generation loop can own the process at a time.
var active atomic.Bool

type registry interface {
	claim(context.Context) (int64, error)
	reserve(context.Context, int64) (int64, error)
	release(context.Context) error
}

// Open takes a node for the life of the process. ctx bounds startup only.
// Stop accepting work and drain users before calling Close.
func Open(ctx context.Context, cfg Config, s *store.Store) (*Generator, error) {
	if !cfg.valid() {
		return nil, ErrInvalidIdentity
	}
	if s == nil {
		return nil, ErrInitialization
	}
	r, err := newRegistry(cfg, s)
	if err != nil {
		return nil, err
	}
	return open(ctx, cfg, r)
}

func open(ctx context.Context, cfg Config, r registry) (result *Generator, err error) {
	if !active.CompareAndSwap(false, true) {
		return nil, ErrAlreadyRegistered
	}
	defer func() {
		if err == nil {
			return
		}
		defer active.Store(false)
		// A failed claim may have committed despite a lost reply. Never
		// release a different owner or inherit a cancelled startup context.
		if errors.Is(err, ErrNodeOccupied) {
			return
		}
		if cleanupErr := r.release(context.WithoutCancel(ctx)); cleanupErr != nil {
			err = errors.Join(err, cleanupErr, errors.New("snowflake release unconfirmed; inspect node status for manual recovery"))
		}
	}()
	floor, err := r.claim(ctx)
	if err != nil {
		return nil, err
	}
	if err = waitForWindow(ctx, floor); err != nil {
		return nil, err
	}
	g, err := newGenerator(cfg, floor, r)
	if err != nil {
		return nil, err
	}
	if err = g.renew(ctx); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if code := g.ready(g.now()); code != "" {
		return nil, code
	}
	loopCtx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	go g.run(loopCtx)
	return g, nil
}

func waitForWindow(ctx context.Context, floor int64) error {
	if floor >= maxTimestamp {
		return ErrInvalidTimestamp
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now := time.Now().UnixMilli()
		if now > maxTimestamp {
			return ErrInvalidTimestamp
		}
		if now > floor {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(min(100, floor+1-now)) * time.Millisecond):
		}
	}
}

func (g *Generator) run(ctx context.Context) {
	defer close(g.done)
	defer active.Store(false)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// A single loop serializes renewals. A transient failure leaves
			// the previous window usable and is retried on the next tick.
			_ = g.renew(ctx)
		}
	}
}

func (g *Generator) renew(ctx context.Context) error {
	g.mu.Lock()
	wall, logical := g.now()
	start := max(wall, logical, timestamp(g.last))
	if g.stopped != "" {
		g.mu.Unlock()
		return ErrNotRegistered
	}
	if wall < epoch || start > maxTimestamp {
		g.mu.Unlock()
		return ErrInvalidTimestamp
	}
	if start-wall > maxDrift {
		g.mu.Unlock()
		return ErrClockDrift
	}
	target := min(start+window-1, maxTimestamp)
	if g.until-start > renewAt || target <= g.until {
		g.mu.Unlock()
		return nil
	}
	g.mu.Unlock()

	began := time.Now()
	until, err := g.registry.reserve(ctx, target)
	duration := time.Since(began)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped != "" {
		return g.stopped
	}
	g.stats.ReservationDurationMs = float64(duration) / float64(time.Millisecond)
	if err != nil || until < target || until > maxTimestamp {
		g.stats.ReservationFailures++
		if errors.Is(err, ErrOwnershipLost) {
			g.stop(ErrOwnershipLost)
			return g.failure(ErrOwnershipLost)
		}
		return g.failure(ErrReservationFailed)
	}
	g.until = until
	g.stats.ReservationsTotal++
	return nil
}

// Close permanently disables generation, joins the renewal loop and releases
// the original token. Retry with a fresh context if release was not confirmed.
func (g *Generator) Close(ctx context.Context) error {
	g.mu.Lock()
	g.stop(ErrNotRegistered)
	g.mu.Unlock()
	select {
	case <-g.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	g.closeMu.Lock()
	defer g.closeMu.Unlock()
	if g.released {
		return nil
	}
	if err := g.registry.release(ctx); err != nil {
		g.mu.Lock()
		defer g.mu.Unlock()
		if errors.Is(err, ErrOwnershipLost) {
			return g.failure(ErrOwnershipLost)
		}
		return g.failure(ErrReleaseFailed)
	}
	g.released = true
	return nil
}
