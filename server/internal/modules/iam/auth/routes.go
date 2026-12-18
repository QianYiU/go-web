package auth

import (
	"net/http"

	"go-web/server/internal/api"
)

func (s *Service) Register(r *api.Routes) {
	public := api.Policy{Public: true}
	r.Handle(http.MethodPost, "/auth/register", public, s.register)
	r.Handle(http.MethodPost, "/auth/signup", public, s.register)
	r.Handle(http.MethodPost, "/auth/login", public, s.handleLogin)
	r.Handle(http.MethodPost, "/auth/refresh", public, s.handleRefresh)
	r.Handle(http.MethodGet, "/auth/me", api.Policy{}, s.getProfile)
	r.Handle(http.MethodPut, "/auth/me", api.Policy{}, s.updateProfile)
	r.Handle(http.MethodPut, "/auth/password", api.Policy{}, s.changePassword)
	r.Handle(http.MethodPost, "/auth/logout", public, s.handleLogout)
}
