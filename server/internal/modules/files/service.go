// Package files manages private, owner-scoped uploads and downloads.
package files

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

type Service struct {
	db       *store.Store
	ids      auditwrite.IDSource
	disk     *filestore.Store
	cfg      config.Upload
	prefix   string
	mu       sync.Mutex
	active   int
	reserved int64
}

func New(database *store.Store, ids auditwrite.IDSource, disk *filestore.Store, cfg config.Config) *Service {
	return &Service{db: database, ids: ids, disk: disk, cfg: cfg.Upload, prefix: "/" + cfg.HTTP.APIPrefix + "/file/download/"}
}

func apiError(code int, message string) error { return &httpx.APIError{Code: code, Message: message} }

func ownerID(id int64) pgtype.Int8 { return pgtype.Int8{Int64: id, Valid: true} }

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func canManageAll(a security.Actor) bool { return slices.Contains(a.Permissions, "file:manage-all") }

func (s *Service) page(ctx context.Context, a security.Actor, p httpx.PageRequest) (httpx.Page[record], error) {
	var out httpx.Page[record]
	if err := a.Require("file:view"); err != nil {
		return out, err
	}
	err := s.db.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
		total, err := q.FilesCount(ctx, db.FilesCountParams{ManageAll: canManageAll(a), OwnerID: a.ID})
		if err != nil {
			return err
		}
		rows, err := q.FilesList(ctx, db.FilesListParams{ManageAll: canManageAll(a), OwnerID: a.ID, PageSize: p.Limit(), PageOffset: p.Offset()})
		if err != nil {
			return err
		}
		list := make([]record, len(rows))
		for i, f := range rows {
			list[i] = response(f)
		}
		out = httpx.NewPage(p, total, list)
		return nil
	})
	return out, err
}

func (s *Service) download(ctx context.Context, a security.Actor, name string) (db.File, *os.File, error) {
	if err := a.Require("file:view"); err != nil {
		return db.File{}, nil, err
	}
	f, err := s.db.Queries().FilesByName(ctx, db.FilesByNameParams{FileName: name, OwnerID: a.ID, ManageAll: canManageAll(a)})
	if err != nil {
		return f, nil, adminform.Missing(err, "File")
	}
	stream, err := s.disk.Read(f.FileName)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil, apiError(404, "File not found")
	}
	return f, stream, err
}

func (s *Service) delete(ctx context.Context, a security.Actor, id int64) error {
	if err := a.Require("file:delete"); err != nil {
		return err
	}
	f, err := s.db.Queries().FilesSoftDelete(ctx, db.FilesSoftDeleteParams{ID: id, OwnerID: a.ID, ManageAll: canManageAll(a)})
	if err != nil {
		return adminform.Missing(err, "File")
	}
	return s.purge(ctx, f)
}

func (s *Service) purge(ctx context.Context, f db.File) error {
	if !filestore.Stored.MatchString(f.FileName) {
		return os.ErrInvalid
	}
	if err := s.disk.Remove(f.FileName); err != nil {
		return err
	}
	return s.db.Queries().FilesPurge(ctx, f.ID)
}

// A published object may outlive an uncertain commit. Only the orphan sweep
// can decide whether the name is safe to delete, under the same database lock.
func (s *Service) publish(ctx context.Context, q *db.Queries, owner int64, original string, upload pgtype.UUID, t *filestore.Temporary) (db.File, error) {
	id, err := s.ids.NextID()
	if err != nil {
		return db.File{}, err
	}
	name := filestore.StoredName(original)
	if err := lock(ctx, q, "file:"+name); err != nil {
		return db.File{}, err
	}
	if err = t.Publish(ctx, name); err != nil {
		return db.File{}, err
	}
	return q.FilesCreate(ctx, db.FilesCreateParams{
		ID: id, OriginalName: original, FileName: name, FileHash: text(t.Hash), MimeType: mimeType(original),
		Size: t.Size, Path: s.disk.Path(name), Url: s.prefix + name, UploadBy: ownerID(owner), UploadID: upload,
	})
}

func (s *Service) simple(ctx context.Context, owner int64, original string, t *filestore.Temporary) (record, error) {
	var f db.File
	err := s.db.WithTx(ctx, func(q *db.Queries) error {
		var err error
		f, err = s.publish(ctx, q, owner, original, pgtype.UUID{}, t)
		return err
	})
	return response(f), err
}
