package notice

import (
	"net/url"
	"strings"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func parse(body adminform.Object, create bool) (db.NoticeUpdateParams, error) {
	var p db.NoticeUpdateParams
	var err error
	if p.Title, err = body.Text("title", 200, create, false); err != nil {
		return p, err
	}
	if p.Content, err = body.Text("content", 0, create, false); err != nil {
		return p, err
	}
	typ, err := body.Int("type", 1, 2)
	if err != nil {
		return p, err
	}
	status, err := body.Int("status", 0, 1)
	if err != nil {
		return p, err
	}
	p.Type = adminform.Number(typ, create, 1)
	p.Status = adminform.Number(status, create, 1)
	return p, nil
}

func bindPage(values url.Values) (httpx.PageRequest, string, error) {
	for _, key := range []string{"keyword", "orderBy", "order"} {
		if len(values[key]) > 1 {
			return httpx.PageRequest{}, "", adminform.Invalid(key, "Expected a single query value")
		}
	}
	keyword := values.Get("keyword")
	if strings.ContainsRune(keyword, 0) {
		return httpx.PageRequest{}, "", adminform.Invalid("keyword", "Invalid text")
	}
	if values.Has("order") && values.Get("order") != "asc" && values.Get("order") != "desc" {
		return httpx.PageRequest{}, "", adminform.Invalid("order", "Must be asc or desc")
	}
	query, err := httpx.ParsePage(values)
	return query, keyword, err
}
