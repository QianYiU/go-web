package files

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// TCP may advertise a closed window while the receiver drains buffered data.
// Credit flushed bytes at 512 B/s, bounded to two additional idle intervals.
// A blocked write earns no further credit. Cancellation always takes priority.
func downloadDeadline(previous, now time.Time, idle time.Duration, flushed int) time.Time {
	const bytesPerSecond = 512
	credit := previous.Sub(now.Add(idle)) + time.Duration(flushed)*time.Second/bytesPerSecond
	return now.Add(idle + min(max(credit, 0), 2*idle))
}

// Gin counts the bytes written, but its Flush method discards network errors.
// Use the underlying writer only for deadlines and error-aware flushing.
func writeDownload(c *gin.Context, src io.Reader, name string, size int64, idle time.Duration) (int64, error) {
	ctx := c.Request.Context()
	w, ok := c.Writer.(interface{ Unwrap() http.ResponseWriter })
	if !ok {
		return 0, http.ErrNotSupported
	}
	controller := http.NewResponseController(w.Unwrap())
	var mu sync.Mutex
	var deadline time.Time
	renew := func(flushed int) error {
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		deadline = downloadDeadline(deadline, time.Now(), idle, flushed)
		return controller.SetWriteDeadline(deadline)
	}
	if err := renew(0); err != nil {
		return 0, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		mu.Lock()
		defer mu.Unlock()
		_ = controller.SetWriteDeadline(time.Now())
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()

	c.Header("Content-Type", mimeType(name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(url.QueryEscape(name), "+", "%20")+`"`)
	c.Header("Content-Length", strconv.FormatInt(size, 10))
	c.Writer.WriteHeaderNow()

	// At 512 B/s a single 32 KiB write could block for over a minute.
	buf := make([]byte, 4<<10)
	var written int64
	for written < size {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		part := buf[:min(int64(len(buf)), size-written)]
		n, readErr := io.ReadFull(src, part)
		if n > 0 {
			count, err := c.Writer.Write(part[:n])
			written += int64(count)
			if err == nil && count != n {
				err = io.ErrShortWrite
			}
			if err == nil {
				err = controller.Flush()
			}
			if err != nil {
				return written, err
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				readErr = io.ErrUnexpectedEOF
			}
			return written, readErr
		}
		if written < size {
			if err := renew(n); err != nil {
				return written, err
			}
		}
	}
	return written, nil
}

// Do not log filesystem paths or raw network errors.
func downloadFailure(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, io.ErrShortWrite):
		return "short write"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "truncated file"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "write timeout"
	case errors.As(err, &netErr):
		return "connection error"
	default:
		return "I/O error"
	}
}
