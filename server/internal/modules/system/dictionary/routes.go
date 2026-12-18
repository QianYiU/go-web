package dictionary

import (
	"net/http"

	"go-web/server/internal/api"
)

func (s *Service) Register(routes *api.Routes) {
	view := api.Policy{Permissions: []string{"dict:view"}}
	create := api.Policy{Permissions: []string{"dict:create"}}
	update := api.Policy{Permissions: []string{"dict:update"}}
	deletePolicy := api.Policy{Permissions: []string{"dict:delete"}}
	routes.Handle(http.MethodGet, "/dictionary/type", view, s.typesHTTP)
	routes.Handle(http.MethodGet, "/dictionary/type/:id", view, s.typeHTTP)
	routes.Handle(http.MethodGet, "/dictionary/code/:code", view, s.byCodeHTTP)
	routes.Handle(http.MethodGet, "/dictionary/item/type/:typeId", view, s.itemsHTTP)
	routes.Handle(http.MethodPost, "/dictionary/type", create, s.createTypeHTTP)
	routes.Handle(http.MethodPost, "/dictionary/item", create, s.createItemHTTP)
	routes.Handle(http.MethodPut, "/dictionary/type/:id", update, s.updateTypeHTTP)
	routes.Handle(http.MethodPut, "/dictionary/item/:id", update, s.updateItemHTTP)
	routes.Handle(http.MethodDelete, "/dictionary/type/:id", deletePolicy, s.deleteTypeHTTP)
	routes.Handle(http.MethodDelete, "/dictionary/item/:id", deletePolicy, s.deleteItemHTTP)
}
