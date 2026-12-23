package files

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/shared/httpx"
)

func uploadFixture(t *testing.T) (*Service, *gin.Engine) {
	dir := t.TempDir()
	disk, err := filestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { disk.Close() })
	s := New(nil, nil, disk, config.Config{Upload: config.Upload{Directory: dir, SimpleMax: 32, Concurrency: 1, ReceiveMS: 300}})
	router := gin.New()
	router.Use(httpx.Errors(nil, false))
	router.POST("/upload", s.receive(false))
	router.POST("/merge", s.mergeHTTP)
	return s, router
}

func TestAdmissionAndPayloadLimit(t *testing.T) {
	s, r := uploadFixture(t)
	send := func(status int) {
		t.Helper()
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("file", "data.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, strings.Repeat("a", 33)); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/upload", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		recorder := httptest.NewRecorder()
		r.ServeHTTP(recorder, req)
		if recorder.Code != status || status == 503 && recorder.Header().Get("Retry-After") != "1" {
			t.Fatal(recorder.Code, recorder.Body.String())
		}
		if status == 503 && body.Len() == 0 {
			t.Fatal("read body before admission")
		}
	}
	release, err := s.acquire(32)
	if err != nil {
		t.Fatal(err)
	}
	send(503)
	release()
	s.cfg.ReserveBytes = 1<<53 - 1
	send(503)
	s.cfg.ReserveBytes = 0
	send(413)
	if items, err := os.ReadDir(s.cfg.Directory); err != nil || len(items) != 0 || s.active != 0 || s.reserved != 0 {
		t.Fatal("upload resources leaked", err)
	}
}

func TestTimeoutAndDisconnect(t *testing.T) {
	s, r := uploadFixture(t)
	server := httptest.NewServer(r)
	defer server.Close()
	for attempt, path := range []string{"/upload", "/merge", "/upload"} {
		conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		content, body := "multipart/form-data; boundary=slow", "--slow\r\nContent-Disposition: form-data; name=\"file\"; filename=\"x\"\r\n\r\na"
		if path == "/merge" {
			content, body = "application/json", "{"
		}
		if _, err = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: localhost\r\nContent-Type: %s\r\nContent-Length: 2048\r\nConnection: close\r\n\r\n%s", path, content, body); err != nil {
			t.Fatal(err)
		}
		if path == "/upload" {
			waitFor(t, func() bool { files, _ := os.ReadDir(s.cfg.Directory); return len(files) == 1 })
		}
		if attempt == 2 {
			conn.Close()
		} else {
			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			conn.Close()
			if resp.StatusCode != 408 {
				t.Fatalf("%s got %d", path, resp.StatusCode)
			}
		}
		waitFor(t, func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			files, _ := os.ReadDir(s.cfg.Directory)
			return len(files) == 0 && s.active == 0 && s.reserved == 0
		})
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	end := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(end) {
			t.Fatal("upload state did not settle")
		}
		time.Sleep(time.Millisecond)
	}
}
