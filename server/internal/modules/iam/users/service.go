package users

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

type Service struct {
	store    *store.Store
	policy   *security.Policy
	accounts *account.Service
}

func New(s *store.Store, policy *security.Policy, accounts *account.Service) *Service {
	return &Service{store: s, policy: policy, accounts: accounts}
}

type Response struct {
	account.Profile
	AllowedActions []string `json:"allowedActions"`
}

func (s *Service) List(ctx context.Context, actor security.Actor, query httpx.PageRequest, keyword string) (httpx.Page[Response], error) {
	var total int64
	var rows []db.User
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := s.store.WithTxOptions(ctx, options, func(q *db.Queries) error {
		var err error
		total, err = q.UsersCount(ctx, keyword)
		if err != nil {
			return err
		}
		rows, err = q.UsersList(ctx, db.UsersListParams{Keyword: keyword, PageSize: query.Limit(), PageOffset: query.Offset()})
		return err
	})
	if err != nil {
		return httpx.Page[Response]{}, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	actions, err := s.policy.ActionsForMany(ctx, actor, security.User, ids)
	if err != nil {
		return httpx.Page[Response]{}, err
	}
	list := make([]Response, 0, len(rows))
	for _, row := range rows {
		list = append(list, userResponse(account.ProfileFromUser(row), actions[row.ID]))
	}
	return httpx.NewPage(query, total, list), nil
}

func (s *Service) Get(ctx context.Context, actor security.Actor, id int64) (Response, error) {
	profile, err := s.accounts.Profile(ctx, id)
	if err != nil {
		return Response{}, err
	}
	actions, err := s.policy.ActionsForMany(ctx, actor, security.User, []int64{id})
	if err != nil {
		return Response{}, err
	}
	return userResponse(profile, actions[id]), nil
}

func userResponse(profile account.Profile, actions []string) Response {
	if actions == nil {
		actions = []string{}
	}
	return Response{Profile: profile, AllowedActions: actions}
}

func (s *Service) Update(ctx context.Context, actor security.Actor, id int64, input UpdateInput) (account.Profile, error) {
	var updated db.User
	disabling := input.Status != nil && *input.Status == 0
	targets := security.Targets{UserIDs: []int64{id}, RevokeAll: disabling, ProhibitSelf: disabling}
	err := s.policy.Run(ctx, actor, "user:update", targets, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		row, err := q.AccountByID(ctx, id)
		if err != nil {
			return auditwrite.Event{}, err
		}
		fields, err := input.apply(row)
		if err != nil {
			return auditwrite.Event{}, err
		}
		if disabling {
			if err := security.AssertCanDisableUser(ctx, tx, id); err != nil {
				return auditwrite.Event{}, err
			}
		}
		updated, err = q.UsersUpdate(ctx, fields)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.ConstraintName == "users_dept_id_departments_id_fk" {
				return auditwrite.Event{}, adminform.Invalid("deptId", "Department not found")
			}
			return auditwrite.Event{}, account.IdentityConflict(err)
		}
		if disabling {
			if err := account.RevokeSessions(ctx, tx, id, "user-disabled"); err != nil {
				return auditwrite.Event{}, err
			}
		}
		return auditwrite.Event{Module: "users", Action: "update", TargetID: strconv.FormatInt(id, 10), Detail: input.auditDetail()}, nil
	})
	if err != nil {
		return account.Profile{}, err
	}
	return account.ProfileFromUser(updated), nil
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, id int64) error {
	targets := security.Targets{UserIDs: []int64{id}, RevokeAll: true, ProhibitSelf: true}
	return s.policy.Run(ctx, actor, "user:delete", targets, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		if err := security.AssertCanDisableUser(ctx, tx, id); err != nil {
			return auditwrite.Event{}, err
		}
		if err := db.New(tx).UsersDisable(ctx, id); err != nil {
			return auditwrite.Event{}, err
		}
		return auditwrite.Event{Module: "users", Action: "delete", TargetID: strconv.FormatInt(id, 10)},
			account.RevokeSessions(ctx, tx, id, "user-deleted")
	})
}
