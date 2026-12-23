package run

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) Register(routes *api.Routes) {
	view := api.Policy{Permissions: []string{"scheduled-task-run:view"}}
	remove := api.Policy{Permissions: []string{"scheduled-task-run:delete"}}
	routes.Handle(http.MethodGet, "/scheduled-task-run", view, s.listHTTP)
	routes.Handle(http.MethodGet, "/scheduled-task-run/:id", view, s.findHTTP)
	routes.Handle(http.MethodDelete, "/scheduled-task-run/clean", remove, s.cleanHTTP)
	routes.Handle(http.MethodDelete, "/scheduled-task-run/:id", remove, s.deleteHTTP)
}

func queryFrom(values url.Values) (Query, error) {
	page, err := httpx.ParsePage(values)
	if err != nil {
		return Query{}, err
	}
	q := Query{PageRequest: page, Keyword: values.Get("keyword"), Status: values.Get("status"), TriggerType: values.Get("triggerType")}
	if strings.ContainsRune(q.Keyword, 0) {
		return Query{}, adminform.Invalid("keyword", "Invalid string")
	}
	if status := values["status"]; len(status) != 0 &&
		(len(status) != 1 || !terminal(q.Status) && q.Status != "QUEUED" && q.Status != "RUNNING") {
		return Query{}, adminform.Invalid("status", "Invalid run status")
	}
	if trigger := values["triggerType"]; len(trigger) != 0 &&
		(len(trigger) != 1 || q.TriggerType != string(core.Manual) && q.TriggerType != string(core.Scheduled) && q.TriggerType != string(core.Recovery)) {
		return Query{}, adminform.Invalid("triggerType", "Invalid trigger type")
	}
	if taskID := values["taskId"]; len(taskID) != 0 {
		id, err := httpx.ParseID(taskID[0])
		if len(taskID) != 1 || err != nil {
			return Query{}, adminform.Invalid("taskId", "Invalid task ID")
		}
		q.TaskID = pgtype.Int8{Int64: id, Valid: true}
	}
	if q.StartedFrom, err = dateQuery(values, "startedFrom"); err != nil {
		return Query{}, err
	}
	if q.StartedTo, err = dateQuery(values, "startedTo"); err != nil {
		return Query{}, err
	}
	if order := values["order"]; len(order) != 0 && (len(order) != 1 || order[0] != "asc" && order[0] != "desc") {
		return Query{}, adminform.Invalid("order", "Invalid sort order")
	}
	return q, nil
}

func dateQuery(values url.Values, key string) (pgtype.Timestamptz, error) {
	items, ok := values[key]
	if !ok {
		return pgtype.Timestamptz{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, items[0])
	if len(items) != 1 || err != nil || !strings.HasSuffix(items[0], "Z") || strings.Contains(items[0], ",") || t.Year() == 0 {
		return pgtype.Timestamptz{}, adminform.Invalid(key, "Expected an ISO datetime in UTC")
	}
	return timestamp(t), nil
}

func (s *Service) listHTTP(c *gin.Context) {
	query, err := queryFrom(c.Request.URL.Query())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	data, err := s.List(c.Request.Context(), query)
	respond(c, data, err)
}

func (s *Service) findHTTP(c *gin.Context) {
	if id, ok := httpx.PathID(c, "id"); ok {
		data, err := s.Find(c.Request.Context(), id)
		respond(c, data, err)
	}
}

func (s *Service) cleanHTTP(c *gin.Context) {
	data, err := s.Clean(c.Request.Context())
	respond(c, data, err)
}

func (s *Service) deleteHTTP(c *gin.Context) {
	if id, ok := httpx.PathID(c, "id"); ok {
		respond(c, nil, s.Delete(c.Request.Context(), id))
	}
}

func respond(c *gin.Context, data any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, data)
}
