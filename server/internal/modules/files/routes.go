package files

import (
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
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
	c.Header("Content-Type", mimeType(f.OriginalName))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(url.QueryEscape(f.OriginalName), "+", "%20")+`"`)
	c.Header("Content-Length", strconv.Itoa(int(f.Size)))
	c.Writer.WriteHeaderNow()
	// On disconnect stop reading immediately. Never append JSON to a binary stream.
	if _, err := io.CopyN(c.Writer, stream, int64(f.Size)); err != nil {
		c.Abort()
	}
}
