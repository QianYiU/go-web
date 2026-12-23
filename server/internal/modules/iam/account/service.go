// Package account owns identity lookups, registration and credential changes.
package account

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/identity"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
)

type Passwords interface {
	Hash(context.Context, string) (string, error)
	Verify(context.Context, string, string) (bool, error)
}

type Service struct {
	store     *store.Store
	ids       auditwrite.IDSource
	passwords Passwords
	audit     *auditwrite.Writer
}

func New(s *store.Store, ids auditwrite.IDSource, passwords Passwords, audit *auditwrite.Writer) *Service {
	return &Service{s, ids, passwords, audit}
}

func (s *Service) Lookup(ctx context.Context, email, username string) (Credential, error) {
	var user db.User
	var err error
	if email != "" {
		normalized, ok := identity.NormalizeEmail(email)
		if !ok {
			return Credential{}, invalid("email", "Invalid email format")
		}
		user, err = s.store.Queries().AccountByEmail(ctx, normalized)
	} else {
		if !identity.ValidUsername(username) {
			return Credential{}, invalid("username", "Invalid username")
		}
		user, err = s.store.Queries().AccountByUsername(ctx, username)
	}
	if err != nil {
		return Credential{}, err
	}
	return Credential{ID: user.ID, Username: user.Username, Status: user.Status, PasswordHash: user.PasswordHash}, nil
}

func invalid(field, message string) error {
	return &httpx.APIError{Code: http.StatusBadRequest, Message: "Validation failed",
		Errors: []httpx.FieldError{{Field: field, Message: message}}}
}

func passwordError(err error) error {
	if errors.Is(err, password.ErrBusy) {
		return &httpx.APIError{Code: http.StatusServiceUnavailable, Message: password.ErrBusy.Error()}
	}
	return err
}

func registrationAllowed(enabled bool, err error) error {
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Registration policy unavailable"}
	}
	if !enabled || err != nil {
		return &httpx.APIError{Code: http.StatusForbidden, Message: "Registration is disabled"}
	}
	return nil
}

// Register checks the switch before doing expensive work and locks it again
// before insertion. A concurrent disable therefore takes effect at commit.
func (s *Service) Register(ctx context.Context, input Registration) (Profile, error) {
	args, err := s.prepare(ctx, input, true)
	if err != nil {
		return Profile{}, err
	}
	var user db.User
	err = s.store.WithTxScope(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(q *db.Queries, tx pgx.Tx) error {
		if err := registrationAllowed(q.AccountLockRegistration(ctx)); err != nil {
			return err
		}
		user, err = s.insert(ctx, q, args)
		if err != nil {
			return err
		}
		return s.audit.Security(ctx, tx, auditwrite.Identity{}, auditwrite.Event{Module: "users", Action: "register", TargetID: strconv.FormatInt(user.ID, 10)})
	})
	if err != nil {
		return Profile{}, err
	}
	return ProfileFromUser(user), nil
}

func (s *Service) prepare(ctx context.Context, input Registration, checkSwitch bool) (db.AccountInsertParams, error) {
	email, ok := identity.NormalizeEmail(input.Email)
	if !ok {
		return db.AccountInsertParams{}, invalid("email", "Invalid email format")
	}
	if !identity.ValidUsername(input.Username) {
		return db.AccountInsertParams{}, invalid("username", "Invalid username")
	}
	if err := password.Validate(input.Password); err != nil {
		return db.AccountInsertParams{}, invalid("password", err.Error())
	}
	q := s.store.Queries()
	if checkSwitch {
		if err := registrationAllowed(q.AccountRegistrationEnabled(ctx)); err != nil {
			return db.AccountInsertParams{}, err
		}
	}
	taken, err := q.AccountConflicts(ctx, db.AccountConflictsParams{Email: email, Username: input.Username})
	if err != nil {
		return db.AccountInsertParams{}, err
	}
	if taken.EmailTaken {
		return db.AccountInsertParams{}, &httpx.APIError{Code: http.StatusConflict, Message: "Email already exists"}
	}
	if taken.UsernameTaken {
		return db.AccountInsertParams{}, &httpx.APIError{Code: http.StatusConflict, Message: "Username already exists"}
	}
	hash, err := s.passwords.Hash(ctx, input.Password)
	if err != nil {
		return db.AccountInsertParams{}, passwordError(err)
	}
	return db.AccountInsertParams{Email: email, Username: input.Username, PasswordHash: hash}, nil
}

func IdentityConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName != "users_pkey" {
		return &httpx.APIError{Code: http.StatusConflict, Message: "Email or username already exists"}
	}
	return err
}

func (s *Service) insert(ctx context.Context, q *db.Queries, args db.AccountInsertParams) (db.User, error) {
	id, err := s.ids.NextID()
	if err != nil {
		return db.User{}, err
	}
	if id <= 0 {
		return db.User{}, errors.New("invalid account ID")
	}
	args.ID = id
	u, err := q.AccountInsert(ctx, args)
	return u, IdentityConflict(err)
}

// Create is the protected alternative to self-registration for A2.
func (s *Service) Create(ctx context.Context, actor security.Actor, input Registration) (Profile, error) {
	args, err := s.prepare(ctx, input, false)
	if err != nil {
		return Profile{}, err
	}
	var user db.User
	err = security.New(s.store, s.audit).Run(ctx, actor, "user:create", security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		user, err = s.insert(ctx, db.New(tx), args)
		return auditwrite.Event{Module: "users", Action: "create", TargetID: strconv.FormatInt(user.ID, 10)}, err
	})
	if err != nil {
		return Profile{}, err
	}
	return ProfileFromUser(user), nil
}
