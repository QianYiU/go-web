package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/audit"
	"go-web/server/internal/modules/files"
	"go-web/server/internal/modules/home"
	"go-web/server/internal/modules/iam/auth"
	"go-web/server/internal/modules/iam/menu"
	"go-web/server/internal/modules/iam/online"
	"go-web/server/internal/modules/iam/passwordreset"
	"go-web/server/internal/modules/iam/permission"
	"go-web/server/internal/modules/iam/users"
	"go-web/server/internal/modules/organization/department"
	"go-web/server/internal/modules/organization/position"
	"go-web/server/internal/modules/scheduler/definition"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/modules/system/dictionary"
	"go-web/server/internal/modules/system/notice"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/platform/health"
	"go-web/server/openapi"
)

// Router is shared by the API command and route inventory tests.
func (a *App) Router(cfg config.Config, check health.Check) (*gin.Engine, error) {
	if err := cfg.PrepareAPI(); err != nil {
		return nil, err
	}
	// Inventory tests construct an empty App. Only a live API owns a
	// private volume and a cleanup loop, never the mail worker or seed.
	if a.Store != nil && a.uploads == nil {
		disk, err := filestore.Open(cfg.Upload.Directory)
		if err != nil {
			return nil, errors.New("cannot open private upload directory")
		}
		a.uploads = disk
	}
	uploads := files.New(a.Store, a.IDs, a.uploads, cfg)
	if a.uploads != nil && a.stopUploads == nil {
		ctx, cancel := context.WithCancel(context.Background())
		a.stopUploads = cancel
		a.uploadsDone = make(chan struct{})
		go func() {
			defer close(a.uploadsDone)
			uploads.Maintain(ctx)
		}()
	}
	sessions := auth.New(cfg, a.Store, a.Accounts, a.Policy, a.Passwords, a.Audit, a.IDs, a.Cache)
	router, err := api.NewRouter(cfg, api.Dependencies{
		CheckDatabase: check, Logger: slog.Default(), Limiter: a.Cache, Authenticate: sessions.Authenticate, Audit: a.Audit,
		Health: health.New(check, health.Redis(a.Cache), a.IDs.Status),
	}, home.Register, sessions.Register, a.Roles.Register,
		users.New(a.Store, a.Policy, a.Accounts).Register,
		online.New(a.Store, a.Policy).Register,
		passwordreset.New(a.Accounts, a.Cache, a.ResetSender, cfg.JWT.RefreshSecret).Register,
		menu.New(a.Store, a.Policy, a.IDs).Register,
		notice.New(a.Store, a.IDs).Register,
		uploads.Register,
		definition.New(a.Store, a.IDs).Register,
		run.New(a.Store).Register,
		permission.New(a.Store, a.Policy, a.IDs).Register,
		department.New(a.Store, a.Policy, a.IDs).Register,
		position.New(a.Store, a.Policy, a.IDs).Register,
		dictionary.New(a.Store, a.Policy, a.IDs).Register,
		a.Configs.Register, audit.New(a.Store, a.Policy, a.IDs).Register)
	if err != nil {
		return nil, err
	}
	if err := openapi.Register(router, cfg.HTTP.SwaggerEnabled, cfg.HTTP.APIPrefix, health.Version); err != nil {
		return nil, err
	}
	return router, nil
}
