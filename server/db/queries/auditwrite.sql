-- name: AuditWriteOperation :exec
INSERT INTO operation_logs (
    id, category, user_id, username, module, action, method, url,
    ip, user_agent, params, result, status, error_msg, duration
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15);

-- name: AuditWriteLogin :exec
INSERT INTO login_logs (id, user_id, username, ip, user_agent, login_type, status, message)
VALUES ($1,$2,$3,$4,$5,1,$6,$7);
