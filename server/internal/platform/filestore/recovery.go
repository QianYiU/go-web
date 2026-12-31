package filestore

import (
	"context"
	"errors"
	"io"
	"os"
	"syscall"
	"time"
)

type inode struct{ device, number uint64 }

func fileInode(info os.FileInfo) inode {
	stat := info.Sys().(*syscall.Stat_t)
	return inode{uint64(stat.Dev), uint64(stat.Ino)}
}

func linkCount(info os.FileInfo) uint64 {
	return uint64(info.Sys().(*syscall.Stat_t).Nlink)
}

type interruptedChunk struct {
	name      string
	info      os.FileInfo
	temporary string
}

// UploadedChunks reconciles interrupted publications and lists durable chunks.
// The caller holds the upload lock throughout the operation.
func (s *Store) UploadedChunks(ctx context.Context, uploadID string, end int32, size func(int32) int32) (uploaded []int32, err error) {
	changed, err := s.recoverChunks(ctx, uploadID, 0, end, size)
	defer func() {
		// A single link may be visible after a failed sync or while the sweep
		// is syncing its unlink. Sync after observing all the returned names.
		if changed || len(uploaded) > 0 {
			err = errors.Join(err, s.syncDir())
			if err != nil {
				uploaded = nil
			}
		}
	}()
	if err != nil {
		return nil, err
	}
	uploaded = []int32{}
	for i := int32(0); i < end; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		valid, err := s.HasSize(ChunkName(uploadID, i), size(i))
		if err != nil {
			return nil, err
		}
		if valid {
			uploaded = append(uploaded, i)
		}
	}
	return uploaded, nil
}

// RecoverChunks reconciles interrupted publications in [first, end). The
// caller holds the upload lock, which protects the formal names from cleanup.
func (s *Store) RecoverChunks(ctx context.Context, uploadID string, first, end int32, size func(int32) int32) error {
	changed, err := s.recoverChunks(ctx, uploadID, first, end, size)
	if changed {
		// A partial recovery still needs to persist the unlinks it completed.
		err = errors.Join(err, s.syncDir())
	}
	return err
}

func (s *Store) recoverChunks(ctx context.Context, uploadID string, first, end int32, size func(int32) int32) (bool, error) {
	var interrupted map[inode]*interruptedChunk
	for i := first; i < end; i++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		name := ChunkName(uploadID, i)
		if !chunk.MatchString(name) {
			return false, os.ErrInvalid
		}
		info, err := s.root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if info.Mode().IsRegular() && linkCount(info) == 2 && info.Size() == int64(size(i)) {
			if interrupted == nil {
				interrupted = make(map[inode]*interruptedChunk)
			}
			interrupted[fileInode(info)] = &interruptedChunk{name: name, info: info}
		}
	}
	if len(interrupted) == 0 {
		return false, ctx.Err()
	}
	if err := s.findTemporaryLinks(ctx, interrupted); err != nil {
		return false, err
	}
	syncNeeded := false
	for _, candidate := range interrupted {
		changed, err := s.recoverChunk(ctx, candidate)
		syncNeeded = syncNeeded || changed
		if err != nil {
			return syncNeeded, err
		}
	}
	return syncNeeded, ctx.Err()
}

func (s *Store) findTemporaryLinks(ctx context.Context, interrupted map[inode]*interruptedChunk) error {
	dir, err := s.root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := dir.ReadDir(scanBatch)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := entry.Name()
			if !temp.MatchString(name) || !entry.Type().IsRegular() {
				continue
			}
			info, err := s.root.Lstat(name)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || linkCount(info) != 2 {
				continue
			}
			if c := interrupted[fileInode(info)]; c != nil && os.SameFile(c.info, info) {
				c.temporary = name
			}
		}
		if len(entries) < scanBatch {
			return nil
		}
	}
}

func (s *Store) sameChunk(c *interruptedChunk) (os.FileInfo, error) {
	info, err := s.root.Lstat(c.name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != c.info.Size() || !os.SameFile(info, c.info) {
		return nil, os.ErrNotExist
	}
	return info, nil
}

func (s *Store) recoverChunk(ctx context.Context, c *interruptedChunk) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	removed := false
	if c.temporary != "" {
		info, err := s.root.Lstat(c.temporary)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if err == nil && info.Mode().IsRegular() && linkCount(info) == 2 && os.SameFile(info, c.info) {
			formal, err := s.sameChunk(c)
			if err != nil {
				return false, err
			}
			if linkCount(formal) == 2 {
				if err := ctx.Err(); err != nil {
					return false, err
				}
				if err := s.Remove(c.temporary); err != nil {
					return false, err
				}
				removed = true
			}
		}
	}
	// The sweep may have unlinked the temp before or during the scan. Confirm
	// the original inode is left with one name, then persist that state.
	formal, err := s.sameChunk(c)
	if err != nil {
		return removed, err
	}
	if removed && linkCount(formal) != 1 {
		return true, os.ErrNotExist
	}
	return linkCount(formal) == 1, nil
}

// RemoveExpiredTemporary rechecks candidates from the sweep and persists an
// unlink that can leave a published file with its final name alone.
func (s *Store) RemoveExpiredTemporary(name string, cutoff time.Time) error {
	if !temp.MatchString(name) {
		return os.ErrInvalid
	}
	info, err := s.root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
		return nil
	}
	if err := s.Remove(name); err != nil {
		return err
	}
	if linkCount(info) > 1 {
		return s.syncDir()
	}
	return nil
}
