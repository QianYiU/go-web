package role

import (
	"encoding/json"
	"strconv"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) getAccessHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	actor, _ := api.CurrentActor(c)
	data, err := s.GetAccess(c.Request.Context(), actor, id)
	adminform.Respond(c, 200, data, err)
}

func (s *Service) updateAccessHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	var body adminform.Object
	if !httpx.BindJSON(c, &body, false) {
		return
	}
	permissions, err := parseIDs(body, "permissionIds")
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	menus, err := parseIDs(body, "menuIds")
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	actor, _ := api.CurrentActor(c)
	data, err := s.UpdateAccess(c.Request.Context(), actor, id, Assignments{PermissionIDs: permissions, MenuIDs: menus})
	adminform.Respond(c, 200, data, err)
}

func parseIDs(body adminform.Object, key string) ([]int64, error) {
	raw, ok := body[key]
	if !ok {
		return nil, nil
	}
	var values []string
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return nil, adminform.Invalid(key, "Expected an array of string IDs")
	}
	ids := make([]int64, len(values))
	for i, value := range values {
		id, err := httpx.ParseID(value)
		if err != nil {
			return nil, adminform.Invalid(key+"."+strconv.Itoa(i), err.Error())
		}
		ids[i] = id
	}
	return ids, nil
}
