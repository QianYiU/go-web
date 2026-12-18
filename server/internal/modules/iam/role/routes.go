package role

import (
	"go-web/server/internal/api"
	"go-web/server/internal/shared/adminform"
)

func (s *Service) Register(r *api.Routes) {
	adminform.Register(r, "/role", "role", s)
	r.Handle("GET", "/role/:id/access", adminform.Require("role:view"), s.getAccessHTTP)
	r.Handle("PUT", "/role/:id/access", adminform.Require("role:assign-access"), s.updateAccessHTTP)
}
