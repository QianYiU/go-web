package adminform

import (
	"errors"
	"math"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/shared/httpx"
)

// Fields contains the common columns of roles, permissions, departments and positions.
// Invalid pgtype values mean "not provided" for a partial update.
type Fields struct {
	Name, Code, Desc pgtype.Text
	Order, Status    pgtype.Int4
}

func (o Object) Fields(create bool, codeLimit int) (Fields, error) {
	var f Fields
	var err error
	if f.Name, err = o.Text("name", 100, create, false); err != nil {
		return f, err
	}
	if f.Code, err = o.Text("code", codeLimit, create, false); err != nil {
		return f, err
	}
	if f.Desc, err = o.Text("desc", 0, false, true); err != nil {
		return f, err
	}
	order, err := o.Int("order", math.MinInt32, math.MaxInt32)
	if err != nil {
		return f, err
	}
	status, err := o.Int("status", 0, 1)
	if err != nil {
		return f, err
	}
	f.Order = Number(order, create, 0)
	f.Status = Number(status, create, 1)
	return f, nil
}

func (o Object) Text(key string, limit int, required, ignoreEmpty bool) (pgtype.Text, error) {
	value, err := o.String(key)
	if err != nil {
		return pgtype.Text{}, err
	}
	if value == nil || (ignoreEmpty && *value == "") {
		if required {
			return pgtype.Text{}, Invalid(key, "Required")
		}
		return pgtype.Text{}, nil
	}
	if *value == "" || limit != 0 && httpx.Length(*value) > limit {
		return pgtype.Text{}, Invalid(key, "Invalid string length")
	}
	return pgtype.Text{String: *value, Valid: true}, nil
}

func Number(value *int32, create bool, fallback int32) pgtype.Int4 {
	if value == nil {
		return pgtype.Int4{Int32: fallback, Valid: create}
	}
	return pgtype.Int4{Int32: *value, Valid: true}
}

func (f Fields) Detail() map[string]any {
	m := make(map[string]any)
	if f.Name.Valid {
		m["name"] = f.Name.String
	}
	if f.Code.Valid {
		m["code"] = f.Code.String
	}
	if f.Order.Valid {
		m["order"] = f.Order.Int32
	}
	if f.Status.Valid {
		m["status"] = f.Status.Int32
	}
	if f.Desc.Valid {
		m["desc"] = f.Desc.String
	}
	return m
}

type Record struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Code      string  `json:"code"`
	Order     int32   `json:"order"`
	Status    int32   `json:"status"`
	Desc      *string `json:"desc"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

func Nullable(text pgtype.Text) *string {
	if !text.Valid || text.String == "" {
		return nil
	}
	return &text.String
}

func NewRecord(id int64, name, code string, order pgtype.Int4, status int32, desc pgtype.Text, created, updated pgtype.Timestamp) Record {
	return Record{
		ID: strconv.FormatInt(id, 10), Name: name, Code: code, Order: order.Int32, Status: status,
		Desc: Nullable(desc), CreatedAt: httpx.ISO(created.Time), UpdatedAt: httpx.ISO(updated.Time),
	}
}

func Missing(err error, resource string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &httpx.APIError{Code: 404, Message: resource + " not found"}
	}
	return err
}
