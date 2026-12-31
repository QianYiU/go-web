-- PostgreSQL 18. Report only, never infer a missing grant or replay a job.
BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL statement_timeout = '30s';

-- UNION also bounds recursion if legacy data includes a cycle.
WITH RECURSIVE required(role_id, menu_id, ancestor_id) AS (
    SELECT rm.role_id, rm.menu_id, m.parent_id
    FROM role_menus rm JOIN menus m ON m.id = rm.menu_id
    WHERE m.parent_id IS NOT NULL
    UNION
    SELECT r.role_id, r.menu_id, m.parent_id
    FROM required r JOIN menus m ON m.id = r.ancestor_id
    WHERE m.parent_id IS NOT NULL
)
SELECT role_id, menu_id, array_agg(ancestor_id ORDER BY ancestor_id) AS missing_ancestors
FROM required r
WHERE NOT EXISTS (
    SELECT 1 FROM role_menus g WHERE g.role_id = r.role_id AND g.menu_id = r.ancestor_id
)
GROUP BY role_id, menu_id ORDER BY role_id, menu_id;

SELECT count(*) FILTER (WHERE params IS NOT NULL AND params IS NOT JSON) AS invalid_params,
       count(*) FILTER (WHERE result IS NOT NULL AND result IS NOT JSON) AS invalid_results,
       count(*) FILTER (WHERE module = 'role' AND action = 'assign-access'
                         AND params IS NOT NULL AND params IS NOT JSON) AS invalid_grant_audits
FROM operation_logs;

-- A historical lease cannot be proven from today's rows. These are candidates only.
SELECT count(*) AS overlap_skips,
       count(*) FILTER (WHERE attempt_count = 0) AS never_claimed,
       count(DISTINCT task_id) AS affected_tasks
FROM scheduled_task_runs WHERE status = 'SKIPPED' AND skip_reason = 'OVERLAP';

COMMIT;
