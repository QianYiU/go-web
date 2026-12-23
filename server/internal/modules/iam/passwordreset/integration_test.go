package passwordreset

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/shared/httpx"
)

type memorySender struct {
	enabled bool
	codes   []string
	fail    bool
}

func (m *memorySender) Enabled() bool { return m.enabled }

func (m *memorySender) Submit(_ string, code string) error {
	m.codes = append(m.codes, code)
	if m.fail {
		return errors.New("temporary SMTP submission failure")
	}
	return nil
}

type credentials struct {
	current account.Credential
}

func (m *credentials) Lookup(_ context.Context, email, _ string) (account.Credential, error) {
	switch email {
	case "active@example.org":
		return m.current, nil
	case "disabled@example.org":
		return account.Credential{ID: 2, PasswordHash: "different"}, nil
	default:
		return account.Credential{}, pgx.ErrNoRows
	}
}

func (m *credentials) ResetFromEmail(_ context.Context, original account.Credential, _, _ string) (bool, error) {
	return original == m.current, nil
}

func resetRedis(t *testing.T) (*cache.Client, cache.Options) {
	t.Helper()
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("GO_WEB_TEST_REDIS_ADDR is unset")
	}
	index, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	opts := cache.Options{Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: index, Prefix: "go-web:password-reset-test:" + uuid.NewString()}
	client, err := cache.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer client.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var keys []string
		it := client.Redis().Scan(ctx, 0, opts.Prefix+":*", 100).Iterator()
		for it.Next(ctx) {
			keys = append(keys, it.Val())
		}
		if err := it.Err(); err != nil {
			t.Error(err)
		}
		if len(keys) > 0 {
			if err := client.Redis().Del(ctx, keys...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	return client, opts
}

func wantHTTP(t *testing.T, err error, status int) {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != status {
		t.Fatalf("want HTTP %d, got %v", status, err)
	}
}

func TestPasswordResetRedis(t *testing.T) {
	client, opts := resetRedis(t)
	sender := &memorySender{enabled: true, fail: true}
	accounts := &credentials{current: account.Credential{ID: 1, PasswordHash: "original", Status: 1}}
	s := New(accounts, client, sender, strings.Repeat("k", 32))
	ctx := t.Context()
	const active = "active@example.org"
	const password = "Managed36-Pass"

	request := func(email string) {
		t.Helper()
		if err := s.RequestCode(ctx, email); err != nil {
			t.Fatal(err)
		}
	}
	deleteKey := func(key string) {
		t.Helper()
		if err := client.Redis().Del(ctx, key).Err(); err != nil {
			t.Fatal(err)
		}
	}
	key, err := s.challengeKey(active)
	if err != nil {
		t.Fatal(err)
	}
	request(" Active@Example.ORG ")
	request(active)
	for _, email := range []string{"nobody@example.org", "disabled@example.org"} {
		request(email)
		wantHTTP(t, s.Reset(ctx, email, "123456", password), http.StatusBadRequest)
	}
	if len(sender.codes) != 1 || len(sender.codes[0]) != 6 {
		t.Fatalf("expected one delivery despite cooldown and ineligible accounts")
	}
	code := sender.codes[0]
	ttl, err := client.Redis().TTL(ctx, key+":code").Result()
	if err != nil || ttl > validity || ttl < validity-time.Second {
		t.Fatalf("challenge TTL = %v, err = %v", ttl, err)
	}
	digest, err := client.Redis().HGet(ctx, key+":code", "digest").Result()
	if err != nil || digest != s.codeDigest(active, code, accounts.current) || strings.Contains(key, active) {
		t.Fatal("Redis did not store a namespaced, account-bound challenge digest", err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range cap(results) {
		wg.Go(func() { results <- s.Reset(ctx, active, " "+code+" ", password) })
	}
	wg.Wait()
	close(results)
	var consumed int
	for err := range results {
		if err == nil {
			consumed++
		} else {
			wantHTTP(t, err, http.StatusBadRequest)
		}
	}
	if consumed != 1 {
		t.Fatalf("consumed one-time challenge %d times", consumed)
	}

	deleteKey(key + ":cooldown")
	request(active)
	code = sender.codes[1]
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for range codeMaxAttempts {
		wantHTTP(t, s.Reset(ctx, active, wrong, password), http.StatusBadRequest)
	}
	wantHTTP(t, s.Reset(ctx, active, code, password), http.StatusBadRequest)

	deleteKey(key + ":cooldown")
	request(active)
	code = sender.codes[2]
	accounts.current.PasswordHash = "changed"
	wantHTTP(t, s.Reset(ctx, active, code, password), http.StatusBadRequest)

	deleteKey(key + ":cooldown")
	request(active)
	code = sender.codes[3]
	if err := client.Redis().PExpire(ctx, key+":code", time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	wantHTTP(t, s.Reset(ctx, active, code, password), http.StatusBadRequest)

	for range 2 {
		deleteKey(key + ":cooldown")
		request(active)
	}
	if len(sender.codes) != sendsPerWindow {
		t.Fatalf("sent %d codes in one hour, want %d", len(sender.codes), sendsPerWindow)
	}
	sender.enabled = false
	wantHTTP(t, s.RequestCode(ctx, active), http.StatusServiceUnavailable)
	sender.enabled = true
	failed, err := cache.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := failed.Close(); err != nil {
		t.Fatal(err)
	}
	s.cache = failed
	wantHTTP(t, s.RequestCode(ctx, active), http.StatusServiceUnavailable)
	wantHTTP(t, s.Reset(ctx, active, "123456", password), http.StatusServiceUnavailable)
}
