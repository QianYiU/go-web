package dictionary

import (
	"math"
	"net/http"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) typesHTTP(c *gin.Context) {
	rows, err := s.Types(c.Request.Context())
	respond(c, http.StatusOK, listResponse(rows, typeResponse), err)
}

func (s *Service) typeHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	row, err := s.TypeByID(c.Request.Context(), id)
	respond(c, http.StatusOK, typeResponse(row), err)
}

func (s *Service) byCodeHTTP(c *gin.Context) {
	typ, items, err := s.TypeWithItems(c.Request.Context(), c.Param("code"))
	response := typeResponse(typ)
	list := listResponse(items, itemResponse)
	response.Items = &list
	respond(c, http.StatusOK, response, err)
}

func (s *Service) itemsHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "typeId")
	if !ok {
		return
	}
	rows, err := s.Items(c.Request.Context(), id)
	respond(c, http.StatusOK, listResponse(rows, itemResponse), err)
}

func (s *Service) createTypeHTTP(c *gin.Context) {
	input, ok := bindType(c)
	if !ok {
		return
	}
	row, err := s.CreateType(c.Request.Context(), input)
	respond(c, http.StatusCreated, typeResponse(row), err)
}

func (s *Service) createItemHTTP(c *gin.Context) {
	input, ok := bindItem(c)
	if !ok {
		return
	}
	row, err := s.CreateItem(c.Request.Context(), input)
	respond(c, http.StatusCreated, itemResponse(row), err)
}

func (s *Service) updateTypeHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	input, ok := bindType(c)
	if !ok {
		return
	}
	row, err := s.UpdateType(c.Request.Context(), id, input)
	respond(c, http.StatusOK, typeResponse(row), err)
}

func (s *Service) updateItemHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	input, ok := bindItem(c)
	if !ok {
		return
	}
	row, err := s.UpdateItem(c.Request.Context(), id, input)
	respond(c, http.StatusOK, itemResponse(row), err)
}

func (s *Service) deleteTypeHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if ok {
		respond(c, http.StatusOK, nil, s.DeleteType(c.Request.Context(), id))
	}
}

func (s *Service) deleteItemHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if ok {
		respond(c, http.StatusOK, nil, s.DeleteItem(c.Request.Context(), id))
	}
}

func bindType(c *gin.Context) (TypeInput, bool) {
	var obj adminform.Object
	var input TypeInput
	if !httpx.BindJSON(c, &obj, false) || !bindStrings(c, obj, map[string]**string{
		"name": &input.Name, "code": &input.Code, "desc": &input.Desc,
	}) {
		return input, false
	}
	var err error
	input.Status, err = obj.Int("status", 0, 1)
	if err != nil {
		httpx.Fail(c, err)
	}
	return input, err == nil
}

func bindItem(c *gin.Context) (ItemInput, bool) {
	var obj adminform.Object
	var input ItemInput
	if !httpx.BindJSON(c, &obj, false) || !bindStrings(c, obj, map[string]**string{
		"label": &input.Label, "value": &input.Value, "cssClass": &input.CSSClass, "tagType": &input.TagType, "desc": &input.Desc,
	}) {
		return input, false
	}
	var err error
	input.DictTypeID, err = obj.ID("dictTypeId")
	if err == nil {
		input.Status, err = obj.Int("status", 0, 1)
	}
	if err == nil {
		input.Order, err = obj.Int("order", math.MinInt32, math.MaxInt32)
	}
	if err != nil {
		httpx.Fail(c, err)
	}
	return input, err == nil
}

func bindStrings(c *gin.Context, obj adminform.Object, fields map[string]**string) bool {
	for key, dest := range fields {
		str, err := obj.String(key)
		if err != nil {
			httpx.Fail(c, err)
			return false
		}
		*dest = str
	}
	return true
}

func respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, status, data)
}
