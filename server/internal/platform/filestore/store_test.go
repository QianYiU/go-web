package filestore

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPrivatePaths(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	outside := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(outside, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, s.Path(StoredName("linked"))); err != nil {
		t.Fatal(err)
	}
	for _, link := range []func(string, string) error{os.Symlink, os.Link} {
		name := StoredName("image.png")
		if err := link(outside, s.Path(name)); err != nil {
			t.Fatal(err)
		}
		if f, err := s.Read(name); err == nil {
			f.Close()
			t.Fatal("opened link")
		}
		if err := s.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{outside, "../other", "..", "/etc/passwd", "fake.png"} {
		if err := s.Remove(path); err == nil {
			t.Fatal("removed unowned path")
		}
		if f, err := s.Read(path); err == nil {
			f.Close()
			t.Fatal("opened unowned path")
		}
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "other" {
		t.Fatal("outside target changed")
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err = s.Stage(ctx, 32, func(w io.Writer) error { cancel(); _, err := io.WriteString(w, "abort"); return err })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Type()&os.ModeSymlink == 0 {
		t.Fatal("canceled stage leaked", err)
	}
}

func TestSweepCursor(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for range 1002 {
		if err := os.WriteFile(s.Path("temp-"+uuid.NewString()), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var cursor Cursor
	defer cursor.Close()
	seen := map[string]bool{}
	for _, count := range []int{1000, 1002} {
		err := s.Scan(t.Context(), &cursor, func(name, id string, temp bool, _ time.Time) error {
			if seen[name] || !temp || id != "" {
				t.Fatal("misclassified or repeated entry")
			}
			seen[name] = true
			return nil
		})
		if err != nil || len(seen) != count {
			t.Fatal(err, len(seen))
		}
	}
}
