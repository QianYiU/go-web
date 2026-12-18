package migrations

import "embed"

// FS is the sole DDL source for both the migration command and sqlc.
//
//go:embed *.sql
var FS embed.FS
