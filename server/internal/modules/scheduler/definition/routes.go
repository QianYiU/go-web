package definition

import (
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(routes *api.Routes) {
	const path = "/scheduled-task"
	policy := func(action string) api.Policy { return api.Policy{Permissions: []string{"scheduled-task:" + action}} }
	routes.Handle(http.MethodGet, path+"/handlers", policy("view"), func(c *gin.Context) {
		httpx.Success(c, http.StatusOK, core.Handlers())
	})
	routes.Handle(http.MethodPost, path+"/preview", policy("view"), previewHTTP)
	routes.Handle(http.MethodGet, path, policy("view"), s.listHTTP)
	routes.Handle(http.MethodGet, path+"/:id", policy("view"), s.findHTTP)
	routes.Handle(http.MethodPost, path, policy("create"), s.createHTTP)
	routes.Handle(http.MethodPut, path+"/:id", policy("update"), s.updateHTTP)
	routes.Handle(http.MethodPut, path+"/:id/status", policy("update"), s.statusHTTP)
	routes.Handle(http.MethodPost, path+"/:id/run", policy("run"), s.runHTTP)
	routes.Handle(http.MethodDelete, path+"/:id", policy("delete"), s.deleteHTTP)
}

func previewHTTP(c *gin.Context) {
	var o adminform.Object
	if !httpx.BindJSON(c, &o, false) {
		return
	}
	expression, zone, err := scheduleFields(o, true)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	data, err := Preview(*expression, *zone, time.Now())
	respond(c, http.StatusCreated, gin.H{"nextRuns": data}, err)
}

func Preview(expression, zone string, from time.Time) ([]string, error) {
	schedule, err := core.ParseSchedule(expression, zone)
	if err != nil {
		return nil, invalidDefinition(err)
	}
	runs, err := schedule.Preview(from)
	if err != nil {
		return nil, invalidDefinition(err)
	}
	result := make([]string, len(runs))
	for i, at := range runs {
		result[i] = httpx.ISO(at)
	}
	return result, nil
}

func (s *Service) listHTTP(c *gin.Context) {
	query, err := queryFrom(c.Request.URL.Query())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	data, err := s.List(c.Request.Context(), query)
	respond(c, http.StatusOK, data, err)
}

func (s *Service) findHTTP(c *gin.Context) {
	if id, ok := httpx.PathID(c, "id"); ok {
		data, err := s.Find(c.Request.Context(), id)
		respond(c, http.StatusOK, data, err)
	}
}

func (s *Service) createHTTP(c *gin.Context) {
	input, ok := bindPatch(c, true, false)
	if ok {
		actor, _ := api.CurrentActor(c)
		data, err := s.Create(c.Request.Context(), actor, input)
		respond(c, http.StatusCreated, data, err)
	}
}

func (s *Service) updateHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	if input, ok := bindPatch(c, false, false); ok {
		actor, _ := api.CurrentActor(c)
		data, err := s.Update(c.Request.Context(), actor, id, input)
		respond(c, http.StatusOK, data, err)
	}
}

func (s *Service) statusHTTP(c *gin.Context) {
	id, ok := httpx.PathID(c, "id")
	if !ok {
		return
	}
	if input, ok := bindPatch(c, false, true); ok {
		actor, _ := api.CurrentActor(c)
		data, err := s.SetStatus(c.Request.Context(), actor, id, *input.Status, input.ExpectedVersion)
		respond(c, http.StatusOK, data, err)
	}
}

func (s *Service) runHTTP(c *gin.Context) {
	if id, ok := httpx.PathID(c, "id"); ok {
		actor, _ := api.CurrentActor(c)
		keys := c.Request.Header.Values("Idempotency-Key")
		if len(keys) != 1 {
			httpx.Fail(c, adminform.Invalid("Idempotency-Key", "Expected one UUID"))
			return
		}
		data, err := s.Trigger(c.Request.Context(), actor, id, keys[0])
		respond(c, http.StatusAccepted, data, err)
	}
}

func (s *Service) deleteHTTP(c *gin.Context) {
	if id, ok := httpx.PathID(c, "id"); ok {
		version, err := queryInt(c.Request.URL.Query(), "expectedVersion", 1, math.MaxInt32)
		if err != nil || version == nil {
			httpx.Fail(c, adminform.Invalid("expectedVersion", "Expected a positive integer"))
			return
		}
		actor, _ := api.CurrentActor(c)
		respond(c, http.StatusOK, nil, s.Delete(c.Request.Context(), actor, id, *version))
	}
}

func respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, status, data)
}

func queryFrom(values url.Values) (Query, error) {
	page, err := httpx.ParsePage(values)
	if err != nil {
		return Query{}, err
	}
	if order := values["order"]; len(order) != 0 && (len(order) != 1 || order[0] != "asc" && order[0] != "desc") {
		return Query{}, adminform.Invalid("order", "Invalid sort order")
	}
	q := Query{PageRequest: page, Keyword: values.Get("keyword"), HandlerKey: values.Get("handlerKey")}
	if strings.ContainsRune(q.Keyword, 0) {
		return Query{}, adminform.Invalid("keyword", "Invalid string")
	}
	if strings.ContainsRune(q.HandlerKey, 0) || httpx.Length(q.HandlerKey) > 100 || len(values["handlerKey"]) > 1 {
		return Query{}, adminform.Invalid("handlerKey", "Invalid handler key")
	}
	status, err := queryInt(values, "status", 0, 1)
	q.Status = adminform.Number(status, false, 0)
	return q, err
}

func queryInt(values url.Values, field string, min, max int32) (*int32, error) {
	items, ok := values[field]
	if !ok {
		return nil, nil
	}
	if len(items) != 1 {
		return nil, adminform.Invalid(field, "Expected a single integer")
	}
	raw, _ := json.Marshal(items[0])
	return (adminform.Object{field: raw}).Int(field, min, max)
}
