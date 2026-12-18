package audit

import (
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

type Kind string

const (
	LoginLog     Kind = "login-log"
	OperationLog Kind = "operation-log"
)

func (k Kind) valid() bool { return k == LoginLog || k == OperationLog }

func (k Kind) deletePermission() string { return string(k) + ":delete" }

type PageQuery struct {
	Page     int64
	PageSize int32
	Keyword  string
}

type Page[T any] struct {
	List       []T   `json:"list"`
	Total      int64 `json:"total"`
	Page       int64 `json:"page"`
	PageSize   int32 `json:"pageSize"`
	TotalPages int64 `json:"totalPages"`
}

type LoginResponse struct {
	ID             string   `json:"id"`
	AllowedActions []string `json:"allowedActions"`
	UserID         *string  `json:"userId"`
	Username       string   `json:"username"`
	IP             *string  `json:"ip"`
	UserAgent      *string  `json:"userAgent"`
	Browser        *string  `json:"browser"`
	OS             *string  `json:"os"`
	Location       *string  `json:"location"`
	LoginType      int32    `json:"loginType"`
	Status         int32    `json:"status"`
	Message        *string  `json:"message"`
	CreatedAt      string   `json:"createdAt"`
}

type OperationResponse struct {
	ID             string   `json:"id"`
	Category       string   `json:"category"`
	AllowedActions []string `json:"allowedActions"`
	UserID         *string  `json:"userId"`
	Username       *string  `json:"username"`
	Module         string   `json:"module"`
	Action         string   `json:"action"`
	Method         string   `json:"method"`
	URL            string   `json:"url"`
	IP             *string  `json:"ip"`
	UserAgent      *string  `json:"userAgent"`
	Params         *string  `json:"params"`
	Result         *string  `json:"result"`
	Status         int32    `json:"status"`
	ErrorMsg       *string  `json:"errorMsg"`
	Duration       *int32   `json:"duration"`
	CreatedAt      string   `json:"createdAt"`
}

func loginResponse(row db.LoginLog, actions []string) LoginResponse {
	return LoginResponse{
		ID: strconv.FormatInt(row.ID, 10), AllowedActions: actions, UserID: nullableID(row.UserID), Username: row.Username,
		IP: nullableText(row.Ip), UserAgent: nullableText(row.UserAgent), Browser: nullableText(row.Browser),
		OS: nullableText(row.Os), Location: nullableText(row.Location), LoginType: row.LoginType,
		Status: row.Status, Message: nullableText(row.Message), CreatedAt: httpx.ISO(row.CreatedAt.Time),
	}
}

func operationResponse(row db.OperationLog, actions []string) OperationResponse {
	response := OperationResponse{
		ID: strconv.FormatInt(row.ID, 10), Category: row.Category, AllowedActions: actions, UserID: nullableID(row.UserID),
		Username: nullableText(row.Username), Module: row.Module, Action: row.Action, Method: row.Method, URL: row.Url,
		IP: nullableText(row.Ip), UserAgent: nullableText(row.UserAgent), Params: nullableText(row.Params),
		Result: nullableText(row.Result), Status: row.Status, ErrorMsg: nullableText(row.ErrorMsg), CreatedAt: httpx.ISO(row.CreatedAt.Time),
	}
	if row.Duration.Valid {
		response.Duration = &row.Duration.Int32
	}
	return response
}

func nullableID(id pgtype.Int8) *string {
	if !id.Valid {
		return nil
	}
	encoded := strconv.FormatInt(id.Int64, 10)
	return &encoded
}

func nullableText(text pgtype.Text) *string {
	if !text.Valid {
		return nil
	}
	return &text.String
}

type CleanResponse struct {
	Message       string `json:"message"`
	DeletedCount  int64  `json:"deletedCount"`
	RetentionDays int    `json:"retentionDays"`
	Cutoff        string `json:"cutoff"`
	HasMore       bool   `json:"hasMore"`
}
