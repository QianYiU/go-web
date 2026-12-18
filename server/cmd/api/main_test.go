package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestDrainWaitsForHandlerCleanupAfterCancellation(t *testing.T) {
	requests, cancel := context.WithCancel(context.Background())
	started, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(cancelled)
		<-release // Simulate finalizing a transaction after the grace period.
	}))
	server.Config.BaseContext = func(net.Listener) context.Context { return requests }
	server.Start()
	defer server.Close()
	defer cancel()
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	go func() {
		if resp, err := server.Client().Get(server.URL); err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not start")
	}
	done := make(chan error, 1)
	go func() { done <- drain(server.Config, cancel, 20*time.Millisecond) }()
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not receive cancellation")
	}
	select {
	case err := <-done:
		t.Fatalf("dependencies could be released before handler cleanup: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	unblock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not finish")
	}
}
