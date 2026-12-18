package home

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/httpx"
)

func Register(routes *api.Routes) {
	routes.Handle(http.MethodGet, "", api.Policy{}, func(c *gin.Context) {
		httpx.Success(c, http.StatusOK, "Hello World!")
	})
}
