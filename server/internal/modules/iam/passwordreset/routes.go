package passwordreset

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(r *api.Routes) {
	r.Handle(http.MethodPost, "/auth/password-reset/code", api.Policy{Public: true, PerMinute: 10}, s.requestCode)
	r.Handle(http.MethodPost, "/auth/password-reset", api.Policy{Public: true, PerMinute: 30}, s.reset)
}

func (s *Service) requestCode(c *gin.Context) {
	var body struct {
		Email string `json:"email"`
	}
	if !httpx.BindJSON(c, &body, true) {
		return
	}
	if err := s.RequestCode(c.Request.Context(), body.Email); err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, nil)
}

func (s *Service) reset(c *gin.Context) {
	var body struct {
		Email            string `json:"email"`
		VerificationCode string `json:"verificationCode"`
		Password         string `json:"password"`
	}
	if !httpx.BindJSON(c, &body, true) {
		return
	}
	if err := s.Reset(c.Request.Context(), body.Email, body.VerificationCode, body.Password); err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, nil)
}
