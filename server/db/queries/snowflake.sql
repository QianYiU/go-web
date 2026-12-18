-- name: SnowflakeClaim :one
INSERT INTO snowflake_nodes (
    datacenter_id, worker_id, owner_token, owner_host, owner_pid,
    state_directory, reservation_mode
) VALUES ($1, $2, $3, $4, $5, '', 'database')
ON CONFLICT (datacenter_id, worker_id) DO UPDATE SET
    owner_token = EXCLUDED.owner_token,
    owner_host = EXCLUDED.owner_host,
    owner_pid = EXCLUDED.owner_pid,
    state_directory = '',
    acquired_at = now(),
    released_at = NULL
WHERE snowflake_nodes.owner_token IS NULL
  AND snowflake_nodes.reservation_mode = 'database'
RETURNING reserved_until;

-- name: SnowflakeReserve :one
UPDATE snowflake_nodes
SET reserved_until = GREATEST(reserved_until, sqlc.arg(target)::bigint)
WHERE datacenter_id = sqlc.arg(datacenter_id) AND worker_id = sqlc.arg(worker_id)
  AND owner_token = sqlc.arg(owner_token) AND reservation_mode = 'database'
RETURNING reserved_until;

-- name: SnowflakeRelease :execrows
UPDATE snowflake_nodes SET owner_token = NULL, released_at = now()
WHERE datacenter_id = $1 AND worker_id = $2
  AND owner_token = $3 AND reservation_mode = 'database';

-- name: SnowflakeReleased :one
SELECT owner_token IS NULL AND reservation_mode = 'database' AS released
FROM snowflake_nodes WHERE datacenter_id = $1 AND worker_id = $2;

-- name: SnowflakeList :many
SELECT * FROM snowflake_nodes ORDER BY datacenter_id, worker_id;
