package cache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestValidationAndLazyConnection(t *testing.T) {
	if _, err := New(Options{Addr: "localhost:6379", Prefix: "bad*prefix"}); err == nil {
		t.Fatal("expected invalid prefix")
	}
	c, err := New(Options{Addr: "127.0.0.1:1", Prefix: "go-web:test", DB: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Key("cache", "bad*key"); err == nil {
		t.Fatal("expected invalid key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Allow(ctx, "GET:/api/x", "ip", 1, time.Second, 0); err == nil {
		t.Fatal("rate limiting must fail closed when Redis is unavailable")
	}
}

func TestRedisIntegration(t *testing.T) {
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("GO_WEB_TEST_REDIS_ADDR is unset")
	}
	db, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	prefix := "go-web:b3:" + hex.EncodeToString(random[:])
	c, err := New(Options{Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: db, Prefix: prefix})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	defer func() {
		for _, key := range keys {
			if err := c.redis.Del(context.Background(), key).Err(); err != nil {
				t.Error(err)
			}
		}
	}()
	track := func(parts ...string) {
		key, err := c.Key(parts...)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	track("cache", "value")
	if err := c.Set(ctx, "cache", "value", map[string]int{"n": 7}, time.Minute); err != nil {
		t.Fatal(err)
	}
	var value map[string]int
	if err := c.Get(ctx, "cache", "value", &value); err != nil || value["n"] != 7 {
		t.Fatalf("get: %v, %v", value, err)
	}
	if exists, err := c.Exists(ctx, "cache", "value"); err != nil || !exists {
		t.Fatalf("exists: %v, %v", exists, err)
	}
	if err := c.Delete(ctx, "cache", "value"); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, "cache", "value", &value); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing key: %v", err)
	}

	track("counter", "hits")
	const workers = 32
	results := make(chan int64, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := c.Increment(ctx, "counter", "hits", time.Minute)
			if err != nil {
				t.Error(err)
				return
			}
			results <- n
		}()
	}
	wg.Wait()
	close(results)
	seen := make(map[int64]bool)
	for n := range results {
		seen[n] = true
	}
	if len(seen) != workers || !seen[1] || !seen[workers] {
		t.Fatalf("non-atomic increments: %v", seen)
	}
	counter, _ := c.Key("counter", "hits")
	if ttl, err := c.redis.PTTL(ctx, counter).Result(); err != nil || ttl <= 0 || ttl > time.Minute {
		t.Fatalf("counter did not get a bounded TTL: %v %v", ttl, err)
	}

	track("throttle", digest("GET:/api/test"), digest("client"))
	key, _ := c.Key("throttle", digest("GET:/api/test"), digest("client"))
	keys = append(keys, key+":blocked")
	resultsLimit := make(chan RateLimitResult, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := c.Allow(ctx, "GET:/api/test", "client", 10, time.Minute, time.Second)
			if err != nil {
				t.Error(err)
				return
			}
			resultsLimit <- r
		}()
	}
	wg.Wait()
	close(resultsLimit)
	allowed := 0
	blocked := 0
	for r := range resultsLimit {
		if r.Blocked {
			blocked++
		} else {
			allowed++
		}
	}
	if allowed != 10 || blocked != workers-10 {
		t.Fatalf("allow=%d blocked=%d", allowed, blocked)
	}
}
