package definition

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

type Service struct {
	store  *store.Store
	writer core.Writer
	audit  *auditwrite.Writer
}

func New(s *store.Store, ids core.IDs) *Service {
	return &Service{store: s, writer: core.Writer{IDs: ids}, audit: auditwrite.New(s, ids)}
}

func (s *Service) List(ctx context.Context, filter Query) (httpx.Page[Response], error) {
	var total int64
	list := []Response{}
	err := s.store.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
		var err error
		total, err = q.SchedulerDefinitionCount(ctx, db.SchedulerDefinitionCountParams{
			Keyword: filter.Keyword, HandlerKey: filter.HandlerKey, Status: filter.Status,
		})
		if err != nil || filter.Offset() >= total {
			return err
		}
		rows, err := q.SchedulerDefinitionPage(ctx, db.SchedulerDefinitionPageParams{
			Keyword: filter.Keyword, HandlerKey: filter.HandlerKey, Status: filter.Status,
			PageSize: filter.Limit(), PageOffset: filter.Offset(),
		})
		for _, row := range rows {
			list = append(list, toResponse(row))
		}
		return err
	})
	return httpx.NewPage(filter.PageRequest, total, list), err
}

func (s *Service) Find(ctx context.Context, id int64) (Response, error) {
	task, err := s.store.Queries().SchedulerDefinitionFind(ctx, id)
	return toResponse(task), missing(err)
}

func (s *Service) Create(ctx context.Context, actor security.Actor, input Patch) (Response, error) {
	def, err := coreDefinition(input, db.ScheduledTask{TimeoutMs: core.DefaultTimeoutMs}).Validate(time.Now())
	if err != nil {
		return Response{}, invalidDefinition(err)
	}
	status := valueOr(input.Status, 0)
	var task db.ScheduledTask
	err = s.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		if err := s.authorizeCleanup(ctx, q, tx, actor, "create", "new", def.HandlerKey); err != nil {
			return err
		}
		id, err := s.writer.IDs.NextID()
		if err != nil {
			return err
		}
		syncStatus := "SYNCED"
		if status == 1 {
			syncStatus = "PENDING"
		}
		task, err = q.SchedulerDefinitionCreate(ctx, db.SchedulerDefinitionCreateParams{
			ID: id, Name: def.Name, HandlerKey: def.HandlerKey, Parameters: def.Parameters,
			CronExpression: def.CronExpression, Timezone: def.Timezone, TimeoutMs: def.TimeoutMs, Status: status,
			Description: description(input, pgtype.Text{}), SyncStatus: syncStatus, ActorID: actorID(actor),
		})
		if err != nil || status == 0 {
			return err
		}
		return s.writer.DefinitionChanged(ctx, tx, task, core.Upsert)
	})
	return toResponse(task), err
}

func (s *Service) Update(ctx context.Context, actor security.Actor, id int64, input Patch) (Response, error) {
	return s.update(ctx, actor, id, input, false)
}

func (s *Service) SetStatus(ctx context.Context, actor security.Actor, id int64, status, version int32) (Response, error) {
	return s.update(ctx, actor, id, Patch{Status: &status, ExpectedVersion: version}, true)
}

func (s *Service) update(ctx context.Context, actor security.Actor, id int64, input Patch, statusOnly bool) (Response, error) {
	var task db.ScheduledTask
	err := s.change(ctx, id, func(q *db.Queries, tx pgx.Tx, previous db.ScheduledTask) error {
		def := coreDefinition(input, previous)
		if err := s.authorizeCleanup(ctx, q, tx, actor, "update", strconv.FormatInt(id, 10), previous.HandlerKey, def.HandlerKey); err != nil {
			return err
		}
		if previous.Version != input.ExpectedVersion || previous.Version == math.MaxInt32 {
			return versionConflict()
		}
		status := valueOr(input.Status, previous.Status)
		if !statusOnly || status == 1 {
			validated, err := def.Validate(time.Now())
			if err != nil {
				return invalidDefinition(err)
			}
			if !statusOnly {
				def = validated
			}
		}
		op, reason := core.Remove, "TASK_DISABLED"
		if status == 1 {
			op, reason = core.Upsert, "DEFINITION_REPLACED"
		}
		if err := supersede(ctx, q, id, previous.Version, reason); err != nil {
			return err
		}
		var err error
		task, err = q.SchedulerDefinitionUpdate(ctx, db.SchedulerDefinitionUpdateParams{
			ID: id, ExpectedVersion: input.ExpectedVersion, Name: def.Name, HandlerKey: def.HandlerKey, Parameters: def.Parameters,
			CronExpression: def.CronExpression, Timezone: def.Timezone, TimeoutMs: def.TimeoutMs, Status: status,
			Description: description(input, previous.Description), UpdatedBy: actorID(actor),
		})
		if err != nil {
			return err
		}
		return s.writer.DefinitionChanged(ctx, tx, task, op)
	})
	return toResponse(task), err
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, id int64, version int32) error {
	return s.change(ctx, id, func(q *db.Queries, tx pgx.Tx, task db.ScheduledTask) error {
		if err := s.authorizeCleanup(ctx, q, tx, actor, "delete", strconv.FormatInt(id, 10), task.HandlerKey); err != nil {
			return err
		}
		if task.Version != version || task.Version == math.MaxInt32 {
			return versionConflict()
		}
		if err := supersede(ctx, q, id, version, "TASK_DELETED"); err != nil {
			return err
		}
		if _, err := q.SchedulerDefinitionDelete(ctx, db.SchedulerDefinitionDeleteParams{ID: id, Version: version}); err != nil {
			return err
		}
		task.Version++
		return s.writer.DefinitionChanged(ctx, tx, task, core.Remove)
	})
}

