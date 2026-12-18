// Package snowflake issues Nest-compatible IDs inside durable PostgreSQL reservations.
package snowflake

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"

	upstream "github.com/bwmarrin/snowflake"
)

const (
	epoch        int64 = 1704067200000
	maxTimestamp       = epoch + 1<<41 - 1
	maxDrift           = 5000
	window             = 1000
	renewAt            = 500
)

func init() {
	// Upstream also reads these globals during construction. Never change
	// them after init. Open serializes construction across the process.
	upstream.Epoch, upstream.NodeBits, upstream.StepBits = epoch, 10, 12
}

type Config struct {
	DatacenterID int
	WorkerID     int
}

func (c Config) valid() bool {
	return c.DatacenterID >= 0 && c.DatacenterID <= 31 && c.WorkerID >= 0 && c.WorkerID <= 31
}

func (c Config) node() int64 { return int64(c.DatacenterID<<5 | c.WorkerID) }

// Code is safe for the public health snapshot and application logs.
type Code string

func (c Code) Error() string { return string(c) }

const (
	ErrInvalidIdentity   Code = "INVALID_IDENTITY"
	ErrAlreadyRegistered Code = "ALREADY_REGISTERED"
	ErrNodeOccupied      Code = "NODE_OCCUPIED"
	ErrNotRegistered     Code = "NOT_REGISTERED"
	ErrInvalidTimestamp  Code = "INVALID_TIMESTAMP"
	ErrInvalidCandidate  Code = "INVALID_CANDIDATE"
	ErrClockDrift        Code = "CLOCK_DRIFT"
	ErrExhausted         Code = "RESERVATION_EXHAUSTED"
	ErrOwnershipLost     Code = "OWNERSHIP_LOST"
	ErrReservationFailed Code = "RESERVATION_FAILED"
	ErrReleaseFailed     Code = "RELEASE_FAILED"
	ErrInitialization    Code = "INITIALIZATION_FAILED"
	ErrUnconfirmed       Code = "RECOVERY_NOT_CONFIRMED"
)

type Status struct {
	Status                string          `json:"status"`
	GeneratedTotal        uint64          `json:"generatedTotal"`
	Failures              map[Code]uint64 `json:"failures"`
	ClockDriftMs          int64           `json:"clockDriftMs"`
	RemainingMs           int64           `json:"remainingMs"`
	ReservationsTotal     uint64          `json:"reservationsTotal"`
	ReservationFailures   uint64          `json:"reservationFailures"`
	ReservationDurationMs float64         `json:"reservationDurationMs"`
	LastErrorCode         *Code           `json:"lastErrorCode"`
}

type Generator struct {
	registry  registry
	node      int64
	floor     int64 // Entire reservation held by the previous owner.
	now       func() (wall, logical int64)
	candidate func() int64
	cancel    context.CancelFunc
	done      chan struct{}

	mu      sync.Mutex
	until   int64 // Confirmed by COMMIT, inclusive.
	last    int64
	stopped Code
	stats   Status

	closeMu  sync.Mutex
	released bool
}

func newGenerator(cfg Config, floor int64, r registry) (*Generator, error) {
	anchor := time.Now()
	node, err := upstream.NewNode(cfg.node())
	if err != nil {
		return nil, ErrInvalidIdentity
	}
	return &Generator{
		registry: r, node: cfg.node(), floor: floor,
		now: func() (int64, int64) {
			t := time.Now()
			// Like upstream, advance the original wall time by monotonic elapsed time.
			return t.UnixMilli(), anchor.Add(t.Sub(anchor)).UnixMilli()
		},
		candidate: func() int64 { return node.Generate().Int64() },
		done:      make(chan struct{}),
		stats:     Status{Failures: make(map[Code]uint64)},
	}, nil
}

func timestamp(id int64) int64 { return epoch + (id >> 22) }

func (g *Generator) failure(code Code) error {
	g.stats.Failures[code]++
	g.stats.LastErrorCode = &code
	if g.stats.Failures[code] == 1 {
		slog.Warn("snowflake failure", "code", string(code))
	}
	return code
}

func (g *Generator) stop(code Code) {
	if g.stopped == "" {
		g.stopped = code
		if g.cancel != nil {
			g.cancel()
		}
	}
}

func (g *Generator) ready(wall, logical int64) Code {
	if g.stopped != "" {
		return g.stopped
	}
	if wall < epoch || wall > maxTimestamp || logical > maxTimestamp {
		return ErrInvalidTimestamp
	}
	if logical-wall > maxDrift {
		return ErrClockDrift
	}
	if max(wall, logical) > g.until {
		return ErrExhausted
	}
	return ""
}

// NextID performs no database I/O. Never hand out a candidate based only on
// the preflight check: upstream may cross a millisecond while generating it.
func (g *Generator) NextID() (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	wall, logical := g.now()
	if code := g.ready(wall, max(logical, timestamp(g.last))); code != "" {
		return 0, g.failure(code)
	}
	id := g.candidate()
	wall, _ = g.now()
	t := timestamp(id)
	if id <= g.last || (id>>12)&1023 != g.node || t <= g.floor || t > maxTimestamp {
		g.stop(ErrInvalidCandidate)
		return 0, g.failure(ErrInvalidCandidate)
	}
	if code := g.ready(wall, t); code != "" {
		return 0, g.failure(code)
	}
	g.last = id
	g.stats.GeneratedTotal++
	return id, nil
}

// Status copies all mutable state without consuming a sequence or renewing.
func (g *Generator) Status() Status {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.stats
	s.Failures = maps.Clone(s.Failures)
	if s.LastErrorCode != nil {
		code := *s.LastErrorCode
		s.LastErrorCode = &code
	}
	wall, logical := g.now()
	logical = max(logical, timestamp(g.last))
	s.ClockDriftMs = max(0, logical-wall)
	s.RemainingMs = max(0, g.until-max(wall, logical))
	// All sequences at the last millisecond may already be consumed.
	if g.last&4095 == 4095 {
		logical = max(logical, timestamp(g.last)+1)
	}
	s.Status = "up"
	if code := g.ready(wall, logical); code != "" {
		s.Status = "down"
		s.LastErrorCode = &code
	}
	return s
}
