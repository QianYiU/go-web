-- Source: Nest Drizzle migrations 0000-0014 and meta/0014_snapshot.json.
-- Empty-database baseline. Application-generated Snowflake IDs have no SQL default.
-- +goose Up
CREATE TABLE "auth_sessions" (
    "id" uuid NOT NULL PRIMARY KEY,
    "user_id" bigint NOT NULL,
    "expires_at" timestamp NOT NULL,
    "expiration_mode" varchar(16) NOT NULL,
    "is_persistent" boolean DEFAULT false NOT NULL,
    "revoked_at" timestamp,
    "revoked_reason" varchar(50),
    "ip" varchar(50),
    "user_agent" varchar(500),
    "created_at" timestamp DEFAULT now() NOT NULL
);
CREATE TABLE "departments" (
    "id" bigint NOT NULL PRIMARY KEY,
    "parent_id" bigint,
    "name" varchar(100) NOT NULL,
    "code" varchar(50) NOT NULL,
    "leader" varchar(50),
    "phone" varchar(20),
    "email" varchar(255),
    "order" integer DEFAULT 0,
    "status" integer DEFAULT 1 NOT NULL,
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "departments_code_unique" UNIQUE ("code")
);
CREATE TABLE "dict_items" (
    "id" bigint NOT NULL PRIMARY KEY,
    "dict_type_id" bigint NOT NULL,
    "label" varchar(100) NOT NULL,
    "value" varchar(100) NOT NULL,
    "order" integer DEFAULT 0,
    "status" integer DEFAULT 1 NOT NULL,
    "css_class" varchar(100),
    "tag_type" varchar(50),
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL
);
CREATE TABLE "dict_types" (
    "id" bigint NOT NULL PRIMARY KEY,
    "name" varchar(100) NOT NULL,
    "code" varchar(100) NOT NULL,
    "status" integer DEFAULT 1 NOT NULL,
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "dict_types_code_unique" UNIQUE ("code")
);
CREATE TABLE "file_uploads" (
    "id" uuid NOT NULL PRIMARY KEY,
    "user_id" bigint NOT NULL,
    "file_hash" varchar(64) NOT NULL,
    "file_name" varchar(255) NOT NULL,
    "file_size" integer NOT NULL,
    "chunk_size" integer NOT NULL,
    "chunk_total" integer NOT NULL,
    "status" varchar(16) DEFAULT 'OPEN' NOT NULL,
    "stored_name" varchar(255),
    "file_id" bigint,
    "expires_at" timestamp with time zone NOT NULL,
    "cleaned_at" timestamp with time zone,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
CREATE TABLE "files" (
    "id" bigint NOT NULL PRIMARY KEY,
    "original_name" varchar(255) NOT NULL,
    "file_name" varchar(255) NOT NULL,
    "file_hash" varchar(64),
    "mime_type" varchar(100) NOT NULL,
    "size" integer NOT NULL,
    "path" varchar(500) NOT NULL,
    "url" varchar(500) NOT NULL,
    "upload_by" bigint,
    "upload_id" uuid,
    "hash_verified_at" timestamp with time zone,
    "deleted_at" timestamp with time zone,
    "created_at" timestamp DEFAULT now() NOT NULL
);
CREATE TABLE "login_logs" (
    "id" bigint NOT NULL PRIMARY KEY,
    "user_id" bigint,
    "username" varchar(100) NOT NULL,
    "ip" varchar(50),
    "user_agent" varchar(500),
    "browser" varchar(100),
    "os" varchar(100),
    "location" varchar(200),
    "login_type" integer DEFAULT 1 NOT NULL,
    "status" integer NOT NULL,
    "message" varchar(255),
    "created_at" timestamp DEFAULT now() NOT NULL
);
CREATE TABLE "menus" (
    "id" bigint NOT NULL PRIMARY KEY,
    "parent_id" bigint,
    "name" varchar(100) NOT NULL,
    "code" varchar(50) NOT NULL,
    "type" integer NOT NULL,
    "order" integer DEFAULT 0,
    "path" varchar(255),
    "icon" varchar(100),
    "caption" varchar(200),
    "info" varchar(200),
    "disabled" boolean DEFAULT false,
    "auth" varchar(100),
    "hidden" boolean DEFAULT false,
    "external_link" varchar(500),
    "component" varchar(255),
    "redirect" varchar(255),
    "keep_alive" boolean DEFAULT false,
    "affix" boolean DEFAULT false,
    "status" integer DEFAULT 1 NOT NULL,
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "menus_code_unique" UNIQUE ("code")
);
CREATE TABLE "notices" (
    "id" bigint NOT NULL PRIMARY KEY,
    "title" varchar(200) NOT NULL,
    "content" text NOT NULL,
    "type" integer DEFAULT 1 NOT NULL,
    "status" integer DEFAULT 1 NOT NULL,
    "created_by" bigint,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL
);
CREATE TABLE "operation_logs" (
    "category" varchar(16) DEFAULT 'security' NOT NULL,
    "id" bigint NOT NULL PRIMARY KEY,
    "user_id" bigint,
    "username" varchar(100),
    "module" varchar(50) NOT NULL,
    "action" varchar(50) NOT NULL,
    "method" varchar(10) NOT NULL,
    "url" varchar(500) NOT NULL,
    "ip" varchar(50),
    "user_agent" varchar(500),
    "params" text,
    "result" text,
    "status" integer NOT NULL,
    "error_msg" text,
    "duration" integer,
    "created_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "operation_logs_category_check" CHECK ("operation_logs"."category" IN ('security', 'operation'))
);
CREATE TABLE "permissions" (
    "id" bigint NOT NULL PRIMARY KEY,
    "parent_id" bigint,
    "name" varchar(100) NOT NULL,
    "code" varchar(100) NOT NULL,
    "is_system" boolean DEFAULT false NOT NULL,
    "type" integer DEFAULT 1 NOT NULL,
    "order" integer DEFAULT 0,
    "status" integer DEFAULT 1 NOT NULL,
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "permissions_code_unique" UNIQUE ("code"),
    CONSTRAINT "permissions_parent_id_not_self" CHECK ("permissions"."parent_id" IS NULL OR "permissions"."parent_id" <> "permissions"."id")
);
CREATE TABLE "positions" (
    "id" bigint NOT NULL PRIMARY KEY,
    "name" varchar(100) NOT NULL,
    "code" varchar(50) NOT NULL,
    "order" integer DEFAULT 0,
    "status" integer DEFAULT 1 NOT NULL,
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "positions_code_unique" UNIQUE ("code")
);
CREATE TABLE "refresh_tokens" (
    "id" bigint NOT NULL PRIMARY KEY,
    "user_id" bigint NOT NULL,
    "session_id" uuid NOT NULL,
    "token_hash" varchar(64) NOT NULL,
    "expiration_mode" varchar(16) NOT NULL,
    "expires_at" timestamp NOT NULL,
    "used_at" timestamp,
    "revoked_at" timestamp,
    "is_persistent" boolean DEFAULT true NOT NULL,
    "created_at" timestamp DEFAULT now() NOT NULL
);
CREATE TABLE "role_menus" (
    "role_id" bigint NOT NULL,
    "menu_id" bigint NOT NULL,
    "created_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "role_menus_role_id_menu_id_pk" PRIMARY KEY ("role_id", "menu_id")
);
CREATE TABLE "role_permissions" (
    "role_id" bigint NOT NULL,
    "permission_id" bigint NOT NULL,
    "created_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "role_permissions_role_id_permission_id_pk" PRIMARY KEY ("role_id", "permission_id")
);
CREATE TABLE "roles" (
    "id" bigint NOT NULL PRIMARY KEY,
    "name" varchar(100) NOT NULL,
    "code" varchar(50) NOT NULL,
    "system_key" varchar(30),
    "status" integer DEFAULT 1 NOT NULL,
    "order" integer DEFAULT 0,
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "roles_code_unique" UNIQUE ("code"),
    CONSTRAINT "roles_system_key_unique" UNIQUE ("system_key")
);
CREATE TABLE "scheduled_task_execution_tombstones" (
    "execution_key" varchar(300) NOT NULL PRIMARY KEY,
    "run_id" bigint NOT NULL,
    "task_id" bigint,
    "terminal_status" varchar(16) NOT NULL,
    "completed_at" timestamp with time zone DEFAULT now() NOT NULL
);
CREATE TABLE "scheduled_task_outbox" (
    "id" bigint NOT NULL PRIMARY KEY,
    "task_id" bigint NOT NULL,
    "task_version" integer NOT NULL,
    "event_key" varchar(400) NOT NULL,
    "operation" varchar(16) NOT NULL,
    "payload" jsonb NOT NULL,
    "status" varchar(16) DEFAULT 'PENDING' NOT NULL,
    "attempt_count" integer DEFAULT 0 NOT NULL,
    "available_at" timestamp with time zone DEFAULT now() NOT NULL,
    "claimed_at" timestamp with time zone,
    "last_error" text,
    "synced_at" timestamp with time zone,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
CREATE TABLE "scheduled_task_runs" (
    "id" bigint NOT NULL PRIMARY KEY,
    "task_id" bigint,
    "task_name" varchar(100) NOT NULL,
    "handler_key" varchar(100) NOT NULL,
    "parameters" jsonb DEFAULT '{}'::jsonb NOT NULL,
    "trigger_type" varchar(16) NOT NULL,
    "status" varchar(16) NOT NULL,
    "execution_key" varchar(300) NOT NULL,
    "definition_version" integer NOT NULL,
    "attempt_count" integer DEFAULT 0 NOT NULL,
    "lease_token" varchar(36),
    "lease_expires_at" timestamp with time zone,
    "heartbeat_at" timestamp with time zone,
    "recovery_attempted_at" timestamp with time zone,
    "scheduled_at" timestamp with time zone,
    "started_at" timestamp with time zone,
    "finished_at" timestamp with time zone,
    "duration_ms" integer,
    "bull_job_id" varchar(200),
    "output" jsonb,
    "error_message" text,
    "error_stack" text,
    "skip_reason" varchar(100),
    "triggered_by" bigint,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL
);
CREATE TABLE "scheduled_tasks" (
    "id" bigint NOT NULL PRIMARY KEY,
    "name" varchar(100) NOT NULL,
    "handler_key" varchar(100) NOT NULL,
    "parameters" jsonb DEFAULT '{}'::jsonb NOT NULL,
    "cron_expression" varchar(100) NOT NULL,
    "timezone" varchar(64) NOT NULL,
    "status" integer DEFAULT 0 NOT NULL,
    "version" integer DEFAULT 1 NOT NULL,
    "timeout_ms" integer DEFAULT 300000 NOT NULL,
    "sync_status" varchar(16) DEFAULT 'SYNCED' NOT NULL,
    "description" text,
    "last_run_at" timestamp with time zone,
    "last_run_status" varchar(16),
    "next_run_at" timestamp with time zone,
    "created_by" bigint,
    "updated_by" bigint,
    "created_at" timestamp with time zone DEFAULT now() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
CREATE TABLE "snowflake_nodes" (
    "datacenter_id" integer NOT NULL,
    "worker_id" integer NOT NULL,
    "owner_token" uuid,
    "owner_host" text NOT NULL,
    "owner_pid" integer NOT NULL,
    "state_directory" text NOT NULL,
    "acquired_at" timestamp with time zone DEFAULT now() NOT NULL,
    "released_at" timestamp with time zone,
    "reserved_until" bigint,
    "reservation_mode" text DEFAULT 'local' NOT NULL,
    CONSTRAINT "snowflake_nodes_datacenter_id_worker_id_pk" PRIMARY KEY ("datacenter_id", "worker_id"),
    CONSTRAINT "snowflake_nodes_reservation_mode" CHECK ("snowflake_nodes"."reservation_mode" in ('local', 'database')),
    CONSTRAINT "snowflake_nodes_datacenter_range" CHECK ("snowflake_nodes"."datacenter_id" between 0 and 31),
    CONSTRAINT "snowflake_nodes_worker_range" CHECK ("snowflake_nodes"."worker_id" between 0 and 31),
    CONSTRAINT "snowflake_nodes_timestamp_range" CHECK ("snowflake_nodes"."reserved_until" between 1704067200000 and 3903090455551)
);
CREATE TABLE "sys_configs" (
    "id" bigint NOT NULL PRIMARY KEY,
    "name" varchar(100) NOT NULL,
    "key" varchar(100) NOT NULL,
    "value" text NOT NULL,
    "type" varchar(20) DEFAULT 'string' NOT NULL,
    "is_built_in" boolean DEFAULT false NOT NULL,
    "desc" text,
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "sys_configs_key_unique" UNIQUE ("key")
);
CREATE TABLE "user_positions" (
    "user_id" bigint NOT NULL,
    "position_id" bigint NOT NULL,
    "created_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "user_positions_user_id_position_id_pk" PRIMARY KEY ("user_id", "position_id")
);
CREATE TABLE "user_roles" (
    "user_id" bigint NOT NULL,
    "role_id" bigint NOT NULL,
    "created_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "user_roles_user_id_role_id_pk" PRIMARY KEY ("user_id", "role_id")
);
CREATE TABLE "users" (
    "id" bigint NOT NULL PRIMARY KEY,
    "email" varchar(255) NOT NULL,
    "username" varchar(100) NOT NULL,
    "password_hash" varchar(255) NOT NULL,
    "nickname" varchar(50),
    "phone" varchar(20),
    "avatar" varchar(500),
    "gender" integer DEFAULT 0 NOT NULL,
    "dept_id" bigint,
    "status" integer DEFAULT 1 NOT NULL,
    "remark" text,
    "last_login_at" timestamp,
    "last_login_ip" varchar(50),
    "created_at" timestamp DEFAULT now() NOT NULL,
    "updated_at" timestamp DEFAULT now() NOT NULL,
    CONSTRAINT "users_email_unique" UNIQUE ("email"),
    CONSTRAINT "users_username_unique" UNIQUE ("username")
);
ALTER TABLE "auth_sessions" ADD CONSTRAINT "auth_sessions_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "departments" ADD CONSTRAINT "departments_parent_id_departments_id_fk" FOREIGN KEY ("parent_id") REFERENCES "departments" ("id") ON DELETE RESTRICT ON UPDATE NO ACTION;
ALTER TABLE "dict_items" ADD CONSTRAINT "dict_items_dict_type_id_dict_types_id_fk" FOREIGN KEY ("dict_type_id") REFERENCES "dict_types" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "file_uploads" ADD CONSTRAINT "file_uploads_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "menus" ADD CONSTRAINT "menus_parent_id_menus_id_fk" FOREIGN KEY ("parent_id") REFERENCES "menus" ("id") ON DELETE RESTRICT ON UPDATE NO ACTION;
ALTER TABLE "permissions" ADD CONSTRAINT "permissions_parent_id_permissions_id_fk" FOREIGN KEY ("parent_id") REFERENCES "permissions" ("id") ON DELETE RESTRICT ON UPDATE NO ACTION;
ALTER TABLE "refresh_tokens" ADD CONSTRAINT "refresh_tokens_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "refresh_tokens" ADD CONSTRAINT "refresh_tokens_session_id_auth_sessions_id_fk" FOREIGN KEY ("session_id") REFERENCES "auth_sessions" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "role_menus" ADD CONSTRAINT "role_menus_role_id_roles_id_fk" FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "role_menus" ADD CONSTRAINT "role_menus_menu_id_menus_id_fk" FOREIGN KEY ("menu_id") REFERENCES "menus" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "role_permissions" ADD CONSTRAINT "role_permissions_role_id_roles_id_fk" FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "role_permissions" ADD CONSTRAINT "role_permissions_permission_id_permissions_id_fk" FOREIGN KEY ("permission_id") REFERENCES "permissions" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "scheduled_task_runs" ADD CONSTRAINT "scheduled_task_runs_task_id_scheduled_tasks_id_fk" FOREIGN KEY ("task_id") REFERENCES "scheduled_tasks" ("id") ON DELETE SET NULL ON UPDATE NO ACTION;
ALTER TABLE "user_positions" ADD CONSTRAINT "user_positions_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "user_positions" ADD CONSTRAINT "user_positions_position_id_positions_id_fk" FOREIGN KEY ("position_id") REFERENCES "positions" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "user_roles" ADD CONSTRAINT "user_roles_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "user_roles" ADD CONSTRAINT "user_roles_role_id_roles_id_fk" FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON DELETE CASCADE ON UPDATE NO ACTION;
ALTER TABLE "users" ADD CONSTRAINT "users_dept_id_departments_id_fk" FOREIGN KEY ("dept_id") REFERENCES "departments" ("id") ON DELETE RESTRICT ON UPDATE NO ACTION;
CREATE INDEX "auth_sessions_user_id_idx" ON "auth_sessions" USING btree ("user_id");
CREATE INDEX "auth_sessions_expires_at_idx" ON "auth_sessions" USING btree ("expires_at");
CREATE INDEX "auth_sessions_active_created_id_idx" ON "auth_sessions" USING btree ("created_at", "id") WHERE "auth_sessions"."revoked_at" IS NULL;
CREATE INDEX "departments_parent_id_idx" ON "departments" USING btree ("parent_id");
CREATE INDEX "dict_items_type_order_created_idx" ON "dict_items" USING btree ("dict_type_id", "order", "created_at");
CREATE UNIQUE INDEX "dict_items_type_value_unique" ON "dict_items" USING btree ("dict_type_id", "value");
CREATE INDEX "file_uploads_owner_status_idx" ON "file_uploads" USING btree ("user_id", "status");
CREATE INDEX "file_uploads_cleanup_idx" ON "file_uploads" USING btree ("cleaned_at", "expires_at");
CREATE INDEX "file_uploads_stored_name_idx" ON "file_uploads" USING btree ("stored_name");
CREATE UNIQUE INDEX "files_upload_id_unique" ON "files" USING btree ("upload_id");
CREATE INDEX "files_name_idx" ON "files" USING btree ("file_name");
CREATE INDEX "files_owner_hash_idx" ON "files" USING btree ("upload_by", "file_hash");
CREATE INDEX "files_active_created_id_idx" ON "files" USING btree ("created_at", "id") WHERE "files"."deleted_at" IS NULL;
CREATE INDEX "login_logs_created_at_id_idx" ON "login_logs" USING btree ("created_at", "id");
CREATE INDEX "menus_parent_id_idx" ON "menus" USING btree ("parent_id");
CREATE INDEX "notices_created_at_id_idx" ON "notices" USING btree ("created_at", "id");
CREATE INDEX "operation_logs_created_id_idx" ON "operation_logs" USING btree ("created_at", "id");
CREATE INDEX "operation_logs_category_created_id_idx" ON "operation_logs" USING btree ("category", "created_at", "id");
CREATE INDEX "permissions_parent_id_idx" ON "permissions" USING btree ("parent_id");
CREATE UNIQUE INDEX "refresh_tokens_token_hash_unique" ON "refresh_tokens" USING btree ("token_hash");
CREATE UNIQUE INDEX "refresh_tokens_one_current_per_session" ON "refresh_tokens" USING btree ("session_id") WHERE "refresh_tokens"."used_at" IS NULL AND "refresh_tokens"."revoked_at" IS NULL;
CREATE INDEX "refresh_tokens_user_id_idx" ON "refresh_tokens" USING btree ("user_id");
CREATE INDEX "refresh_tokens_session_id_idx" ON "refresh_tokens" USING btree ("session_id");
CREATE INDEX "role_menus_menu_id_idx" ON "role_menus" USING btree ("menu_id");
CREATE INDEX "role_permissions_permission_id_idx" ON "role_permissions" USING btree ("permission_id");
CREATE INDEX "scheduled_task_execution_tombstones_task_idx" ON "scheduled_task_execution_tombstones" USING btree ("task_id");
CREATE UNIQUE INDEX "scheduled_task_outbox_event_key_unique" ON "scheduled_task_outbox" USING btree ("event_key");
CREATE INDEX "scheduled_task_outbox_dispatch_idx" ON "scheduled_task_outbox" USING btree ("status", "available_at", "id");
CREATE INDEX "scheduled_task_outbox_processing_claim_idx" ON "scheduled_task_outbox" USING btree ("claimed_at", "id") WHERE "scheduled_task_outbox"."status" = 'PROCESSING';
CREATE INDEX "scheduled_task_outbox_synced_retention_idx" ON "scheduled_task_outbox" USING btree ("synced_at", "id") WHERE "scheduled_task_outbox"."status" = 'SYNCED';
CREATE INDEX "scheduled_task_runs_task_created_idx" ON "scheduled_task_runs" USING btree ("task_id", "created_at");
CREATE INDEX "scheduled_task_runs_status_created_idx" ON "scheduled_task_runs" USING btree ("status", "created_at");
CREATE INDEX "scheduled_task_runs_created_at_idx" ON "scheduled_task_runs" USING btree ("created_at");
CREATE UNIQUE INDEX "scheduled_task_runs_bull_job_id_unique" ON "scheduled_task_runs" USING btree ("bull_job_id");
CREATE UNIQUE INDEX "scheduled_task_runs_execution_key_unique" ON "scheduled_task_runs" USING btree ("execution_key");
CREATE INDEX "scheduled_task_runs_recovery_idx" ON "scheduled_task_runs" USING btree ("recovery_attempted_at" NULLS FIRST, "created_at", "id") WHERE "scheduled_task_runs"."status" in ('QUEUED', 'RUNNING');
CREATE INDEX "scheduled_task_runs_cleanup_idx" ON "scheduled_task_runs" USING btree ("finished_at", "id") WHERE "scheduled_task_runs"."status" in ('SUCCESS', 'FAILED', 'SKIPPED') and "scheduled_task_runs"."trigger_type" <> 'MANUAL';
CREATE INDEX "scheduled_tasks_status_idx" ON "scheduled_tasks" USING btree ("status");
CREATE INDEX "scheduled_tasks_handler_key_idx" ON "scheduled_tasks" USING btree ("handler_key");
CREATE INDEX "scheduled_tasks_created_at_idx" ON "scheduled_tasks" USING btree ("created_at");
CREATE INDEX "scheduled_tasks_created_id_idx" ON "scheduled_tasks" USING btree ("created_at", "id");
CREATE INDEX "user_positions_position_id_idx" ON "user_positions" USING btree ("position_id");
CREATE INDEX "user_roles_role_id_idx" ON "user_roles" USING btree ("role_id");
CREATE INDEX "users_dept_id_idx" ON "users" USING btree ("dept_id");
CREATE UNIQUE INDEX "users_canonical_email_idx" ON "users" USING btree (lower(btrim("email")));

