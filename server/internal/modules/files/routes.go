package files

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/platform/logging"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(r *api.Routes) {
	upload := adminform.Require("file:upload")
	view := adminform.Require("file:view")
	r.Handle("POST", "/file/upload/check", upload, s.checkHTTP)
	r.Handle("POST", "/file/upload", upload, s.receive(false))
	r.Handle("POST", "/file/upload/chunk", upload, s.receive(true))
	r.Handle("POST", "/file/upload/merge", upload, s.mergeHTTP)
	r.Handle("GET", "/file/download/:fileName", view, s.downloadHTTP)
	r.Handle("GET", "/file/page", view, func(c *gin.Context) {
		p, err := httpx.ParsePage(c.Request.URL.Query())
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		a, _ := api.CurrentActor(c)
		result, err := s.page(c.Request.Context(), a, p)
		adminform.Respond(c, 200, result, err)
	})
	r.Handle("GET", "/file", view, func(c *gin.Context) {
		httpx.Error(c, &httpx.APIError{Code: 410, Message: "Use GET /file/page instead"})
	})
	r.Handle("DELETE", "/file/:id", adminform.Require("file:delete"), func(c *gin.Context) {
		if id, ok := httpx.PathID(c, "id"); ok {
			a, _ := api.CurrentActor(c)
			adminform.Respond(c, 200, nil, s.delete(c.Request.Context(), a, id))
		}
	})
}

func (s *Service) downloadHTTP(c *gin.Context) {
	a, _ := api.CurrentActor(c)
	name := c.Param("fileName")
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		httpx.Fail(c, apiError(400, "Invalid file name"))
		return
	}
	f, stream, err := s.download(c.Request.Context(), a, name)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	defer stream.Close()
	written, err := writeDownload(c, stream, f.OriginalName, int64(f.Size), 30*time.Second)
	ctx := c.Request.Context()
	logger := logging.FromContext(ctx).With("expected", f.Size, "written", written)
	if err == nil {
		logger.InfoContext(ctx, "download complete")
		return
	}
	logger.WarnContext(ctx, "download interrupted", "reason", downloadFailure(err))
	if !c.Writer.Written() {
		httpx.Fail(c, err)
		return
	}
	// A binary response has already started. Do not append an error envelope.
	c.Abort()
}
