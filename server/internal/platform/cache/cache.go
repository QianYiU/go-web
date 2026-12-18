// Package cache provides a namespaced Redis client. Redis errors are returned to
// callers so security-sensitive operations can fail closed.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrNotFound = errors.New("cache key not found")

type Options struct {
	Addr     string
	Password string
	DB       int
	Prefix   string
}

type Client struct {
	redis  *redis.Client
	prefix string
}

// New validates configuration without connecting. Ping explicitly checks readiness.
func New(opts Options) (*Client, error) {
	if strings.TrimSpace(opts.Addr) == "" || opts.DB < 0 {
		return nil, errors.New("cache requires Redis address and nonnegative DB")
	}
	if err := validateSegment(opts.Prefix); err != nil {
		return nil, fmt.Errorf("cache prefix: %w", err)
	}
	return &Client{
		redis:  redis.NewClient(&redis.Options{ContextTimeoutEnabled: true, Addr: opts.Addr, Password: opts.Password, DB: opts.DB}),
		prefix: opts.Prefix,
	}, nil
}

func (c *Client) Ping(ctx context.Context) error { return c.redis.Ping(ctx).Err() }
func (c *Client) Close() error                   { return c.redis.Close() }

// Redis exposes the underlying client for domain-specific atomic scripts.
// Callers must use Key to preserve this application's namespace.
func (c *Client) Redis() *redis.Client { return c.redis }

func (c *Client) Key(parts ...string) (string, error) {
	if len(parts) == 0 {
		return "", errors.New("cache key requires at least one segment")
	}
	for _, part := range parts {
		if err := validateSegment(part); err != nil {
			return "", err
		}
	}
	return c.prefix + ":" + strings.Join(parts, ":"), nil
}

func validateSegment(part string) error {
	if part == "" || strings.Contains(part, "..") {
		return fmt.Errorf("invalid namespace segment %q", part)
	}
	for _, r := range part {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == ':' || r == '.' {
			continue
		}
		return fmt.Errorf("invalid namespace segment %q", part)
	}
	return nil
}

func (c *Client) Get(ctx context.Context, namespace, key string, dst any) error {
	k, err := c.Key(namespace, key)
	if err != nil {
		return err
	}
	value, err := c.redis.Get(ctx, k).Bytes()
	if errors.Is(err, redis.Nil) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(value, dst)
}

func (c *Client) Set(ctx context.Context, namespace, key string, value any, ttl time.Duration) error {
	if ttl < 0 {
		return errors.New("cache TTL must be nonnegative")
	}
	k, err := c.Key(namespace, key)
	if err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.redis.Set(ctx, k, data, ttl).Err()
}

func (c *Client) Delete(ctx context.Context, namespace, key string) error {
	k, err := c.Key(namespace, key)
	if err != nil {
		return err
	}
	return c.redis.Del(ctx, k).Err()
}

func (c *Client) Exists(ctx context.Context, namespace, key string) (bool, error) {
	k, err := c.Key(namespace, key)
	if err != nil {
		return false, err
	}
	n, err := c.redis.Exists(ctx, k).Result()
	return n == 1, err
}

// Increment atomically creates a fixed-window counter with an expiry.
func (c *Client) Increment(ctx context.Context, namespace, key string, window time.Duration) (int64, error) {
	if window < time.Millisecond {
		return 0, errors.New("counter window must be positive")
	}
	k, err := c.Key(namespace, key)
	if err != nil {
		return 0, err
	}
	return incrementScript.Run(ctx, c.redis, []string{k}, window.Milliseconds()).Int64()
}

var incrementScript = redis.NewScript(`
local hits = redis.call('INCR', KEYS[1])
if hits == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return hits
`)
