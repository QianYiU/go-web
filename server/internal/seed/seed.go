// Package seed provisions baseline data and upgrades built-in access on existing databases.
package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/password"
)

type IDSource interface {
	NextID() (int64, error)
}

type Seeder struct {
	store     *store.Store
	ids       IDSource
	passwords *password.Hasher
}

func New(s *store.Store, ids IDSource, mode password.WriteMode) *Seeder {
	return &Seeder{store: s, ids: ids, passwords: password.NewHasher(mode)}
}

type Result struct {
	Initialized bool `json:"initialized"`
}

// Initialize performs one full seed on an empty core, otherwise applying only
// the security, file and task RBAC upgrades. The lock covers both the decision
// and every change, so concurrent callers observe committed data.
func (s *Seeder) Initialize(ctx context.Context, settings Settings) (Result, error) {
	var result Result
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		// Seed upgrades modify grants, so they must serialize with policy writes too.
		if err := q.SecurityLockPolicy(ctx); err != nil {
			return seedError("acquire initialization lock", err)
		}
		includeDemo, err := settings.createDemo()
		if err != nil {
			return &operationError{step: err.Error(), cause: err}
		}
		core, err := q.SeedHasCoreData(ctx)
		if err != nil {
			return seedError("check for existing core data", err)
		}
		if core.Bool {
			return seedError("synchronize built-in permissions and task menus", s.syncRBAC(ctx, q))
		}
		accounts, err := settings.accounts(includeDemo)
		if err != nil {
			return &operationError{step: err.Error(), cause: err}
		}
		if err := s.initializeEmpty(ctx, q, settings, includeDemo, accounts); err != nil {
			return err
		}
		result.Initialized = true
		return nil
	})
	if err != nil {
		return Result{}, transactionError("initialize seed data", err)
	}
	return result, nil
}

func (s *Seeder) initializeEmpty(ctx context.Context, q *db.Queries, settings Settings, includeDemo bool, accounts []account) error {
	departmentIDs, positionIDs, err := s.insertOrganization(ctx, q, includeDemo)
	if err != nil {
		return seedError("insert departments and positions", err)
	}
	roleIDs, err := s.insertRBAC(ctx, q)
	if err != nil {
		return seedError("insert initial access and menus", err)
	}
	accountIDs, err := s.insertAccounts(ctx, q, accounts, roleIDs, departmentIDs, positionIDs)
	if err != nil {
		return seedError("insert initial accounts and their associations", err)
	}
	return seedError("insert initial dictionaries, configuration and notices", s.insertReferenceData(ctx, q, settings.production, accountIDs))
}

