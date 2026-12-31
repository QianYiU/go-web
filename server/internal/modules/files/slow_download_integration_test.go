package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// Reproduce the 68s slow read over TCP, then verify the complete response.
func TestDownloadSlowReceiver(t *testing.T) {
	if os.Getenv("GO_WEB_TEST_BIN") == "" {
		t.Skip("run make test-integration for the real-time TCP test")
	}
	t.Parallel()
	const size = 8 << 20
	payload := make([]byte, size)
	rand.NewChaCha8([32]byte{}).Read(payload)
	done := make(chan error, 1)
	router := gin.New()
	router.GET("/", func(c *gin.Context) {
		_, err := writeDownload(c, bytes.NewReader(payload), "slow.bin", size, 30*time.Second)
		done <- err
	})
	server := httptest.NewUnstartedServer(router)
	server.Config.WriteTimeout = 30 * time.Second
	server.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		if err := c.(*net.TCPConn).SetWriteBuffer(8192); err != nil {
			t.Error(err)
		}
		return ctx
	}
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Timeout = 150 * time.Second
	client.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := new(net.Dialer).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		if err := conn.(*net.TCPConn).SetReadBuffer(8192); err != nil {
			conn.Close()
			return nil, err
		}
		return conn, nil
	}
	res, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength != size {
		t.Fatalf("status=%d length=%d", res.StatusCode, res.ContentLength)
	}
	digest := sha256.New()
	ticks := time.NewTicker(500 * time.Millisecond)
	defer ticks.Stop()
	for i := range 136 {
		select {
		case err := <-done:
			t.Fatalf("server stopped after %d bytes read: %v", i*256, err)
		case <-ticks.C:
			if _, err := io.CopyN(digest, res.Body, 256); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := io.Copy(digest, res.Body); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	expected := sha256.Sum256(payload)
	if !bytes.Equal(digest.Sum(nil), expected[:]) {
		t.Fatal("download digest mismatch")
	}
}
