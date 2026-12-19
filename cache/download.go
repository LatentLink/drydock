package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/LatentLink/drydock/registry"
)

// RangeOpener opens a content stream starting at offset bytes.
type RangeOpener func(offset int64) (io.ReadCloser, error)

// DownloadObject streams content into the content-addressed object store,
// resuming from an existing .partial file when present. It verifies the
// declared digest and optional expected size before atomically committing.
// Concurrent operations for the same digest are serialized; different digests
// stream in parallel with incremental quota reservations.
func (s *Store) DownloadObject(ctx context.Context, digest string, expectedSize int64, open RangeOpener) error {
	path, err := s.ObjectPath(digest)
	if err != nil {
		return err
	}
	if open == nil {
		return errors.New("cache: range opener is required")
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("cache: download canceled: %w", err)
	}
	unlock := s.lockKey("object:" + digest)
	defer unlock()
	if err := s.ensureUsage(); err != nil {
		return fmt.Errorf("cache: quota scan: %w", err)
	}
	if existing, statErr := os.Stat(path); statErr == nil {
		if !existing.Mode().IsRegular() {
			return errors.New("cache: existing object is not a regular file")
		}
		if expectedSize >= 0 && existing.Size() != expectedSize {
			return errors.New("cache: existing object does not match expected size")
		}
		valid, verifyErr := verifyObjectFile(ctx, path, digest, existing.Size())
		if verifyErr != nil {
			return fmt.Errorf("cache: verify existing object: %w", verifyErr)
		}
		if !valid {
			return errors.New("cache: existing object content does not match declared digest")
		}
		return nil
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("cache: stat object: %w", statErr)
	}
	partialPath, err := s.PartialPath(digest)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("cache: create object directory: %w", err)
	}
	start := int64(0)
	if partialInfo, statErr := os.Stat(partialPath); statErr == nil {
		if !partialInfo.Mode().IsRegular() || (expectedSize >= 0 && partialInfo.Size() > expectedSize) {
			if removeErr := os.Remove(partialPath); removeErr != nil {
				return fmt.Errorf("cache: reset invalid partial: %w", removeErr)
			}
			if partialInfo.Mode().IsRegular() {
				s.adjustUsage(-partialInfo.Size(), 0)
			}
		} else {
			start = partialInfo.Size()
		}
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("cache: stat partial: %w", statErr)
	}
	hasher := sha256.New()
	if start > 0 {
		partial, openErr := os.Open(partialPath)
		if openErr != nil {
			return fmt.Errorf("cache: open partial: %w", openErr)
		}
		_, hashErr := copyWithContext(ctx, hasher, partial, nil)
		closeErr := partial.Close()
		if hashErr != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("cache: download canceled: %w", ctx.Err())
			}
			return fmt.Errorf("cache: hash partial: %w", hashErr)
		}
		if closeErr != nil {
			return fmt.Errorf("cache: close partial: %w", closeErr)
		}
	}
	if expectedSize >= 0 && start == expectedSize {
		actualDigest := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
		if actualDigest != digest {
			if removeErr := os.Remove(partialPath); removeErr != nil {
				return fmt.Errorf("cache: reset mismatched partial: %w", removeErr)
			}
			s.adjustUsage(-start, 0)
			return errors.New("cache: downloaded content digest does not match declared digest")
		}
		openFlags := os.O_RDWR
		if start == 0 {
			openFlags |= os.O_CREATE | os.O_TRUNC
		}
		partial, openErr := os.OpenFile(partialPath, openFlags, 0o600)
		if openErr != nil {
			return fmt.Errorf("cache: open partial for commit: %w", openErr)
		}
		if syncErr := partial.Sync(); syncErr != nil {
			_ = partial.Close()
			return fmt.Errorf("cache: sync partial: %w", syncErr)
		}
		if closeErr := partial.Close(); closeErr != nil {
			return fmt.Errorf("cache: close partial: %w", closeErr)
		}
		if renameErr := os.Rename(partialPath, path); renameErr != nil {
			return fmt.Errorf("cache: commit object: %w", renameErr)
		}
		if syncErr := syncDir(filepath.Dir(path)); syncErr != nil {
			return fmt.Errorf("cache: sync object directory: %w", syncErr)
		}
		return nil
	}
	var reservedTotal int64
	if expectedSize >= 0 {
		remaining := expectedSize - start
		if remaining > 0 {
			if err := s.reserveQuota(remaining); err != nil {
				return err
			}
			reservedTotal = remaining
		}
	}
	if err := ctx.Err(); err != nil {
		s.adjustUsage(0, reservedTotal)
		return fmt.Errorf("cache: download canceled: %w", err)
	}
	reader, err := open(start)
	if err != nil {
		s.adjustUsage(0, reservedTotal)
		return err
	}
	defer reader.Close()
	flags := os.O_CREATE | os.O_WRONLY
	if start == 0 {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_APPEND
	}
	output, err := os.OpenFile(partialPath, flags, 0o600)
	if err != nil {
		s.adjustUsage(0, reservedTotal)
		return fmt.Errorf("cache: open partial for write: %w", err)
	}
	written, copyErr := copyWithContext(ctx, io.MultiWriter(output, hasher), reader, func(n int64) error {
		if expectedSize < 0 {
			if err := s.reserveQuota(n); err != nil {
				return err
			}
			reservedTotal += n
		}
		return nil
	})
	if copyErr != nil {
		_ = output.Close()
		s.reconcilePartial(partialPath, start, reservedTotal)
		return fmt.Errorf("cache: download stream failed: %w", copyErr)
	}
	total := start + written
	if expectedSize >= 0 && total != expectedSize {
		_ = output.Close()
		if removeErr := os.Remove(partialPath); removeErr != nil && !os.IsNotExist(removeErr) {
			s.reconcilePartial(partialPath, start, reservedTotal)
			return fmt.Errorf("cache: reset size-mismatched partial: %w", removeErr)
		}
		s.adjustUsage(-start, reservedTotal)
		return fmt.Errorf("cache: downloaded size %d does not match expected %d", total, expectedSize)
	}
	actualDigest := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if actualDigest != digest {
		_ = output.Close()
		if removeErr := os.Remove(partialPath); removeErr != nil && !os.IsNotExist(removeErr) {
			s.reconcilePartial(partialPath, start, reservedTotal)
			return fmt.Errorf("cache: reset mismatched partial: %w", removeErr)
		}
		s.adjustUsage(-start, reservedTotal)
		return errors.New("cache: downloaded content digest does not match declared digest")
	}
	if err := output.Sync(); err != nil {
		_ = output.Close()
		s.reconcilePartial(partialPath, start, reservedTotal)
		return fmt.Errorf("cache: sync partial: %w", err)
	}
	if err := output.Close(); err != nil {
		s.reconcilePartial(partialPath, start, reservedTotal)
		return fmt.Errorf("cache: close partial: %w", err)
	}
	if err := os.Rename(partialPath, path); err != nil {
		s.reconcilePartial(partialPath, start, reservedTotal)
		return fmt.Errorf("cache: commit object: %w", err)
	}
	s.adjustUsage(total-start, reservedTotal)
	if err := syncDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("cache: sync object directory: %w", err)
	}
	return nil
}

