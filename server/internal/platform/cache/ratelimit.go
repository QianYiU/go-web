package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type RateLimitResult struct {
	Hits       int64
	Remaining  time.Duration
	Blocked    bool
	RetryAfter time.Duration
}

// Allow applies a shared, fixed-window limit. A positive blockDuration keeps
// denying requests after the limit is exceeded; zero uses the window only.
// A Redis error must be treated as unavailable by the HTTP caller.
func (c *Client) Allow(ctx context.Context, bucket, identity string, limit int64, window, blockDuration time.Duration) (RateLimitResult, error) {
	if limit <= 0 || window < time.Millisecond || blockDuration < 0 {
		return RateLimitResult{}, errors.New("invalid rate limit")
	}
	if bucket == "" || identity == "" {
		return RateLimitResult{}, errors.New("rate limit bucket and identity are required")
	}
	k, err := c.Key("throttle", digest(bucket), digest(identity))
	if err != nil {
		return RateLimitResult{}, err
	}
	values, err := rateLimitScript.Run(ctx, c.redis, []string{k, k + ":blocked"}, window.Milliseconds(), limit, blockDuration.Milliseconds()).Int64Slice()
	if err != nil {
		return RateLimitResult{}, fmt.Errorf("rate limit unavailable: %w", err)
	}
	if len(values) != 4 {
		return RateLimitResult{}, errors.New("unexpected rate limit result")
	}
	return RateLimitResult{Hits: values[0], Remaining: durationMS(values[1]), Blocked: values[2] != 0, RetryAfter: durationMS(values[3])}, nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func durationMS(n int64) time.Duration {
	if n < 0 {
		return 0
	}
	return time.Duration(n) * time.Millisecond
}

var rateLimitScript = redis.NewScript(`
local blocked = redis.call('PTTL', KEYS[2])
if blocked > 0 then return {0, blocked, 1, blocked} end
local hits = redis.call('INCR', KEYS[1])
local expires = redis.call('PTTL', KEYS[1])
if hits == 1 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
  expires = tonumber(ARGV[1])
end
if hits > tonumber(ARGV[2]) then
  if tonumber(ARGV[3]) > 0 then
    redis.call('SET', KEYS[2], '1', 'PX', ARGV[3])
    return {hits, expires, 1, tonumber(ARGV[3])}
  end
  return {hits, expires, 1, expires}
end
return {hits, expires, 0, 0}
`)
