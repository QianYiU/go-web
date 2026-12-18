-- name: DictionaryTypes :many
SELECT * FROM dict_types ORDER BY id;

-- name: DictionaryTypeByID :one
SELECT * FROM dict_types WHERE id = $1;

-- name: DictionaryTypeByCode :one
SELECT * FROM dict_types WHERE code = $1;

-- name: DictionaryCreateType :one
INSERT INTO dict_types (id, name, code, status, "desc") VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: DictionaryUpdateType :one
UPDATE dict_types SET
  name = coalesce(sqlc.narg(name)::varchar, name),
  code = coalesce(sqlc.narg(code)::varchar, code),
  status = coalesce(sqlc.narg(status)::integer, status),
  "desc" = coalesce(sqlc.narg(description)::text, "desc"),
  updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id) RETURNING *;

-- name: DictionaryDeleteType :execrows
DELETE FROM dict_types WHERE id = $1;

-- name: DictionaryItems :many
SELECT * FROM dict_items WHERE dict_type_id = $1 ORDER BY "order", created_at, id;

-- name: DictionaryCreateItem :one
INSERT INTO dict_items (id, dict_type_id, label, value, "order", status, css_class, tag_type, "desc")
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: DictionaryUpdateItem :one
UPDATE dict_items SET
  dict_type_id = coalesce(sqlc.narg(dict_type_id)::bigint, dict_type_id),
  label = coalesce(sqlc.narg(label)::varchar, label),
  value = coalesce(sqlc.narg(value)::varchar, value),
  "order" = coalesce(sqlc.narg(item_order)::integer, "order"),
  status = coalesce(sqlc.narg(status)::integer, status),
  css_class = coalesce(sqlc.narg(css_class)::varchar, css_class),
  tag_type = coalesce(sqlc.narg(tag_type)::varchar, tag_type),
  "desc" = coalesce(sqlc.narg(description)::text, "desc"),
  updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id) RETURNING *;

-- name: DictionaryDeleteItem :execrows
DELETE FROM dict_items WHERE id = $1;
