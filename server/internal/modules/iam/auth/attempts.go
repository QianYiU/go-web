package auth

import (
	"container/list"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"go-web/server/internal/shared/httpx"
)

const (
	attemptWindow = 15 * time.Minute
	accountLimit  = 5
	ipLimit       = 20
	maxLocal      = 10000
)

// Counters expire in insertion order because their windows never slide.
// Keep the local floor even if Redis evicts a key during the window.
type localCounters struct {
	mu    sync.Mutex
	keys  map[string]*list.Element
	order list.List
}

type localCount struct {
	key   string
	hits  int64
	until time.Time
}

func (l *localCounters) remove(e *list.Element) {
	delete(l.keys, l.order.Remove(e).(*localCount).key)
}

func (l *localCounters) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.keys[key]; e != nil {
		l.remove(e)
	}
}

func (l *localCounters) count(key string, increment bool) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for oldest := l.order.Front(); oldest != nil && !oldest.Value.(*localCount).until.After(now); oldest = l.order.Front() {
		l.remove(oldest)
	}
	e := l.keys[key]
	if e == nil {
		if !increment {
			return 0
		}
		if l.keys == nil {
			l.keys = make(map[string]*list.Element)
		}
		if len(l.keys) >= maxLocal {
			l.remove(l.order.Front())
		}
		e = l.order.PushBack(&localCount{key: key, until: now.Add(attemptWindow)})
		l.keys[key] = e
	}
	c := e.Value.(*localCount)
	if increment {
		c.hits++
	}
	return c.hits
}

func unavailable() error {
	return &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Login rate limiting is temporarily unavailable"}
}

func tooMany() error {
	return &httpx.APIError{Code: http.StatusTooManyRequests, Message: "Too many login attempts. Try again later."}
}

// Hash identifiers before they reach Redis. A known account always uses its
// immutable ID, so email and username share one budget across API instances.
func (s *Service) attemptKey(scope, value string) (string, error) {
	if s.cache == nil {
		return "", unavailable()
	}
	return s.cache.Key("auth", "login-attempt", scope, fmt.Sprintf("%x", sha256.Sum256([]byte(value))))
}

func (s *Service) checkAttempts(ctx context.Context, key string, limit int64) error {
	count, err := s.cache.Redis().Get(ctx, key).Int64()
	if err != nil && !errors.Is(err, redis.Nil) {
		return unavailable()
	}
	if max(count, s.local.count(key, false)) >= limit {
		return tooMany()
	}
	return nil
}

// Recheck both limits atomically when recording a failure, including attempts
// that finished hashing concurrently. Neither window slides on a later hit.
var recordFailure = redis.NewScript(`
for i, key in ipairs(KEYS) do
  if tonumber(redis.call('GET', key) or '0') >= tonumber(ARGV[i]) then
    return 0
  end
end
for _, key in ipairs(KEYS) do
  if redis.call('INCR', key) == 1 then
    redis.call('PEXPIRE', key, ARGV[3])
  end
end
return 1
`)

func (s *Service) failAttempt(ctx context.Context, accountKey, ipKey string) error {
	counted, err := recordFailure.Run(ctx, s.cache.Redis(), []string{accountKey, ipKey}, accountLimit, ipLimit, attemptWindow.Milliseconds()).Int()
	if err != nil {
		return unavailable()
	}
	if counted == 0 {
		return tooMany()
	}
	accountHits := s.local.count(accountKey, true)
	ipHits := s.local.count(ipKey, true)
	if accountHits > accountLimit || ipHits > ipLimit {
		return tooMany()
	}
	return nil
}
