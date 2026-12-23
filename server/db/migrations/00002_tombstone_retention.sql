-- +goose Up
-- Retain tombstones by insertion time so guards created by run cleanup get a
-- full retention window even when the cleaned run finished long ago.
ALTER TABLE "scheduled_task_execution_tombstones"
    ADD COLUMN "created_at" timestamp with time zone DEFAULT now() NOT NULL;
CREATE INDEX "scheduled_task_execution_tombstones_created_idx"
    ON "scheduled_task_execution_tombstones" USING btree ("created_at", "execution_key");

-- +goose Down
DROP INDEX "scheduled_task_execution_tombstones_created_idx";
ALTER TABLE "scheduled_task_execution_tombstones" DROP COLUMN "created_at";
