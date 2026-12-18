package sysconfig

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) listHTTP(c *gin.Context) {
	rows, err := s.FindAll(c.Request.Context())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	result := make([]Response, 0, len(rows))
	for _, row := range rows {
		result = append(result, configResponse(row))
	}
	httpx.Success(c, http.StatusOK, result)
}

func (s *Service) byKeyHTTP(c *gin.Context) {
	row, err := s.FindByKey(c.Request.Context(), c.Param("key"))
	configResult(c, http.StatusOK, row, err)
}

func (s *Service) byIDHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	row, err := s.FindByID(c.Request.Context(), id)
	configResult(c, http.StatusOK, row, err)
}

func (s *Service) createHTTP(c *gin.Context) {
	input, ok := bindConfig(c)
	if !ok {
		return
	}
	actor, _ := api.CurrentActor(c)
	row, err := s.Create(c.Request.Context(), actor, CreateInput{
		Name: valueOrEmpty(input.Name), Key: valueOrEmpty(input.Key), Value: valueOrEmpty(input.Value),
		Type: input.Type, Desc: valueOrEmpty(input.Desc),
	})
	configResult(c, http.StatusCreated, row, err)
}

func (s *Service) updateHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	input, ok := bindConfig(c)
	if !ok {
		return
	}
	actor, _ := api.CurrentActor(c)
	row, err := s.Update(c.Request.Context(), actor, id, input)
	configResult(c, http.StatusOK, row, err)
}

func (s *Service) deleteHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	actor, _ := api.CurrentActor(c)
	if err := s.Delete(c.Request.Context(), actor, id); err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, nil)
}

func bindConfig(c *gin.Context) (UpdateInput, bool) {
	var obj adminform.Object
	var input UpdateInput
	if !httpx.BindJSON(c, &obj, false) {
		return input, false
	}
	for _, field := range []struct {
		key  string
		dest **string
	}{
		{"name", &input.Name}, {"key", &input.Key}, {"value", &input.Value},
		{"type", &input.Type}, {"desc", &input.Desc},
	} {
		value, err := obj.String(field.key)
		if err != nil {
			httpx.Fail(c, err)
			return UpdateInput{}, false
		}
		*field.dest = value
	}
	return input, true
}

func configResult(c *gin.Context, status int, row db.SysConfig, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, status, configResponse(row))
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
