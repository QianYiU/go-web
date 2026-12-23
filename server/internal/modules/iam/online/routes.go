package online

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(r *api.Routes) {
	view := api.Policy{Permissions: []string{"online:view"}}
	r.Handle(http.MethodGet, "/online-user", view, func(c *gin.Context) {
		httpx.Error(c, &httpx.APIError{Code: http.StatusGone, Message: "Use GET /online-user/page instead"})
	})
	r.Handle(http.MethodGet, "/online-user/page", view, s.list)
	r.Handle(http.MethodDelete, "/online-user/:sessionId", api.Policy{Permissions: []string{"online:kickout"}}, s.kickout)
}

func (s *Service) list(c *gin.Context) {
	query, err := httpx.ParsePage(c.Request.URL.Query())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	result, err := s.List(c.Request.Context(), query)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, result)
}

func (s *Service) kickout(c *gin.Context) {
	raw := c.Param("sessionId")
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		httpx.Error(c, &httpx.APIError{Code: http.StatusBadRequest, Message: "Invalid session ID"})
		return
	}
	actor, _ := api.CurrentActor(c)
	if err := s.Kickout(c.Request.Context(), actor, id); err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, gin.H{"message": "User has been kicked out"})
}