func (s *Service) Trigger(ctx context.Context, actor security.Actor, taskID int64, key string) (run.Response, error) {
	executionKey, err := core.ManualKey(actor.ID, taskID, key)
	if err != nil {
		return run.Response{}, adminform.Invalid("Idempotency-Key", "Expected a UUID")
	}
	var record db.ScheduledTaskRun
	err = s.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		task, taskErr := q.SchedulerDefinitionLock(ctx, taskID)
		if taskErr != nil && !errors.Is(taskErr, pgx.ErrNoRows) {
			return taskErr
		}
		// Check again after waiting on a definition edit, concurrent trigger
		// or delete. The retained snapshot is authoritative for replays.
		record, err = q.SchedulerCoreFindRun(ctx, executionKey)
		target := strconv.FormatInt(taskID, 10)
		if err == nil {
			return s.authorizeCleanup(ctx, q, tx, actor, "run", target, record.HandlerKey)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if taskErr != nil {
			return missing(taskErr)
		}
		if err := s.authorizeCleanup(ctx, q, tx, actor, "run", target, task.HandlerKey); err != nil {
			return err
		}
		if _, err := core.Parameters(task.HandlerKey, task.Parameters); err != nil {
			return invalidDefinition(err)
		}
		at, err := q.SchedulerDefinitionNow(ctx)
		if err != nil {
			return err
		}
		record, err = s.writer.QueueManual(ctx, tx, task, actor.ID, key, at.Time)
		return err
	})
	return run.ToResponse(record), err
}

func (s *Service) change(ctx context.Context, id int64, fn func(*db.Queries, pgx.Tx, db.ScheduledTask) error) error {
	return s.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		// The same advisory key is held by T3 during handler execution.
		locked, err := q.SchedulerDefinitionTryExecutionLock(ctx, id)
		if err != nil {
			return err
		}
		if !locked {
			return executionConflict()
		}
		task, err := q.SchedulerDefinitionLock(ctx, id)
		if err != nil {
			return missing(err)
		}
		return fn(q, tx, task)
	})
}

func supersede(ctx context.Context, q *db.Queries, id int64, version int32, reason string) error {
	// A dropped session releases its advisory lock before the handler stops.
	// The locked definition prevents new claims while we check the lease.
	active, err := q.SchedulerDefinitionHasLiveLease(ctx, id)
	if err != nil {
		return err
	}
	if active {
		return executionConflict()
	}
	return q.SchedulerRunSupersede(ctx, db.SchedulerRunSupersedeParams{
		TaskID: pgtype.Int8{Int64: id, Valid: true}, ThroughVersion: version, Reason: pgtype.Text{String: reason, Valid: true},
	})
}

func (s *Service) authorizeCleanup(ctx context.Context, q *db.Queries, tx pgx.Tx, actor security.Actor, action, target string, handlers ...string) error {
	required := false
	for _, handler := range handlers {
		required = required || strings.TrimSpace(handler) == core.CleanupLogs
	}
	if !required {
		return nil
	}
	if err := q.SecurityLockPolicy(ctx); err != nil {
		return err
	}
	if err := security.LockAccounts(ctx, tx, []int64{actor.ID}, []string{actor.SessionID}, nil); err != nil {
		return err
	}
	current, err := security.Revalidate(ctx, tx, actor)
	if err != nil {
		return err
	}
	for _, permission := range []string{"scheduled-task:" + action, "operation-log:delete", "login-log:delete"} {
		if err := current.Require(permission); err != nil {
			return err
		}
	}
	return s.audit.Security(ctx, tx, auditwrite.Identity{ID: current.ID, Username: current.Username}, auditwrite.Event{
		Module: "scheduled-task", Action: action, TargetID: target, Detail: map[string]any{"handlerKey": core.CleanupLogs},
	})
}

func coreDefinition(input Patch, previous db.ScheduledTask) core.Definition {
	params := input.Parameters
	if params == nil {
		params = previous.Parameters
	}
	return core.Definition{
		Name: valueOr(input.Name, previous.Name), HandlerKey: valueOr(input.HandlerKey, previous.HandlerKey),
		Parameters: params, CronExpression: valueOr(input.CronExpression, previous.CronExpression),
		Timezone: valueOr(input.Timezone, previous.Timezone), TimeoutMs: valueOr(input.TimeoutMs, previous.TimeoutMs),
	}
}

func actorID(actor security.Actor) pgtype.Int8 {
	return pgtype.Int8{Int64: actor.ID, Valid: actor.ID > 0}
}

func description(input Patch, previous pgtype.Text) pgtype.Text {
	if input.Description != nil && *input.Description != "" {
		return pgtype.Text{String: *input.Description, Valid: true}
	}
	return previous
}

func missing(err error) error { return adminform.Missing(err, "Scheduled task") }

func versionConflict() error {
	return &httpx.APIError{Code: http.StatusConflict, Message: "Scheduled task was changed by another request; reload and retry"}
}

func executionConflict() error {
	return &httpx.APIError{Code: http.StatusConflict, Message: "Scheduled task is currently executing; retry after it finishes"}
}

func invalidDefinition(err error) error {
	return &httpx.APIError{Code: http.StatusBadRequest, Message: err.Error()}
}
