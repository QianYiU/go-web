package sysconfig

import (
	"net/http"

	"go-web/server/internal/api"
)

func (s *Service) Register(routes *api.Routes) {
	read := api.Policy{Permissions: []string{"config:view"}}
	write := api.Policy{Permissions: []string{"config:update"}}
	routes.Handle(http.MethodGet, "/sys-config", read, s.listHTTP)
	routes.Handle(http.MethodGet, "/sys-config/key/:key", read, s.byKeyHTTP)
	routes.Handle(http.MethodGet, "/sys-config/:id", read, s.byIDHTTP)
	routes.Handle(http.MethodPost, "/sys-config", write, s.createHTTP)
	routes.Handle(http.MethodPut, "/sys-config/:id", write, s.updateHTTP)
	routes.Handle(http.MethodDelete, "/sys-config/:id", write, s.deleteHTTP)
}
