package dictionary

import (
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

type TypeInput struct {
	Name, Code, Desc *string
	Status           *int32
}

type ItemInput struct {
	DictTypeID                            *int64
	Label, Value, CSSClass, TagType, Desc *string
	Order, Status                         *int32
}

type TypeResponse struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Code      string          `json:"code"`
	Status    int32           `json:"status"`
	Desc      *string         `json:"desc"`
	CreatedAt string          `json:"createdAt"`
	UpdatedAt string          `json:"updatedAt"`
	Items     *[]ItemResponse `json:"items,omitempty"`
}

type ItemResponse struct {
	ID         string  `json:"id"`
	DictTypeID string  `json:"dictTypeId"`
	Label      string  `json:"label"`
	Value      string  `json:"value"`
	Order      int32   `json:"order"`
	Status     int32   `json:"status"`
	CSSClass   *string `json:"cssClass"`
	TagType    *string `json:"tagType"`
	Desc       *string `json:"desc"`
	CreatedAt  string  `json:"createdAt"`
	UpdatedAt  string  `json:"updatedAt"`
}

func typeResponse(row db.DictType) TypeResponse {
	return TypeResponse{
		ID: strconv.FormatInt(row.ID, 10), Name: row.Name, Code: row.Code, Status: row.Status, Desc: nullable(row.Desc),
		CreatedAt: httpx.ISO(row.CreatedAt.Time), UpdatedAt: httpx.ISO(row.UpdatedAt.Time),
	}
}

func itemResponse(row db.DictItem) ItemResponse {
	return ItemResponse{
		ID: strconv.FormatInt(row.ID, 10), DictTypeID: strconv.FormatInt(row.DictTypeID, 10), Label: row.Label,
		Value: row.Value, Order: row.Order.Int32, Status: row.Status,
		CSSClass: nullable(row.CssClass), TagType: nullable(row.TagType), Desc: nullable(row.Desc),
		CreatedAt: httpx.ISO(row.CreatedAt.Time), UpdatedAt: httpx.ISO(row.UpdatedAt.Time),
	}
}

func nullable(value pgtype.Text) *string {
	if value.Valid {
		return &value.String
	}
	return nil
}

func listResponse[T, R any](rows []T, mapRow func(T) R) []R {
	result := make([]R, 0, len(rows))
	for _, row := range rows {
		result = append(result, mapRow(row))
	}
	return result
}