func (s *Store) reconcilePartial(partialPath string, start, reservedTotal int64) {
	actualSize := start
	if info, err := os.Stat(partialPath); err == nil && info.Mode().IsRegular() {
		actualSize = info.Size()
	}
	s.adjustUsage(actualSize-start, reservedTotal)
}

// ObjectSize returns the stored object's byte size.
func (s *Store) ObjectSize(digest string) (int64, error) {
	path, err := s.ObjectPath(digest)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, errors.New("cache: object not found")
		}
		return 0, fmt.Errorf("cache: stat object: %w", err)
	}
	return info.Size(), nil
}

// EntryFS returns a read-only fs.FS view of files in a cache entry.
func (s *Store) EntryFS(entry Entry) *EntryFS {
	files := make(map[string]registry.File, len(entry.Files))
	for _, file := range entry.Files {
		files[file.Path] = file
	}
	return &EntryFS{store: s, files: files}
}

// EntryFS is a read-only filesystem over one cache entry's file paths.
type EntryFS struct {
	store *Store
	files map[string]registry.File
}

type entryFileInfo struct {
	name string
	size int64
}

func (i entryFileInfo) Name() string       { return i.name }
func (i entryFileInfo) Size() int64        { return i.size }
func (i entryFileInfo) Mode() os.FileMode  { return 0o400 }
func (i entryFileInfo) ModTime() time.Time { return time.Time{} }
func (i entryFileInfo) IsDir() bool        { return false }
func (i entryFileInfo) Sys() any           { return nil }

// Stat returns metadata for a cached file path.
func (f *EntryFS) Stat(name string) (os.FileInfo, error) {
	file, ok := f.lookup(name)
	if !ok {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return entryFileInfo{name: name, size: file.Size}, nil
}

// ReadFile reads a cached file's bytes.
func (f *EntryFS) ReadFile(name string) ([]byte, error) {
	file, ok := f.lookup(name)
	if !ok {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	reader, err := f.store.ReadObject(file.Digest)
	if err != nil {
		return nil, &fs.PathError{Op: "read", Path: name, Err: err}
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

// Open opens a cached file.
func (f *EntryFS) Open(name string) (fs.File, error) {
	file, ok := f.lookup(name)
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	reader, err := f.store.ReadObject(file.Digest)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return &entryFile{name: name, size: file.Size, reader: reader}, nil
}

func (f *EntryFS) lookup(name string) (registry.File, bool) {
	cleaned := filepath.ToSlash(filepath.Clean(name))
	if cleaned == "." || stringsHasDotDot(cleaned) {
		return registry.File{}, false
	}
	file, ok := f.files[cleaned]
	return file, ok
}

func stringsHasDotDot(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

type entryFile struct {
	name   string
	size   int64
	reader io.ReadCloser
}

func (f *entryFile) Stat() (os.FileInfo, error) {
	return entryFileInfo{name: f.name, size: f.size}, nil
}
func (f *entryFile) Read(data []byte) (int, error) { return f.reader.Read(data) }
func (f *entryFile) Close() error                  { return f.reader.Close() }
