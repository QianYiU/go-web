package sysconfig

import (
	"strconv"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

type CreateInput struct {
	Name  string  `json:"name"`
	Key   string  `json:"key"`
	Value string  `json:"value"`
	Type  *string `json:"type"`
	Desc  string  `json:"desc"`
}

type UpdateInput struct {
	Name  *string `json:"name"`
	Key   *string `json:"key"`
	Value *string `json:"value"`
	Type  *string `json:"type"`
	Desc  *string `json:"desc"`
}

type Response struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Key            string  `json:"key"`
	Value          string  `json:"value"`
	Type           string  `json:"type"`
	IsBuiltIn      bool    `json:"isBuiltIn"`
	ReadOnly       bool    `json:"readOnly"`
	ReadOnlyReason *string `json:"readOnlyReason"`
	Desc           *string `json:"desc"`
	CreatedAt      string  `json:"createdAt"`
	UpdatedAt      string  `json:"updatedAt"`
}

func configResponse(row db.SysConfig) Response {
	result := Response{
		ID: strconv.FormatInt(row.ID, 10), Name: row.Name, Key: row.Key, Value: row.Value,
		Type: row.Type, IsBuiltIn: row.IsBuiltIn,
		CreatedAt: httpx.ISO(row.CreatedAt.Time), UpdatedAt: httpx.ISO(row.UpdatedAt.Time),
	}
	if reason := ReadOnlyReason(row.Key); reason != "" {
		result.ReadOnly, result.ReadOnlyReason = true, &reason
	}
	if row.Desc.Valid && row.Desc.String != "" {
		result.Desc = &row.Desc.String
	}
	return result
}
