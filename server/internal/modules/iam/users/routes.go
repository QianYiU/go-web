package users

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(r *api.Routes) {
	allow := func(permission string) api.Policy {
		return api.Policy{Permissions: []string{"user:" + permission}}
	}
	r.Handle(http.MethodPost, "/users", allow("create"), s.create)
	r.Handle(http.MethodGet, "/users", allow("view"), s.list)
	r.Handle(http.MethodGet, "/users/:id", allow("view"), s.get)
	r.Handle(http.MethodPut, "/users/:id", allow("update"), s.update)
	r.Handle(http.MethodPut, "/users/:id/password", allow("reset-password"), s.reset)
	r.Handle(http.MethodDelete, "/users/:id", allow("delete"), s.delete)
}

func (s *Service) create(c *gin.Context) {
	var input account.Registration
	if !httpx.BindJSON(c, &input, false) {
		return
	}
	actor, _ := api.CurrentActor(c)
	result, err := s.accounts.Create(c.Request.Context(), actor, input)
	respond(c, http.StatusCreated, result, err)
}

func (s *Service) list(c *gin.Context) {
	values := c.Request.URL.Query()
	page, err := httpx.ParsePage(values)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	for _, key := range []string{"order", "orderBy", "keyword"} {
		if len(values[key]) > 1 {
			httpx.Fail(c, adminform.Invalid(key, "Expected a single query value"))
			return
		}
	}
	if order := values.Get("order"); values.Has("order") && order != "asc" && order != "desc" {
		httpx.Fail(c, adminform.Invalid("order", "Must be asc or desc"))
		return
	}
	keyword := values.Get("keyword")
	if strings.ContainsRune(keyword, 0) {
		httpx.Fail(c, adminform.Invalid("keyword", "Invalid text"))
		return
	}
	actor, _ := api.CurrentActor(c)
	result, err := s.List(c.Request.Context(), actor, page, keyword)
	respond(c, http.StatusOK, result, err)
}

func (s *Service) get(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	actor, _ := api.CurrentActor(c)
	result, err := s.Get(c.Request.Context(), actor, id)
	respond(c, http.StatusOK, result, err)
}

func (s *Service) update(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	var input UpdateInput
	if !ok || !httpx.BindJSON(c, &input, true) {
		return
	}
	actor, _ := api.CurrentActor(c)
	result, err := s.Update(c.Request.Context(), actor, id, input)
	respond(c, http.StatusOK, result, err)
}

func (s *Service) reset(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	var input struct {
		Password string `json:"password"`
	}
	if !ok || !httpx.BindJSON(c, &input, true) {
		return
	}
	actor, _ := api.CurrentActor(c)
	respond(c, http.StatusOK, nil, s.accounts.ResetPassword(c.Request.Context(), actor, id, input.Password))
}

func (s *Service) delete(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	actor, _ := api.CurrentActor(c)
	respond(c, http.StatusOK, nil, s.Delete(c.Request.Context(), actor, id))
}

func respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, status, data)
}
