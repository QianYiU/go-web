package files

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type ids struct{ n atomic.Int64 }

func (i *ids) NextID() (int64, error) { return 100000 + i.n.Add(1), nil }

func newFiles(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO users(id,email,username,password_hash) VALUES (1,'one@example.org','one','unused'),(2,'two@example.org','two','unused')`); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Upload.ChunkSize = 3
	cfg.Upload.Directory = t.TempDir()
	disk, err := filestore.Open(cfg.Upload.Directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { disk.Close() })
	return New(store.New(pool), new(ids), disk, cfg), pool
}

func tempData(t *testing.T, s *Service, data string) *filestore.Temporary {
	t.Helper()
	f, err := s.disk.Stage(t.Context(), 100, func(w io.Writer) error { _, err := io.WriteString(w, data); return err })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Discard)
	return f
}

func expectCode(t *testing.T, err error, status int) {
	t.Helper()
	if err == nil || httpx.FromError(err, false).Code != status {
		t.Fatalf("want %d, got %v", status, err)
	}
}

func declare(data string) declaration {
	return declaration{name: "test.txt", hash: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), size: int32(len(data))}
}

func start(t *testing.T, s *Service, d declaration) pgtype.UUID {
	t.Helper()
	result, err := s.check(t.Context(), 1, d)
	if err != nil || !result.NeedUpload {
		t.Fatal(result, err)
	}
	id, err := parseUploadID(result.UploadID)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestResumePrivateFilesAndIntegrity(t *testing.T) {
	s, pool := newFiles(t)
	ctx := t.Context()
	d := declare("abcde")
	d.id = start(t, s, d)
	_, err := s.check(ctx, 2, d)
	expectCode(t, err, 403)
	_, err = s.merge(ctx, 2, d.id)
	expectCode(t, err, 403)
	wrong := d
	wrong.name = "changed"
	_, err = s.check(ctx, 1, wrong)
	expectCode(t, err, 409)
	expectCode(t, s.chunk(ctx, 2, d.id, 0, tempData(t, s, "abc")), 403)
	expectCode(t, s.chunk(ctx, 1, d.id, 2, tempData(t, s, "de")), 400)
	expectCode(t, s.chunk(ctx, 1, d.id, 1, tempData(t, s, "abc")), 400)
	if err := s.chunk(ctx, 1, d.id, 1, tempData(t, s, "de")); err != nil {
		t.Fatal(err)
	}
	// Reopen the volume without retaining any in-memory upload state.
	disk, err := filestore.Open(s.cfg.Directory)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	s = New(store.New(pool), s.ids, disk, config.Config{Upload: s.cfg, HTTP: config.HTTP{APIPrefix: "api"}})
	resume, err := s.check(ctx, 1, d)
	if err != nil || len(resume.Uploaded) != 1 || resume.Uploaded[0] != 1 {
		t.Fatal(resume, err)
	}
	if err := s.chunk(ctx, 1, d.id, 0, tempData(t, s, "abc")); err != nil {
		t.Fatal(err)
	}
	f, err := s.merge(ctx, 1, d.id)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.check(ctx, 1, d)
	if err != nil || result.NeedUpload || result.File.ID != f.ID {
		t.Fatal(result, err)
	}
	d.id = pgtype.UUID{}
	other, err := s.check(ctx, 2, d)
	if err != nil || !other.NeedUpload {
		t.Fatal(other, err)
	}
	_, _, err = s.download(ctx, security.Actor{ID: 1, Permissions: []string{"file:manage-all"}}, f.FileName)
	expectCode(t, err, 403)
	actor := security.Actor{ID: 2, Permissions: []string{"file:view", "file:delete"}}
	_, _, err = s.download(ctx, actor, f.FileName)
	expectCode(t, err, 404)
	expectCode(t, s.delete(ctx, actor, 100001), 404)
	actor.Permissions = append(actor.Permissions, "file:manage-all")
	_, r, err := s.download(ctx, actor, f.FileName)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	r.Close()
	if err != nil || string(data) != "abcde" {
		t.Fatal(err)
	}
	if err := os.Truncate(s.disk.Path(f.FileName), 1); err != nil {
		t.Fatal(err)
	}
	if check, err := s.check(ctx, 1, d); err != nil || !check.NeedUpload {
		t.Fatal("reused truncated object", err)
	}
	if err := s.delete(ctx, actor, 100001); err != nil {
		t.Fatal(err)
	}
	bad := start(t, s, declare("abc"))
	if err := s.chunk(ctx, 1, bad, 0, tempData(t, s, "bad")); err != nil {
		t.Fatal(err)
	}
	_, err = s.merge(ctx, 1, bad)
	expectCode(t, err, 400)
	_, err = s.merge(ctx, 1, bad)
	expectCode(t, err, 409)
}

func TestSessionQuotaAndSweep(t *testing.T) {
	s, pool := newFiles(t)
	ctx := t.Context()
	s.cfg.MaxSessions = 1
	var group sync.WaitGroup
	results := make(chan error, 8)
	for range cap(results) {
		group.Go(func() { _, err := s.check(ctx, 1, declare("abc")); results <- err })
	}
	group.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			expectCode(t, err, 409)
		}
	}
	if successes != 1 {
		t.Fatal("session quota", successes)
	}
	var id pgtype.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM file_uploads").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := s.chunk(ctx, 1, id, 0, tempData(t, s, "abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE file_uploads SET expires_at=now()-interval '1 day'`); err != nil {
		t.Fatal(err)
	}
	_, err := s.merge(ctx, 1, id)
	expectCode(t, err, 409)
	f, err := s.simple(ctx, 1, "file.txt", tempData(t, s, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE files SET deleted_at=now()"); err != nil {
		t.Fatal(err)
	}
	live, err := s.simple(ctx, 1, "keep.txt", tempData(t, s, "keep"))
	if err != nil {
		t.Fatal(err)
	}
	orphans := []string{filestore.StoredName("orphan"), "temp-" + uuid.NewString(), filestore.ChunkName(uuid.NewString(), 0)}
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range append(orphans, live.FileName) {
		path := s.disk.Path(name)
		if name != live.FileName {
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.cleanup(ctx, new(cursor)); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(orphans, f.FileName, filestore.ChunkName(id.String(), 0)) {
		if _, err := os.Stat(s.disk.Path(name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("not cleaned", name, err)
		}
	}
	if _, err := os.Stat(s.disk.Path(live.FileName)); err != nil {
		t.Fatal("removed live file", err)
	}
	var valid bool
	if err := pool.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(cleaned_at IS NOT NULL AND status='EXPIRED') AND (SELECT count(*) FROM files)=1 FROM file_uploads`).Scan(&valid); err != nil || !valid {
		t.Fatal("cleanup state", err)
	}
}

func TestStableFilePage(t *testing.T) {
	s, pool := newFiles(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO files(id,original_name,file_name,mime_type,size,path,url,upload_by)
 SELECT i,'test',i::text,'text/plain',1,'/private','/file',1+i%2 FROM generate_series(1,20000) i`); err != nil {
		t.Fatal(err)
	}
	actor := security.Actor{ID: 1, Permissions: []string{"file:view"}}
	for _, tc := range []struct {
		page, first, last string
		total             int64
	}{{"1", "20000", "19802", 10000}, {"100", "200", "2", 10000}, {"201", "", "", 20000}, {"200", "100", "1", 20000}} {
		if tc.total == 20000 {
			actor.Permissions = append(actor.Permissions, "file:manage-all")
		}
		p, err := httpx.ParsePage(url.Values{"page": {tc.page}, "pageSize": {"100"}})
		if err != nil {
			t.Fatal(err)
		}
		page, err := s.page(ctx, actor, p)
		if err != nil || page.Total != tc.total || page.List == nil {
			t.Fatal(err, page.Total)
		}
		if tc.first == "" {
			if len(page.List) != 0 {
				t.Fatal("nonempty page")
			}
			continue
		}
		if len(page.List) != 100 || page.List[0].ID != tc.first || page.List[99].ID != tc.last {
			t.Fatal("unstable page", tc.page)
		}
	}
}

// Simulate a lost transaction by closing only this test's own physical
// connection while a merge holds the upload lock.
func TestUploadLockLoss(t *testing.T) {
	s, pool := newFiles(t)
	ctx := t.Context()
	id := start(t, s, declare("abc"))
	if err := s.chunk(ctx, 1, id, 0, tempData(t, s, "abc")); err != nil {
		t.Fatal(err)
	}
	err := s.db.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		if err := lock(ctx, q, "upload:"+id.String()); err != nil {
			t.Fatal(err)
		}
		_, err := s.merge(ctx, 1, id)
		expectCode(t, err, 409)
		if err := tx.Conn().Close(ctx); err != nil {
			t.Fatal(err)
		}
		_, err = s.publish(ctx, q, 1, "lost.txt", id, tempData(t, s, "abc"))
		return err
	})
	if err == nil {
		t.Fatal("published without lock")
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM files").Scan(&n); err != nil || n != 0 {
		t.Fatal(err, n)
	}
	if _, err := s.merge(ctx, 1, id); err != nil {
		t.Fatal(err)
	}
}
