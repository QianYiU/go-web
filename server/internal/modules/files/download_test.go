package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type downloadWriter struct {
	*httptest.ResponseRecorder
	deadlines int
	short     bool
	flushErr  error
}

func (w *downloadWriter) SetWriteDeadline(time.Time) error {
	w.deadlines++
	return nil
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	if w.short {
		p = p[:len(p)-1]
	}
	return w.ResponseRecorder.Write(p)
}

func (w *downloadWriter) FlushError() error { return w.flushErr }

func TestDownloadBoundedStream(t *testing.T) {
	for _, tc := range []struct {
		name           string
		supply         string
		short          bool
		flushErr, want error
		written        int
	}{
		{"bounded", "abcdef", false, nil, nil, 3},
		{"short write", "abc", true, nil, io.ErrShortWrite, 2},
		{"flush error", "abc", false, io.ErrClosedPipe, io.ErrClosedPipe, 3},
		{"short source", "ab", false, nil, io.ErrUnexpectedEOF, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &downloadWriter{ResponseRecorder: httptest.NewRecorder(), short: tc.short, flushErr: tc.flushErr}
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			n, err := writeDownload(c, strings.NewReader(tc.supply), "name.txt", 3, time.Second)
			if !errors.Is(err, tc.want) || n != int64(tc.written) || c.Writer.Size() != tc.written || w.Body.String() != tc.supply[:tc.written] {
				t.Fatalf("written=%d body=%q error=%v", n, w.Body, err)
			}
			if (tc.short || tc.flushErr != nil) && w.deadlines != 1 {
				t.Fatal("extended deadline without a successful flush")
			}
		})
	}
}

func TestDownloadBackpressure(t *testing.T) {
	for _, mode := range []string{"timeout", "disconnect", "shutdown"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			idle := 15 * time.Second
			if mode == "timeout" {
				idle = 250 * time.Millisecond
			}
			router := gin.New()
			router.GET("/", func(c *gin.Context) {
				_, err := writeDownload(c, zeroReader{}, "test.bin", 64<<20, idle)
				done <- err
			})
			server := httptest.NewUnstartedServer(router)
			server.Config.BaseContext = func(net.Listener) context.Context { return ctx }
			server.Start()
			defer server.Close()
			res, err := server.Client().Get(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			select {
			case err := <-done:
				t.Fatal("write did not stall", err)
			case <-time.After(50 * time.Millisecond):
			}
			switch mode {
			case "disconnect":
				res.Body.Close()
			case "shutdown":
				// As in cmd/api, close admission and cancel outstanding requests
				// at the end of the grace period, before releasing dependencies.
				timer := time.AfterFunc(20*time.Millisecond, cancel)
				defer timer.Stop()
				deadline, stop := context.WithTimeout(t.Context(), 3*time.Second)
				defer stop()
				if err := server.Config.Shutdown(deadline); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-done:
				var netErr net.Error
				if err == nil || mode == "timeout" && (!errors.As(err, &netErr) || !netErr.Timeout()) {
					t.Fatalf("expected interrupted transfer, got %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("blocked write was not interrupted")
			}
		})
	}
}

type zeroReader struct{}

func (zeroReader) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestDownloadKeepAlive(t *testing.T) {
	router := gin.New()
	router.GET("/file", func(c *gin.Context) {
		if _, err := writeDownload(c, bytes.NewBufferString("ok"), "name.txt", 2, time.Second); err != nil {
			t.Error(err)
		}
	})
	router.POST("/ordinary", func(c *gin.Context) {
		time.Sleep(300 * time.Millisecond)
		c.String(200, "too late")
	})
	server := httptest.NewUnstartedServer(router)
	server.Config.WriteTimeout = 150 * time.Millisecond
	server.Start()
	defer server.Close()
	client := server.Client()
	res, err := client.Get(server.URL + "/file")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || string(body) != "ok" {
		t.Fatal(string(body), err)
	}
	var reused bool
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused }}
	// POST with a body prevents the transport from transparently retrying.
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(t.Context(), trace), "POST", server.URL+"/ordinary", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	res, err = client.Do(req)
	if err == nil {
		res.Body.Close()
		t.Fatal("ordinary request outlived server timeout")
	}
	if !reused {
		t.Fatal("connection was not reused")
	}
}
