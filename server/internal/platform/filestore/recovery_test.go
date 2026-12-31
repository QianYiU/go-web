package filestore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func recoveryStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func linkedChunk(t *testing.T, s *Store, id, temporary string) os.FileInfo {
	t.Helper()
	if err := os.WriteFile(temporary, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	name := s.Path(ChunkName(id, 0))
	if err := os.Link(temporary, name); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func assertChunk(t *testing.T, s *Store, id string, original os.FileInfo, links uint64) {
	t.Helper()
	name := s.Path(ChunkName(id, 0))
	info, err := os.Lstat(name)
	if err != nil || !os.SameFile(info, original) || linkCount(info) != links {
		t.Fatal("unexpected chunk inode or link count", info, err)
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "abc" {
		t.Fatal("chunk content changed", string(data), err)
	}
}

func TestRecoveryRejectsUnverifiedLinks(t *testing.T) {
	for _, tc := range []string{"outside root", "below root", "invalid temporary name", "three links", "wrong size", "symlink"} {
		t.Run(tc, func(t *testing.T) {
			s := recoveryStore(t)
			id := uuid.NewString()
			name := ChunkName(id, 0)
			temporary := s.Path("temp-" + uuid.NewString())
			size := int32(3)
			switch tc {
			case "outside root":
				if err := os.Symlink(s.Path(name), temporary); err != nil {
					t.Fatal(err)
				}
				temporary = filepath.Join(t.TempDir(), filepath.Base(temporary))
			case "below root":
				dir := s.Path("nested")
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				temporary = filepath.Join(dir, filepath.Base(temporary))
			case "invalid temporary name":
				temporary = s.Path("temp-unknown")
			case "wrong size":
				size = 4
			}
			if tc == "symlink" {
				if err := os.WriteFile(temporary, []byte("abc"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(temporary, s.Path(name)); err != nil {
					t.Fatal(err)
				}
			} else {
				linkedChunk(t, s, id, temporary)
			}
			if tc == "three links" {
				extra := s.Path("temp-" + uuid.NewString())
				if err := os.Link(temporary, extra); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Lstat(s.Path(name))
			if err != nil {
				t.Fatal(err)
			}
			if err := s.RecoverChunks(t.Context(), id, 0, 1, func(int32) int32 { return size }); err != nil {
				t.Fatal(err)
			}
			if ok, err := s.HasSize(name, size); ok || err != nil {
				t.Fatal("reported an unverified chunk", ok, err)
			}
			if err := s.CopyChunk(t.Context(), io.Discard, name, size); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("copied an unverified chunk", err)
			}
			assertChunk(t, s, id, before, linkCount(before))
			if data, err := os.ReadFile(temporary); err != nil || string(data) != "abc" {
				t.Fatal("temporary name or content changed", string(data), err)
			}
		})
	}
}

func TestRecoveryRechecksBeforeUnlink(t *testing.T) {
	for _, scenario := range []string{"swept before scan", "swept after scan", "temporary replaced", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			s := recoveryStore(t)
			id := uuid.NewString()
			temporary := "temp-" + uuid.NewString()
			old := time.Now().Add(-time.Hour)
			original := linkedChunk(t, s, id, s.Path(temporary))
			if err := os.Chtimes(s.Path(temporary), old, old); err != nil {
				t.Fatal(err)
			}
			candidate := &interruptedChunk{name: ChunkName(id, 0), info: original}
			interrupted := map[inode]*interruptedChunk{fileInode(original): candidate}
			sweep := func() {
				t.Helper()
				if err := s.RemoveExpiredTemporary(temporary, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if scenario == "swept before scan" {
				sweep()
			}
			if err := s.findTemporaryLinks(ctx, interrupted); err != nil {
				t.Fatal(err)
			}
			if scenario != "swept before scan" && candidate.temporary != temporary {
				t.Fatal("scan missed the matching link")
			}
			switch scenario {
			case "swept after scan":
				sweep()
			case "temporary replaced":
				if err := os.Rename(s.Path(temporary), s.Path("temp-replaced")); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(s.Path(temporary), []byte("replacement"), 0600); err != nil {
					t.Fatal(err)
				}
			case "canceled":
				cancel()
			}
			changed, err := s.recoverChunk(ctx, candidate)
			switch scenario {
			case "temporary replaced":
				if changed || err != nil {
					t.Fatal("accepted a replacement link", changed, err)
				}
				assertChunk(t, s, id, original, 2)
				if data, err := os.ReadFile(s.Path(temporary)); err != nil || string(data) != "replacement" {
					t.Fatal("replacement file changed", string(data), err)
				}
			case "canceled":
				if changed || !errors.Is(err, context.Canceled) {
					t.Fatal("unexpected canceled result", changed, err)
				}
				assertChunk(t, s, id, original, 2)
			default:
				if !changed || err != nil {
					t.Fatal("failed to confirm chunk after sweep", changed, err)
				}
				assertChunk(t, s, id, original, 1)
			}
		})
	}
}

func TestRecoverySyncFailureAndRetry(t *testing.T) {
	s := recoveryStore(t)
	id := uuid.NewString()
	name := ChunkName(id, 0)
	temporary := s.Path("temp-" + uuid.NewString())
	original := linkedChunk(t, s, id, temporary)
	failure := errors.New("directory sync failed")
	s.syncDir = func() error { return failure }
	ctx := t.Context()
	if err := s.RecoverChunks(ctx, id, 0, 1, func(int32) int32 { return 3 }); !errors.Is(err, failure) {
		t.Fatal("recovery did not return the sync failure", err)
	}
	assertChunk(t, s, id, original, 1)
	if _, err := os.Lstat(temporary); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the staging link was not removed", err)
	}
	retry, err := s.Stage(ctx, 3, func(w io.Writer) error { _, err := io.WriteString(w, "abc"); return err })
	if err != nil {
		t.Fatal(err)
	}
	defer retry.Discard()
	if err := retry.Publish(ctx, name); !errors.Is(err, failure) {
		t.Fatal("identical retry did not return the sync failure", err)
	}
	s.syncDir = s.syncDirectory
	if err := retry.Publish(ctx, name); err != nil {
		t.Fatal("retry failed when sync became available", err)
	}
	assertChunk(t, s, id, original, 1)
}

func TestRecoverChunksAcrossBatches(t *testing.T) {
	s := recoveryStore(t)
	id := uuid.NewString()
	for i := range scanBatch + 2 {
		if err := os.WriteFile(s.Path(fmt.Sprintf("unmanaged-%d", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	first := s.Path("temp-" + uuid.NewString())
	second := s.Path("temp-" + uuid.NewString())
	original := linkedChunk(t, s, id, first)
	if err := os.WriteFile(second, []byte("de"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(second, s.Path(ChunkName(id, 1))); err != nil {
		t.Fatal(err)
	}
	syncs := 0
	s.syncDir = func() error {
		syncs++
		return s.syncDirectory()
	}
	size := func(i int32) int32 { return 3 - i }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := s.RecoverChunks(ctx, id, 0, 2, func(i int32) int32 { cancel(); return size(i) }); !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation before the scan", err)
	}
	assertChunk(t, s, id, original, 2)
	if err := s.RecoverChunks(t.Context(), id, 0, 2, size); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{first, second} {
		if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("staging link remains", name, err)
		}
	}
	assertChunk(t, s, id, original, 1)
	if err := s.RecoverChunks(t.Context(), id, 0, 2, size); err != nil {
		t.Fatal(err)
	}
	if syncs != 1 {
		t.Fatal("expected one sync for both repaired chunks", syncs)
	}
}
