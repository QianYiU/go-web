package seed

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
)

const (
	AuthSessionCleanupCommand = "register-auth-session-cleanup"
	LogCleanupCommand         = "register-log-cleanup"
)

type Registration struct {
	Created bool  `json:"created"`
	ID      int64 `json:"id,string"`
}

func (s *Seeder) RegisterAuthSessionCleanup(ctx context.Context) (Registration, error) {
	return s.registerCleanup(ctx, AuthSessionCleanupCommand, db.SeedInsertCleanupTaskParams{
		Name:           "过期认证会话清理",
		HandlerKey:     core.CleanupSessions,
		Parameters:     []byte(`{"retentionDays":30,"dryRun":true,"tokenBatchSize":100,"sessionBatchSize":25,"maxBatches":100}`),
		CronExpression: "0 3 * * *",
		TimeoutMs:      300_000,
		Description:    optionalText("默认停用且只读试运行。核对候选数量后，小批手动清理，再按需要启用每日低峰运行。"),
	})
}

func (s *Seeder) RegisterLogCleanup(ctx context.Context) (Registration, error) {
	return s.registerCleanup(ctx, LogCleanupCommand, db.SeedInsertCleanupTaskParams{
		Name:           "过期普通操作与登录日志清理",
		HandlerKey:     core.CleanupLogs,
		Parameters:     []byte(`{"retentionDays":180,"dryRun":true,"batchSize":500,"maxBatches":100}`),
		CronExpression: "30 3 * * *",
		TimeoutMs:      30_000,
		Description:    optionalText("默认停用且只读预演。仅清理至少180天前的普通操作与登录日志，永不删除安全审计；核对候选统计后由具备两种日志删除权限的管理员启用。"),
	})
}

func (s *Seeder) registerCleanup(ctx context.Context, command string, task db.SeedInsertCleanupTaskParams) (Registration, error) {
	var result Registration
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		if err := q.SeedLockCleanupRegistration(ctx, command); err != nil {
			return err
		}
		id, err := q.SeedFindCleanupTask(ctx, task.HandlerKey)
		if err == nil {
			result.ID = id
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		task.ID, err = s.ids.NextID()
		if err != nil {
			return err
		}
		if err := q.SeedInsertCleanupTask(ctx, task); err != nil {
			return err
		}
		result = Registration{Created: true, ID: task.ID}
		return nil
	})
	if err != nil {
		return Registration{}, transactionError(command, err)
	}
	return result, nil
}
