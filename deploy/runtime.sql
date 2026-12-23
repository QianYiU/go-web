-- For the dedicated Compose database only. Never grant DDL or Goose access
-- to a process handling HTTP requests or consuming untrusted queue messages.
\set ON_ERROR_STOP on
\getenv runtime_password RUNTIME_DB_PASSWORD
BEGIN;
DO $$
BEGIN
    IF current_user = 'go_web_runtime' OR EXISTS (
        SELECT FROM pg_roles WHERE rolname = 'go_web_runtime'
        AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
    ) THEN
        RAISE EXCEPTION 'go_web_runtime must be an unprivileged dedicated role';
    END IF;
END $$;
SELECT format('CREATE ROLE go_web_runtime LOGIN PASSWORD %L', :'runtime_password')
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'go_web_runtime') \gexec
GRANT USAGE ON SCHEMA public TO go_web_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON
    auth_sessions, departments, dict_items, dict_types, file_uploads, files,
    login_logs, menus, notices, operation_logs, permissions, positions,
    refresh_tokens, role_menus, role_permissions, roles, scheduled_task_outbox,
    scheduled_task_runs, scheduled_tasks, sys_configs, user_positions, user_roles, users
TO go_web_runtime;
GRANT SELECT, INSERT, UPDATE ON snowflake_nodes TO go_web_runtime;
GRANT SELECT, INSERT, DELETE ON scheduled_task_execution_tombstones TO go_web_runtime;
COMMIT;
