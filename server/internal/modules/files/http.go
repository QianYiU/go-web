package files

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/api"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

var uploadUUID = regexp.MustCompile("(?i)^(?:[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}|00000000-0000-0000-0000-000000000000|ffffffff-ffff-ffff-ffff-ffffffffffff)$")

func parseUploadID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if !uploadUUID.MatchString(value) || id.Scan(value) != nil {
		return id, adminform.Invalid("uploadId", "Invalid UUID")
	}
	return id, nil
}

func parseCheck(body adminform.Object) (declaration, error) {
	var d declaration
	name, err := body.Text("fileName", 255, true, false)
	if err != nil {
		return d, err
	}
	hash, err := body.Text("fileHash", 64, true, false)
	if err != nil {
		return d, err
	}
	if _, err := hex.DecodeString(hash.String); len(hash.String) != 64 || err != nil {
		return d, adminform.Invalid("fileHash", "A SHA-256 digest is required")
	}
	if raw := body["fileSize"]; len(raw) == 0 || raw[0] < '0' || raw[0] > '9' {
		return d, adminform.Invalid("fileSize", "Expected a positive integer")
	}
	size, err := body.Int("fileSize", 1, math.MaxInt32)
	if err != nil {
		return d, err
	}
	d.name, d.hash, d.size = name.String, strings.ToLower(hash.String), *size
	id, err := body.String("uploadId")
	if err != nil {
		return d, err
	}
	if id != nil {
		d.id, err = parseUploadID(*id)
	}
	return d, err
}

func (s *Service) checkHTTP(c *gin.Context) {
	var body adminform.Object
	if !httpx.BindJSON(c, &body, false) {
		return
	}
	d, err := parseCheck(body)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	a, _ := api.CurrentActor(c)
	result, err := s.check(c.Request.Context(), a.ID, d)
	adminform.Respond(c, 201, result, err)
}

// Override the server's normal body and response deadlines only on guarded
// upload routes. A short write allowance leaves time to return a 408.
func (s *Service) deadline(c *gin.Context) (context.Context, context.CancelFunc) {
	end := time.Now().Add(time.Duration(s.cfg.ReceiveMS) * time.Millisecond)
	controller := http.NewResponseController(c.Writer)
	_ = controller.SetReadDeadline(end)
	_ = controller.SetWriteDeadline(end.Add(5 * time.Second))
	ctx, cancel := context.WithDeadline(c.Request.Context(), end)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = controller.SetReadDeadline(time.Now())
	})
	return ctx, func() {
		if !stop() {
			<-done
		}
		cancel()
	}
}

func uploadResult(c *gin.Context, ctx context.Context, data any, err error) {
	var netErr net.Error
	var maxBytes *http.MaxBytesError
	switch {
	case err == nil:
		httpx.Success(c, 201, data)
		return
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout():
		err = apiError(408, "Upload receive timed out")
	case errors.Is(err, filestore.ErrTooLarge) || errors.As(err, &maxBytes):
		err = apiError(413, "File exceeds upload size limit")
	case httpx.FromError(err, false).Code == 503:
		c.Header("Retry-After", "1")
	}
	httpx.Fail(c, err)
}

func (s *Service) mergeHTTP(c *gin.Context) {
	ctx, cancel := s.deadline(c)
	defer cancel()
	var body adminform.Object
	if !httpx.BindJSON(c, &body, false) {
		return
	}
	value, err := body.String("uploadId")
	if err != nil || len(body) != 1 || value == nil {
		httpx.Fail(c, adminform.Invalid("uploadId", "Expected only uploadId"))
		return
	}
	id, err := parseUploadID(*value)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	a, _ := api.CurrentActor(c)
	result, err := s.merge(ctx, a.ID, id)
	uploadResult(c, ctx, result, err)
}

func (s *Service) acquire(limit int64) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active >= s.cfg.Concurrency {
		return nil, apiError(503, "Upload capacity is busy")
	}
	free, err := s.disk.Available()
	if err != nil || free < s.reserved+limit+int64(s.cfg.ReserveBytes) {
		return nil, apiError(503, "Upload storage is temporarily unavailable")
	}
	s.active++
	s.reserved += limit
	return func() { s.mu.Lock(); s.active--; s.reserved -= limit; s.mu.Unlock() }, nil
}

func (s *Service) receive(chunk bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := int64(s.cfg.SimpleMax)
		if chunk {
			limit = 20 << 20
		}
		release, err := s.acquire(limit)
		if err != nil {
			c.Header("Retry-After", "1")
			httpx.Fail(c, err)
			return
		}
		defer release()
		ctx, cancel := s.deadline(c)
		defer cancel()
		result, err := s.multipart(ctx, c, chunk, limit)
		uploadResult(c, ctx, result, err)
	}
}

func (s *Service) multipart(ctx context.Context, c *gin.Context, chunk bool, limit int64) (any, error) {
	invalid := apiError(400, "Invalid multipart upload")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+(64<<10))
	parts, err := c.Request.MultipartReader()
	if err != nil {
		return nil, invalid
	}
	var file *filestore.Temporary
	var name string
	fields := adminform.Object{}
	defer func() { file.Discard() }()
	for {
		part, err := parts.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, partError(err)
		}
		field := part.FormName()
		if part.FileName() != "" {
			if field != "file" || file != nil {
				return nil, invalid
			}
			name = part.FileName()
			if !utf8.ValidString(name) || strings.ContainsRune(name, 0) || httpx.Length(name) > 255 {
				return nil, invalid
			}
			file, err = s.disk.Stage(ctx, limit, func(w io.Writer) error {
				_, err := io.Copy(w, part)
				return err
			})
			if err != nil {
				return nil, partError(err)
			}
			continue
		}
		if chunk && (field != "uploadId" && field != "chunkIndex" || fields[field] != nil) {
			return nil, invalid
		}
		b, err := io.ReadAll(io.LimitReader(part, 257))
		if err != nil {
			return nil, partError(err)
		}
		if len(b) > 256 {
			return nil, invalid
		}
		if chunk {
			fields[field], _ = json.Marshal(string(b))
		}
	}
	if file == nil {
		return nil, invalid
	}
	a, _ := api.CurrentActor(c)
	if !chunk {
		return s.simple(ctx, a.ID, name, file)
	}
	value, err := fields.String("uploadId")
	if err != nil || value == nil {
		return nil, invalid
	}
	id, err := parseUploadID(*value)
	if err != nil {
		return nil, err
	}
	index, err := fields.Int("chunkIndex", 0, math.MaxInt32)
	if err != nil || index == nil {
		return nil, invalid
	}
	err = s.chunk(ctx, a.ID, id, *index, file)
	return gin.H{"uploaded": true, "chunkIndex": *index}, err
}

func partError(err error) error {
	var maxBytes *http.MaxBytesError
	var netErr net.Error
	var diskErr *os.PathError
	if errors.Is(err, filestore.ErrTooLarge) || errors.As(err, &maxBytes) || errors.As(err, &netErr) || errors.As(err, &diskErr) {
		return err
	}
	return apiError(400, "Invalid multipart upload")
}
