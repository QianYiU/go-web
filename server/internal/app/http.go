package app

import (
	"log/slog"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/audit"
	"go-web/server/internal/modules/home"
	"go-web/server/internal/modules/iam/auth"
	"go-web/server/internal/modules/iam/permission"
	"go-web/server/internal/modules/organization/department"
	"go-web/server/internal/modules/organization/position"
	"go-web/server/internal/modules/system/dictionary"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/health"
)

// Router is shared by the API command and route inventory tests.
func (a *App) Router(cfg config.Config, check health.Check) (*gin.Engine, error) {
	if err := cfg.PrepareAPI(); err != nil {
		return nil, err
	}
	sessions := auth.New(cfg, a.Store, a.Accounts, a.Policy, a.Passwords, a.Audit, a.IDs, a.Cache)
	return api.NewRouter(cfg, api.Dependencies{
		CheckDatabase: check, Logger: slog.Default(), Limiter: a.Cache, Authenticate: sessions.Authenticate, Audit: a.Audit,
		Health: health.New(check, health.Redis(a.Cache), a.IDs.Status),
	}, home.Register, sessions.Register, a.Roles.Register,
		permission.New(a.Store, a.Policy, a.IDs).Register,
		department.New(a.Store, a.Policy, a.IDs).Register,
		position.New(a.Store, a.Policy, a.IDs).Register,
		dictionary.New(a.Store, a.Policy, a.IDs).Register,
		a.Configs.Register, audit.New(a.Store, a.Policy, a.IDs).Register)
}
