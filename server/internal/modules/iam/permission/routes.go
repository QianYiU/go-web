package permission

import (
	"go-web/server/internal/api"
	"go-web/server/internal/shared/adminform"
)

func (s *Service) Register(r *api.Routes) { adminform.Register(r, "/permission", "permission", s) }
