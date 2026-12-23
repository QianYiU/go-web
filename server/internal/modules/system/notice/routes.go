package notice

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(r *api.Routes) {
	view := adminform.Require("notice:view")
	r.Handle(http.MethodGet, "/notice", view, func(c *gin.Context) {
		query, keyword, err := bindPage(c.Request.URL.Query())
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		page, err := s.list(c.Request.Context(), query, keyword)
		adminform.Respond(c, http.StatusOK, page, err)
	})
	r.Handle(http.MethodGet, "/notice/:id", view, func(c *gin.Context) {
		if id, ok := httpx.PathID(c, "id"); ok {
			row, err := s.get(c.Request.Context(), id)
			adminform.Respond(c, http.StatusOK, row, err)
		}
	})
	r.Handle(http.MethodPost, "/notice", adminform.Require("notice:create"), func(c *gin.Context) {
		var body adminform.Object
		if httpx.BindJSON(c, &body, false) {
			actor, _ := api.CurrentActor(c)
			row, err := s.create(c.Request.Context(), actor.ID, body)
			adminform.Respond(c, http.StatusCreated, row, err)
		}
	})
	r.Handle(http.MethodPut, "/notice/:id", adminform.Require("notice:update"), func(c *gin.Context) {
		id, ok := httpx.PathID(c, "id")
		var body adminform.Object
		if ok && httpx.BindJSON(c, &body, false) {
			row, err := s.update(c.Request.Context(), id, body)
			adminform.Respond(c, http.StatusOK, row, err)
		}
	})
	r.Handle(http.MethodDelete, "/notice/:id", adminform.Require("notice:delete"), func(c *gin.Context) {
		if id, ok := httpx.PathID(c, "id"); ok {
			adminform.Respond(c, http.StatusOK, nil, s.delete(c.Request.Context(), id))
		}
	})
}
