package files

import (
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func lock(ctx context.Context, q *db.Queries, key string) error {
	ok, err := q.FilesTryLock(ctx, key)
	if err != nil {
		return err
	}
	if !ok {
		return apiError(409, "Upload is being processed; retry shortly")
	}
	return nil
}

// Keep the lock, row checks and completion on one physical connection.
// Losing it makes subsequent publication/commit impossible.
func (s *Service) withUpload(ctx context.Context, owner int64, id pgtype.UUID, fn func(*db.Queries, db.FileUpload) error) error {
	return s.db.WithTx(ctx, func(q *db.Queries) error {
		if err := lock(ctx, q, "upload:"+id.String()); err != nil {
			return err
		}
		u, err := q.FilesUpload(ctx, id)
		if err != nil {
			return adminform.Missing(err, "Upload session")
		}
		if u.UserID != owner {
			return apiError(403, "Upload belongs to another user")
		}
		if u.Status == "EXPIRED" || u.Status != "COMPLETED" && !u.ExpiresAt.Time.After(time.Now()) {
			return apiError(409, "Upload session expired; start a new upload")
		}
		return fn(q, u)
	})
}

func completed(ctx context.Context, q *db.Queries, u db.FileUpload) (db.File, error) {
	f, err := q.FilesByUpload(ctx, u.ID)
	if err != nil {
		return f, adminform.Missing(err, "File")
	}
	if f.UploadBy != ownerID(u.UserID) || u.FileID != ownerID(f.ID) {
		return f, apiError(404, "Completed file no longer exists")
	}
	return f, nil
}

func (s *Service) check(ctx context.Context, owner int64, d declaration) (checkResult, error) {
	var out checkResult
	if int(d.size) > s.cfg.MaxFileSize {
		return out, apiError(413, "File exceeds upload size limit")
	}
	if d.id.Valid {
		err := s.withUpload(ctx, owner, d.id, func(q *db.Queries, u db.FileUpload) error {
			if !d.matches(u) {
				return apiError(409, "Upload declaration does not match session")
			}
			if u.Status == "COMPLETED" {
				f, err := completed(ctx, q, u)
				if err != nil {
					return err
				}
				out = reused(f, u.ID.String())
				return nil
			}
			u, err := s.extend(ctx, q, u.ID)
			if err != nil {
				return err
			}
			out = progress(u)
			if err := s.recoverChunks(ctx, u, 0, u.ChunkTotal); err != nil {
				return err
			}
			for i := int32(0); i < u.ChunkTotal; i++ {
				if err := ctx.Err(); err != nil {
					return err
				}
				valid, err := s.disk.HasSize(filestore.ChunkName(out.UploadID, i), chunkBytes(u, i))
				if err != nil {
					return err
				}
				if valid {
					out.Uploaded = append(out.Uploaded, i)
				}
			}
			return nil
		})
		return out, err
	}
	candidates, err := s.db.Queries().FilesVerified(ctx, db.FilesVerifiedParams{UploadBy: ownerID(owner), FileHash: text(d.hash), Size: d.size})
	if err != nil {
		return out, err
	}
	for _, f := range candidates {
		ok, err := s.disk.HasSize(f.FileName, d.size)
		if err != nil {
			return out, err
		}
		if ok {
			return reused(f, ""), nil
		}
	}
	err = s.db.WithTx(ctx, func(q *db.Queries) error {
		if err := q.FilesLockOwner(ctx, strconv.FormatInt(owner, 10)); err != nil {
			return err
		}
		n, err := q.FilesActive(ctx, owner)
		if err != nil {
			return err
		}
		if n >= int64(s.cfg.MaxSessions) {
			return apiError(409, "Too many unfinished uploads")
		}
		size := int32(s.cfg.ChunkSize)
		u, err := q.FilesStart(ctx, db.FilesStartParams{ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, UserID: owner, FileName: d.name, FileHash: d.hash, FileSize: d.size, ChunkSize: size, ChunkTotal: 1 + (d.size-1)/size, Ttl: int32(s.cfg.SessionTTL)})
		if err != nil {
			return err
		}
		out = progress(u)
		return nil
	})
	return out, err
}

func progress(u db.FileUpload) checkResult {
	return checkResult{NeedUpload: true, UploadID: u.ID.String(), ChunkSize: u.ChunkSize, ChunkTotal: u.ChunkTotal, ExpiresAt: httpx.ISO(u.ExpiresAt.Time), Uploaded: []int32{}}
}

func (s *Service) extend(ctx context.Context, q *db.Queries, id pgtype.UUID) (db.FileUpload, error) {
	return q.FilesExtend(ctx, db.FilesExtendParams{ID: id, Ttl: int32(s.cfg.SessionTTL)})
}

func (s *Service) recoverChunks(ctx context.Context, u db.FileUpload, first, end int32) error {
	return s.disk.RecoverChunks(ctx, u.ID.String(), first, end, func(i int32) int32 { return chunkBytes(u, i) })
}

func (s *Service) chunk(ctx context.Context, owner int64, id pgtype.UUID, index int32, t *filestore.Temporary) error {
	return s.withUpload(ctx, owner, id, func(q *db.Queries, u db.FileUpload) error {
		if u.Status != "OPEN" {
			return apiError(409, "Upload is no longer accepting chunks")
		}
		if index < 0 || index >= u.ChunkTotal {
			return apiError(400, "Invalid chunk index")
		}
		if t.Size != chunkBytes(u, index) {
			return apiError(400, "Chunk size does not match upload specification")
		}
		if err := s.recoverChunks(ctx, u, index, index+1); err != nil {
			return err
		}
		// Verify the lock connection immediately before the immutable link.
		// A conflicting retry rolls back the TTL extension as well.
		if _, err := s.extend(ctx, q, id); err != nil {
			return err
		}
		err := t.Publish(ctx, filestore.ChunkName(id.String(), index))
		if errors.Is(err, filestore.ErrConflict) {
			return apiError(409, "A different chunk already exists at this index")
		}
		return err
	})
}

func (s *Service) merge(ctx context.Context, owner int64, id pgtype.UUID) (record, error) {
	var f db.File
	var invalid bool
	var count int32
	err := s.withUpload(ctx, owner, id, func(q *db.Queries, u db.FileUpload) error {
		if u.Status == "COMPLETED" {
			var err error
			f, err = completed(ctx, q, u)
			return err
		}
		release, err := s.acquire(int64(u.FileSize))
		if err != nil {
			return err
		}
		defer release()
		t, err := s.disk.Stage(ctx, int64(u.FileSize), func(w io.Writer) error {
			checked := time.Now()
			if err := s.recoverChunks(ctx, u, 0, u.ChunkTotal); err != nil {
				return err
			}
			for i := int32(0); i < u.ChunkTotal; i++ {
				if time.Since(checked) >= time.Second {
					if err := q.CheckDatabase(ctx); err != nil {
						return err
					}
					checked = time.Now()
				}
				if err := s.disk.CopyChunk(ctx, w, filestore.ChunkName(id.String(), i), chunkBytes(u, i)); err != nil {
					return err
				}
			}
			return nil
		})
		if errors.Is(err, os.ErrNotExist) {
			return apiError(400, "Upload is missing chunks")
		}
		if err != nil && !errors.Is(err, filestore.ErrIntegrity) {
			return err
		}
		defer t.Discard()
		if err != nil || t.Size != u.FileSize || t.Hash != u.FileHash {
			invalid = true
			return q.FilesExpire(ctx, id)
		}
		f, err = s.publish(ctx, q, owner, u.FileName, id, t)
		if err != nil {
			return err
		}
		count = u.ChunkTotal
		return q.FilesFinish(ctx, db.FilesFinishParams{ID: id, FileID: ownerID(f.ID), StoredName: text(f.FileName)})
	})
	if err != nil {
		return record{}, err
	}
	if invalid {
		return record{}, apiError(400, "File size or SHA-256 digest does not match")
	}
	// No new chunks can be accepted after commit. Periodic maintenance retries
	// if post-commit cleanup is interrupted.
	if count > 0 {
		_ = s.cleanChunks(ctx, s.db.Queries(), id, count)
	}
	return response(f), nil
}
