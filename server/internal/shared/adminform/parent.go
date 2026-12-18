package adminform

import (
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/shared/httpx"
)

func Parent(id *int64) pgtype.Int8 {
	if id == nil || *id == 0 {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *id, Valid: true}
}

func ParentString(id pgtype.Int8) *string {
	if !id.Valid {
		return nil
	}
	value := strconv.FormatInt(id.Int64, 10)
	return &value
}

// CheckPath verifies the bounded ancestor query while the caller holds the
// policy lock. The CTE returns each ancestor at most once, in no assumed order.
func CheckPath(resource string, id, parent int64, parents map[int64]int64) error {
	name := strings.ToLower(resource)
	if id == parent {
		return &httpx.APIError{Code: 400, Message: "A " + name + " cannot be its own parent"}
	}
	for cursor, steps := parent, 0; cursor != 0; steps++ {
		if cursor == id {
			return &httpx.APIError{Code: 400, Message: "A " + name + " cannot be moved under its descendant"}
		}
		next, ok := parents[cursor]
		if !ok {
			if steps == 0 {
				return &httpx.APIError{Code: 400, Message: "Parent " + name + " does not exist"}
			}
			return &httpx.APIError{Code: 400, Message: resource + " hierarchy has an invalid parent"}
		}
		if steps >= len(parents) {
			return &httpx.APIError{Code: 400, Message: resource + " hierarchy is cyclic"}
		}
		cursor = next
	}
	return nil
}
