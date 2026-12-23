-- name: FilesCreate :one
INSERT INTO files(id, original_name, file_name, file_hash, mime_type, size, path, url, upload_by, upload_id, hash_verified_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, clock_timestamp())
RETURNING *;

-- name: FilesVerified :many
SELECT * FROM files WHERE upload_by=$1 AND file_hash=$2 AND size=$3
AND hash_verified_at IS NOT NULL AND deleted_at IS NULL ORDER BY id DESC;

-- name: FilesByName :one
SELECT * FROM files WHERE file_name=$1 AND deleted_at IS NULL
AND (sqlc.arg(manage_all)::boolean OR upload_by=sqlc.arg(owner_id)::bigint);

-- name: FilesByUpload :one
SELECT * FROM files WHERE upload_id=$1 AND deleted_at IS NULL;

-- name: FilesCount :one
SELECT count(*) FROM files WHERE deleted_at IS NULL
AND (sqlc.arg(manage_all)::boolean OR upload_by=sqlc.arg(owner_id)::bigint);

-- name: FilesList :many
SELECT * FROM files WHERE deleted_at IS NULL
AND (sqlc.arg(manage_all)::boolean OR upload_by=sqlc.arg(owner_id)::bigint)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: FilesSoftDelete :one
UPDATE files SET deleted_at=clock_timestamp() WHERE id=$1 AND deleted_at IS NULL
AND (sqlc.arg(manage_all)::boolean OR upload_by=sqlc.arg(owner_id)::bigint)
RETURNING *;

-- name: FilesPurge :exec
DELETE FROM files WHERE id=$1 AND deleted_at IS NOT NULL;

-- name: FilesDeleted :many
SELECT * FROM files WHERE deleted_at IS NOT NULL
ORDER BY (id > sqlc.arg(cursor_id)::bigint) DESC, id LIMIT 100;

-- name: FilesLockOwner :exec
SELECT pg_advisory_xact_lock(hashtextextended('upload-owner:' || sqlc.arg(owner_id)::text, 0));

-- name: FilesActive :one
SELECT count(*) FROM file_uploads WHERE user_id=$1 AND status IN ('OPEN','MERGING') AND expires_at>clock_timestamp();

-- name: FilesStart :one
INSERT INTO file_uploads(id,user_id,file_hash,file_name,file_size,chunk_size,chunk_total,expires_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,clock_timestamp()+make_interval(secs=>sqlc.arg(ttl)::integer))
RETURNING *;

-- name: FilesTryLock :one
SELECT pg_try_advisory_xact_lock(hashtextextended(sqlc.arg(resource)::text,0))::boolean;

-- name: FilesUpload :one
SELECT * FROM file_uploads WHERE id=$1 FOR UPDATE;

-- name: FilesExtend :one
UPDATE file_uploads SET expires_at=clock_timestamp()+make_interval(secs=>sqlc.arg(ttl)::integer),
updated_at=clock_timestamp() WHERE id=sqlc.arg(id) RETURNING *;

-- name: FilesFinish :exec
UPDATE file_uploads SET status='COMPLETED',file_id=$2,stored_name=$3,updated_at=clock_timestamp() WHERE id=$1;

-- name: FilesExpire :exec
UPDATE file_uploads SET status='EXPIRED',updated_at=clock_timestamp() WHERE id=$1;

-- name: FilesPendingCleanup :many
SELECT id FROM file_uploads WHERE cleaned_at IS NULL AND
(status IN ('COMPLETED','EXPIRED') OR expires_at <= now())
ORDER BY (id > sqlc.arg(cursor_id)::uuid) DESC, id LIMIT 100;

-- name: FilesCleaned :exec
UPDATE file_uploads SET cleaned_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1;

-- name: FilesReferenced :one
SELECT EXISTS(SELECT FROM files WHERE files.file_name=$1)
OR EXISTS(SELECT FROM file_uploads WHERE stored_name=$1 AND cleaned_at IS NULL) AS referenced;

-- name: FilesNeedsChunks :one
SELECT EXISTS(SELECT FROM file_uploads WHERE id=$1 AND cleaned_at IS NULL);

-- name: FilesKnownObjects :many
SELECT file_name::text AS name FROM files WHERE file_name = ANY(sqlc.arg(names)::varchar[])
UNION
SELECT stored_name::text AS name FROM file_uploads
WHERE cleaned_at IS NULL AND stored_name = ANY(sqlc.arg(names)::varchar[]);

-- name: FilesKnownUploads :many
SELECT id FROM file_uploads WHERE cleaned_at IS NULL AND id = ANY(sqlc.arg(ids)::uuid[]);
