package menu

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(r *api.Routes) {
	r.Handle(http.MethodGet, "/menu", api.Policy{}, func(c *gin.Context) {
		actor, _ := api.CurrentActor(c)
		tree, err := s.UserTree(c.Request.Context(), actor.ID)
		adminform.Respond(c, http.StatusOK, tree, err)
	})
	r.Handle(http.MethodGet, "/menu/all", adminform.Require("menu:view"), func(c *gin.Context) {
		tree, err := s.Tree(c.Request.Context())
		adminform.Respond(c, http.StatusOK, tree, err)
	})
	r.Handle(http.MethodGet, "/menu/:id", adminform.Require("menu:view"), func(c *gin.Context) {
		if id, ok := httpx.PathID(c, "id"); ok {
			row, err := s.Get(c.Request.Context(), id)
			adminform.Respond(c, http.StatusOK, row, err)
		}
	})
	r.Handle(http.MethodPost, "/menu", adminform.Require("menu:create"), func(c *gin.Context) {
		var body adminform.Object
		if httpx.BindJSON(c, &body, false) {
			actor, _ := api.CurrentActor(c)
			row, err := s.Create(c.Request.Context(), actor, body)
			adminform.Respond(c, http.StatusCreated, row, err)
		}
	})
	r.Handle(http.MethodPut, "/menu/:id", adminform.Require("menu:update"), func(c *gin.Context) {
		id, ok := httpx.PathID(c, "id")
		var body adminform.Object
		if ok && httpx.BindJSON(c, &body, false) {
			actor, _ := api.CurrentActor(c)
			row, err := s.Update(c.Request.Context(), actor, id, body)
			adminform.Respond(c, http.StatusOK, row, err)
		}
	})
	r.Handle(http.MethodDelete, "/menu/:id", adminform.Require("menu:delete"), func(c *gin.Context) {
		if id, ok := httpx.PathID(c, "id"); ok {
			actor, _ := api.CurrentActor(c)
			adminform.Respond(c, http.StatusOK, nil, s.Delete(c.Request.Context(), actor, id))
		}
	})
}
