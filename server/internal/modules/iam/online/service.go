package online

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

type Service struct {
	store  *store.Store
	policy *security.Policy
}

func New(s *store.Store, policy *security.Policy) *Service {
	return &Service{store: s, policy: policy}
}

type Session struct {
	SessionID string `json:"sessionId"`
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	IP        string `json:"ip,omitempty"`
	LoginTime string `json:"loginTime"`
}

func (s *Service) List(ctx context.Context, query httpx.PageRequest) (httpx.Page[Session], error) {
	var total int64
	var rows []db.OnlineListRow
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := s.store.WithTxOptions(ctx, options, func(q *db.Queries) error {
		var err error
		total, err = q.OnlineCount(ctx)
		if err != nil {
			return err
		}
		rows, err = q.OnlineList(ctx, db.OnlineListParams{PageSize: query.Limit(), PageOffset: query.Offset()})
		return err
	})
	if err != nil {
		return httpx.Page[Session]{}, err
	}
	list := make([]Session, 0, len(rows))
	for _, row := range rows {
		list = append(list, Session{
			SessionID: row.ID.String(), UserID: strconv.FormatInt(row.UserID, 10), Username: row.Username,
			Email: row.Email, IP: row.Ip.String, LoginTime: httpx.ISO(row.CreatedAt.Time),
		})
	}
	return httpx.NewPage(query, total, list), nil
}

func (s *Service) Kickout(ctx context.Context, actor security.Actor, id uuid.UUID) error {
	sid := pgtype.UUID{Bytes: id, Valid: true}
	owner, err := s.store.Queries().OnlineSessionOwner(ctx, sid)
	if errors.Is(err, pgx.ErrNoRows) {
		current, err := s.policy.Scope(ctx, actor)
		if err != nil {
			return err
		}
		return current.Require("online:kickout")
	}
	if err != nil {
		return err
	}
	targets := security.Targets{UserIDs: []int64{owner}, SessionIDs: []string{id.String()}}
	return s.policy.Run(ctx, actor, "online:kickout", targets, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		_, err := db.New(tx).AuthRevokeSession(ctx, db.AuthRevokeSessionParams{ID: sid, UserID: owner, Reason: "kickout"})
		return auditwrite.Event{Module: "auth", Action: "kickout", TargetID: id.String()}, err
	})
}
