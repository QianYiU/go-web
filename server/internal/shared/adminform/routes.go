package adminform

import (
	"context"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

// Resource describes the five standard administrative endpoints. Extra routes
// such as role access and the flat department list stay in their own packages.
type Resource[T any] interface {
	List(context.Context, security.Actor) ([]T, error)
	Get(context.Context, security.Actor, int64) (T, error)
	Create(context.Context, security.Actor, Object) (T, error)
	Update(context.Context, security.Actor, int64, Object) (T, error)
	Delete(context.Context, security.Actor, int64) error
}

func Respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, status, data)
}

func Require(permission string) api.Policy { return api.Policy{Permissions: []string{permission}} }

func Register[T any](r *api.Routes, path, prefix string, service Resource[T]) {
	r.Handle("GET", path, Require(prefix+":view"), func(c *gin.Context) {
		actor, _ := api.CurrentActor(c)
		rows, err := service.List(c.Request.Context(), actor)
		Respond(c, 200, rows, err)
	})
	r.Handle("GET", path+"/:id", Require(prefix+":view"), func(c *gin.Context) {
		id, ok := httpx.PathID(c, "id")
		if !ok {
			return
		}
		actor, _ := api.CurrentActor(c)
		row, err := service.Get(c.Request.Context(), actor, id)
		Respond(c, 200, row, err)
	})
	r.Handle("POST", path, Require(prefix+":create"), func(c *gin.Context) {
		var body Object
		if !httpx.BindJSON(c, &body, false) {
			return
		}
		actor, _ := api.CurrentActor(c)
		row, err := service.Create(c.Request.Context(), actor, body)
		Respond(c, 201, row, err)
	})
	r.Handle("PUT", path+"/:id", Require(prefix+":update"), func(c *gin.Context) {
		id, ok := httpx.PathID(c, "id")
		if !ok {
			return
		}
		var body Object
		if !httpx.BindJSON(c, &body, false) {
			return
		}
		actor, _ := api.CurrentActor(c)
		row, err := service.Update(c.Request.Context(), actor, id, body)
		Respond(c, 200, row, err)
	})
	r.Handle("DELETE", path+"/:id", Require(prefix+":delete"), func(c *gin.Context) {
		id, ok := httpx.PathID(c, "id")
		if !ok {
			return
		}
		actor, _ := api.CurrentActor(c)
		err := service.Delete(c.Request.Context(), actor, id)
		Respond(c, 200, nil, err)
	})
}
