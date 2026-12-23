package httpx

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type PageRequest struct {
	page int64
	size int32
}

type Page[T any] struct {
	List       []T   `json:"list"`
	Total      int64 `json:"total"`
	Page       int64 `json:"page"`
	PageSize   int32 `json:"pageSize"`
	TotalPages int64 `json:"totalPages"`
}

func ParsePage(values url.Values) (PageRequest, error) {
	const maxPage = 9_007_199_254_740_991
	page, err := pageNumber(values, "page", 1, maxPage)
	if err != nil {
		return PageRequest{}, err
	}
	size, err := pageNumber(values, "pageSize", 10, 100)
	return PageRequest{page: page, size: int32(size)}, err
}

func pageNumber(values url.Values, key string, fallback, maximum int64) (int64, error) {
	items, present := values[key]
	if !present {
		return fallback, nil
	}
	if len(items) == 1 {
		value := strings.TrimSpace(items[0])
		n, err := strconv.ParseFloat(value, 64)
		if len(value) > 2 && value[0] == '0' && strings.ContainsRune("xXbBoO", rune(value[1])) {
			var integer int64
			integer, err = strconv.ParseInt(value, 0, 64)
			n = float64(integer)
		}
		if err == nil && !strings.ContainsRune(value, '_') && math.Trunc(n) == n && n >= 1 && n <= float64(maximum) {
			return int64(n), nil
		}
	}
	return 0, &APIError{Code: http.StatusBadRequest, Message: "Validation failed",
		Errors: []FieldError{{Field: key, Message: "Expected a single positive integer in the allowed range"}}}
}

func (p PageRequest) Offset() int64 { return (p.number() - 1) * int64(p.Limit()) }

func (p PageRequest) Limit() int32 {
	if p.size == 0 {
		return 10
	}
	return p.size
}

func (p PageRequest) number() int64 {
	if p.page == 0 {
		return 1
	}
	return p.page
}

func NewPage[T any](query PageRequest, total int64, rows []T) Page[T] {
	size := int64(query.Limit())
	pages := total / size
	if total%size != 0 {
		pages++
	}
	return Page[T]{List: rows, Total: total, Page: query.number(), PageSize: query.Limit(), TotalPages: pages}
}