func (s *Seeder) insertOrganization(ctx context.Context, q *db.Queries, includeDemo bool) (map[string]int64, map[string]int64, error) {
	departmentIDs := make(map[string]int64, len(initialCatalog.Departments))
	for _, department := range initialCatalog.Departments {
		if department.Demo && !includeDemo {
			continue
		}
		id, err := s.ids.NextID()
		if err != nil {
			return nil, nil, err
		}
		departmentIDs[department.Code], err = q.SeedEnsureDepartment(ctx, db.SeedEnsureDepartmentParams{
			ID: id, ParentID: optionalID(departmentIDs[department.Parent]), Name: department.Name,
			Code: department.Code, Leader: optionalText(department.Leader), Phone: optionalText(department.Phone),
			Email: optionalText(department.Email), SortOrder: department.Order, Description: optionalText(department.Description),
		})
		if err != nil {
			return nil, nil, err
		}
	}
	positionIDs := make(map[string]int64, len(initialCatalog.Positions))
	for _, position := range initialCatalog.Positions {
		if position.Demo && !includeDemo {
			continue
		}
		id, err := s.ids.NextID()
		if err != nil {
			return nil, nil, err
		}
		positionIDs[position.Code], err = q.SeedEnsurePosition(ctx, db.SeedEnsurePositionParams{
			ID: id, Name: position.Name, Code: position.Code, SortOrder: position.Order, Description: optionalText(position.Description),
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return departmentIDs, positionIDs, nil
}

func (s *Seeder) insertAccounts(ctx context.Context, q *db.Queries, accounts []account, roles, departments, positions map[string]int64) (map[string]int64, error) {
	accountIDs := make(map[string]int64, len(accounts))
	for _, account := range accounts {
		hash, err := s.passwords.Hash(ctx, account.password)
		if err != nil {
			return nil, err
		}
		id, err := s.ids.NextID()
		if err != nil {
			return nil, err
		}
		if err := q.SeedInsertUser(ctx, db.SeedInsertUserParams{
			ID:    id,
			Email: account.email, Username: account.username, PasswordHash: hash,
			Nickname: optionalText(account.nickname), Gender: account.gender, DeptID: optionalID(departments[account.department]),
		}); err != nil {
			return nil, err
		}
		if err := q.SeedGrantUserRole(ctx, db.SeedGrantUserRoleParams{UserID: id, RoleID: roles[account.role]}); err != nil {
			return nil, err
		}
		if err := q.SeedGrantUserPosition(ctx, db.SeedGrantUserPositionParams{UserID: id, PositionID: positions[account.position]}); err != nil {
			return nil, err
		}
		accountIDs[account.role] = id
	}
	return accountIDs, nil
}

func (s *Seeder) insertReferenceData(ctx context.Context, q *db.Queries, production bool, accountIDs map[string]int64) error {
	for _, dictionary := range initialCatalog.Dictionaries {
		id, err := s.ids.NextID()
		if err != nil {
			return err
		}
		dictionaryID, err := q.SeedEnsureDictType(ctx, db.SeedEnsureDictTypeParams{
			ID: id, Name: dictionary.Name, Code: dictionary.Code, Description: optionalText(dictionary.Description),
		})
		if err != nil {
			return err
		}
		for _, item := range dictionary.Items {
			id, err := s.ids.NextID()
			if err != nil {
				return err
			}
			if err := q.SeedInsertDictItem(ctx, db.SeedInsertDictItemParams{
				ID: id, DictTypeID: dictionaryID, Label: item.Label, Value: item.Value, SortOrder: item.Order, TagType: optionalText(item.TagType),
			}); err != nil {
				return err
			}
		}
	}
	for _, config := range initialCatalog.Configs {
		id, err := s.ids.NextID()
		if err != nil {
			return err
		}
		value := config.Value
		if production && config.ProductionValue != nil {
			value = *config.ProductionValue
		}
		if err := q.SeedInsertConfig(ctx, db.SeedInsertConfigParams{
			ID: id, Name: config.Name, Key: config.Key, Value: value, Type: config.Type, Description: optionalText(config.Description),
		}); err != nil {
			return err
		}
	}
	for _, notice := range initialCatalog.Notices {
		author := accountIDs[notice.CreatedBy]
		if author == 0 {
			continue
		}
		id, err := s.ids.NextID()
		if err != nil {
			return err
		}
		if err := q.SeedInsertNotice(ctx, db.SeedInsertNoticeParams{
			ID: id, Title: notice.Title, Content: notice.Content, Type: notice.Type, CreatedBy: optionalID(author),
		}); err != nil {
			return err
		}
	}
	return nil
}

func optionalID(id int64) pgtype.Int8 { return pgtype.Int8{Int64: id, Valid: id != 0} }

func optionalText(value string) pgtype.Text { return pgtype.Text{String: value, Valid: value != ""} }

// PostgreSQL diagnostics can include inserted values (including password hashes).
// Keep the original cause available to callers while exposing only fixed stages and SQLSTATE.
type operationError struct {
	step  string
	cause error
}

func (e *operationError) Error() string {
	var pgErr *pgconn.PgError
	switch {
	case errors.As(e.cause, &pgErr):
		return fmt.Sprintf("%s (PostgreSQL SQLSTATE %s)", e.step, pgErr.Code)
	case errors.Is(e.cause, context.Canceled), errors.Is(e.cause, context.DeadlineExceeded):
		if errors.Is(e.cause, context.Canceled) {
			return e.step + ": " + context.Canceled.Error()
		}
		return e.step + ": " + context.DeadlineExceeded.Error()
	default:
		return e.step
	}
}

func (e *operationError) Unwrap() error { return e.cause }

func seedError(step string, err error) error {
	if err == nil {
		return nil
	}
	return &operationError{step: step, cause: err}
}

func transactionError(step string, err error) error {
	var safe *operationError
	if errors.As(err, &safe) {
		return safe
	}
	return seedError(step, err)
}
