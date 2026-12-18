package audit

import (
	"net/http"

	"go-web/server/internal/api"
)

func (s *Service) Register(routes *api.Routes) {
	for _, kind := range []Kind{LoginLog, OperationLog} {
		path := "/" + string(kind)
		view := api.Policy{Permissions: []string{string(kind) + ":view"}}
		write := api.Policy{Permissions: []string{kind.deletePermission()}}
		routes.Handle(http.MethodGet, path, view, s.listHTTP(kind))
		routes.Handle(http.MethodDelete, path+"/clean", write, s.cleanHTTP(kind))
		routes.Handle(http.MethodDelete, path+"/:id", write, s.deleteHTTP(kind))
	}
}
