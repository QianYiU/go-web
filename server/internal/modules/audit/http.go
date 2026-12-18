package audit

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/shared/httpx"
)

func (s *Service) listHTTP(kind Kind) gin.HandlerFunc {
	return func(c *gin.Context) {
		query, err := bindPage(c.Request.URL.Query())
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		actor, _ := api.CurrentActor(c)
		if kind == LoginLog {
			page, err := s.ListLogin(c.Request.Context(), actor, query)
			respond(c, page, err)
			return
		}
		page, err := s.ListOperation(c.Request.Context(), actor, query)
		respond(c, page, err)
	}
}

func (s *Service) cleanHTTP(kind Kind) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, _ := api.CurrentActor(c)
		result, err := s.Clean(c.Request.Context(), actor, kind)
		respond(c, result, err)
	}
}

func (s *Service) deleteHTTP(kind Kind) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := httpx.PathID(c, "id")
		if ok {
			actor, _ := api.CurrentActor(c)
			respond(c, nil, s.Delete(c.Request.Context(), actor, kind, id))
		}
	}
}

func respond(c *gin.Context, data any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.Success(c, http.StatusOK, data)
}

func bindPage(values url.Values) (PageQuery, error) {
	query := PageQuery{Page: 1, PageSize: 10, Keyword: values.Get("keyword")}
	for _, key := range []string{"page", "pageSize", "keyword", "orderBy", "order"} {
		if len(values[key]) > 1 {
			return PageQuery{}, validation(key, "Expected a single query value")
		}
	}
	if values.Has("order") {
		order := values.Get("order")
		if order != "asc" && order != "desc" {
			return PageQuery{}, validation("order", "Must be asc or desc")
		}
	}
	if values.Has("page") {
		page, err := numericQuery(values.Get("page"), "page", maxPage)
		if err != nil {
			return PageQuery{}, err
		}
		query.Page = page
	}
	if values.Has("pageSize") {
		size, err := numericQuery(values.Get("pageSize"), "pageSize", 100)
		if err != nil {
			return PageQuery{}, err
		}
		query.PageSize = int32(size)
	}
	return query, query.validate()
}

func numericQuery(value, field string, limit int64) (int64, error) {
	value = strings.TrimSpace(value)
	n, err := strconv.ParseFloat(value, 64)
	if len(value) > 2 && value[0] == '0' && strings.ContainsRune("xXbBoO", rune(value[1])) {
		var integer int64
		integer, err = strconv.ParseInt(value, 0, 64)
		n = float64(integer)
	}
	if err != nil || math.Trunc(n) != n || n < 1 || n > float64(limit) || strings.ContainsRune(value, '_') {
		return 0, validation(field, "Invalid positive integer")
	}
	return int64(n), nil
}
