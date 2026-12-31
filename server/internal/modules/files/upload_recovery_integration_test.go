package files

import (
	"errors"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/platform/store"
)

func interruptedChunk(t *testing.T, disk *filestore.Store, chunk, data string) string {
	t.Helper()
	temporary := disk.Path("temp-" + uuid.NewString())
	if err := os.WriteFile(temporary, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(temporary, chunk); err != nil {
		t.Fatal(err)
	}
	return temporary
}

func TestRecoverInterruptedChunkDuringSweep(t *testing.T) {
	s, pool := newFiles(t)
	ctx := t.Context()
	d := declare("abc")
	d.id = start(t, s, d)
	chunk := s.disk.Path(filestore.ChunkName(d.id.String(), 0))
	temporary := interruptedChunk(t, s.disk, chunk, "abc")
	old := time.Now().Add(-time.Duration(s.cfg.SessionTTL+1) * time.Second)
	if err := os.Chtimes(temporary, old, old); err != nil {
		t.Fatal(err)
	}
	disk, err := filestore.Open(s.cfg.Directory)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	maintenance := New(store.New(pool), s.ids, disk, config.Config{Upload: s.cfg})
	var cursor filestore.Cursor
	defer cursor.Close()
	done := make(chan error, 1)
	go func() { done <- maintenance.sweep(ctx, &cursor) }()
	check, err := s.check(ctx, 1, d)
	if sweepErr := <-done; sweepErr != nil {
		t.Fatal(sweepErr)
	}
	if err != nil || !slices.Equal(check.Uploaded, []int32{0}) {
		t.Fatal("chunk was not available during the sweep", check, err)
	}
	if _, err := os.Lstat(temporary); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("temporary link remains after the sweep", err)
	}
	if data, err := os.ReadFile(chunk); err != nil || string(data) != "abc" {
		t.Fatal("sweep changed the active chunk", string(data), err)
	}
}

func TestRecoverInterruptedUploads(t *testing.T) {
	for _, entry := range []string{"progress", "identical retry", "conflicting retry", "merge"} {
		t.Run(entry, func(t *testing.T) {
			s, pool := newFiles(t)
			ctx := t.Context()
			d := declare("abcde")
			d.id = start(t, s, d)
			chunk := s.disk.Path(filestore.ChunkName(d.id.String(), 0))
			temporary := interruptedChunk(t, s.disk, chunk, "abc")
			tail := interruptedChunk(t, s.disk, s.disk.Path(filestore.ChunkName(d.id.String(), 1)), "de")
			original, err := os.Lstat(chunk)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.disk.Close(); err != nil {
				t.Fatal(err)
			}
			disk, err := filestore.Open(s.cfg.Directory)
			if err != nil {
				t.Fatal(err)
			}
			defer disk.Close()
			s = New(store.New(pool), s.ids, disk, config.Config{Upload: s.cfg, HTTP: config.HTTP{APIPrefix: "api"}})

			switch entry {
			case "progress":
				_, err := s.check(ctx, 2, d)
				expectCode(t, err, 403)
				if _, err := os.Lstat(temporary); err != nil {
					t.Fatal("unauthorized check removed the temporary name", err)
				}
				check, err := s.check(ctx, 1, d)
				if err != nil || !slices.Equal(check.Uploaded, []int32{0, 1}) {
					t.Fatal("interrupted chunks were missing from progress", check, err)
				}
			case "identical retry":
				if err := s.chunk(ctx, 1, d.id, 0, tempData(t, s, "abc")); err != nil {
					t.Fatal("identical retry failed", err)
				}
			case "conflicting retry":
				expectCode(t, s.chunk(ctx, 1, d.id, 0, tempData(t, s, "xyz")), 409)
			}
			if entry != "merge" {
				if _, err := os.Lstat(temporary); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("temporary link remains", err)
				}
				current, err := os.Lstat(chunk)
				if err != nil || !os.SameFile(original, current) {
					t.Fatal("original chunk was replaced", err)
				}
			}
			file, err := s.merge(ctx, 1, d.id)
			if err != nil {
				t.Fatal("merge failed", err)
			}
			for _, path := range []string{temporary, tail} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("temporary link remains after merge", err)
				}
			}
			r, err := disk.Read(file.FileName)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			data, err := io.ReadAll(r)
			if err != nil || string(data) != "abcde" {
				t.Fatal("merged file differs from the verified declaration", string(data), err)
			}
		})
	}
}
