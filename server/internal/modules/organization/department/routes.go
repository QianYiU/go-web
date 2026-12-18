package department

import (
	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/adminform"
)

func (s *Service) Register(r *api.Routes) {
	r.Handle("GET", "/department/list", adminform.Require("dept:view"), func(c *gin.Context) {
		rows, err := s.Flat(c.Request.Context())
		adminform.Respond(c, 200, rows, err)
	})
	adminform.Register(r, "/department", "dept", s)
}
