package files

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/filestore"
)

type cursor struct {
	upload pgtype.UUID
	file   int64
	disk   filestore.Cursor
}

func (s *Service) Maintain(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(s.cfg.CleanupMS) * time.Millisecond)
	defer ticker.Stop()
	var after cursor
	defer after.disk.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.cleanup(ctx, &after); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "file cleanup incomplete, will retry")
			}
		}
	}
}

func (s *Service) cleanChunks(ctx context.Context, q *db.Queries, id pgtype.UUID, count int32) error {
	for i := int32(0); i < count; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.disk.Remove(filestore.ChunkName(id.String(), i)); err != nil {
			return err
		}
	}
	return q.FilesCleaned(ctx, id)
}

func (s *Service) cleanup(ctx context.Context, after *cursor) error {
	q := s.db.Queries()
	ids, err := q.FilesPendingCleanup(ctx, after.upload)
	if err != nil {
		return err
	}
	var failed error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		after.upload = id
		err = s.db.WithTx(ctx, func(tx *db.Queries) error {
			locked, err := tx.FilesTryLock(ctx, "upload:"+id.String())
			if err != nil || !locked {
				return err
			}
			u, err := tx.FilesUpload(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil || u.CleanedAt.Valid {
				return err
			}
			if u.Status != "COMPLETED" {
				if u.Status != "EXPIRED" && u.ExpiresAt.Time.After(time.Now()) {
					return nil
				}
				if err := tx.FilesExpire(ctx, id); err != nil {
					return err
				}
			}
			return s.cleanChunks(ctx, tx, id, u.ChunkTotal)
		})
		if err != nil {
			failed = err
		}
	}
	deleted, err := q.FilesDeleted(ctx, after.file)
	if err != nil {
		return err
	}
	for _, f := range deleted {
		if err := ctx.Err(); err != nil {
			return err
		}
		after.file = f.ID
		if err := s.purge(ctx, f); err != nil {
			failed = err
		}
	}
	return errors.Join(failed, s.sweep(ctx, &after.disk))
}

// Most old objects still have owners. Only lock apparent orphans, checking
// again after taking the same lock used to publish files and chunks.
func (s *Service) sweep(ctx context.Context, cursor *filestore.Cursor) error {
	now := time.Now()
	tempCutoff := now.Add(-time.Duration(s.cfg.TempTTL) * time.Second)
	var names []string
	var ids []pgtype.UUID
	candidates := make(map[string]pgtype.UUID)
	var failed error
	err := s.disk.Scan(ctx, cursor, func(name, upload string, temp bool, mtime time.Time) error {
		if temp {
			if mtime.Before(tempCutoff) {
				if err := s.disk.RemoveExpiredTemporary(name, tempCutoff); err != nil {
					failed = err
				}
			}
			return nil
		}
		if now.Sub(mtime) < time.Duration(s.cfg.SessionTTL)*time.Second {
			return nil
		}
		var id pgtype.UUID
		if upload != "" {
			if err := id.Scan(upload); err != nil {
				return err
			}
			ids = append(ids, id)
		} else {
			names = append(names, name)
		}
		candidates[name] = id
		return nil
	})
	if err != nil {
		return err
	}
	q := s.db.Queries()
	if len(names) > 0 {
		known, err := q.FilesKnownObjects(ctx, names)
		if err != nil {
			return err
		}
		for _, name := range known {
			delete(candidates, name)
		}
	}
	active := map[pgtype.UUID]bool{}
	if len(ids) > 0 {
		known, err := q.FilesKnownUploads(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range known {
			active[id] = true
		}
	}
	for name, id := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if active[id] {
			continue
		}
		resource := "file:" + name
		if id.Valid {
			resource = "upload:" + id.String()
		}
		err := s.db.WithTx(ctx, func(tx *db.Queries) error {
			ok, err := tx.FilesTryLock(ctx, resource)
			if err != nil || !ok {
				return err
			}
			if id.Valid {
				needed, err := tx.FilesNeedsChunks(ctx, id)
				if err != nil || needed {
					return err
				}
			} else {
				referenced, err := tx.FilesReferenced(ctx, name)
				if err != nil || !referenced.Valid || referenced.Bool {
					return err
				}
			}
			return s.disk.Remove(name)
		})
		if err != nil {
			failed = err
		}
	}
	return failed
}
