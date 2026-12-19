// Package cache owns Drydock's deterministic content-addressed cache layout,
// entry metadata, quota checks, and resume hooks. Core cache code imports only
// the standard library and the registry port types.
package cache

import (
	"bytes"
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
	"sync"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/registry"
)

// SchemaVersion identifies the cache entry manifest schema.
const SchemaVersion = "drydock-cache/v1"

const (
	copyBufferSize = 1 << 20
	maxEntryBytes  = 4 << 20
)

var copyBufferPool = sync.Pool{
	New: func() any {
		buffer := make([]byte, copyBufferSize)
		return &buffer
	},
}

// Entry is a cached source resolution manifest.
type Entry struct {
	SchemaVersion string           `json:"schema_version"`
	Locator       registry.Locator `json:"locator"`
	ImmutableID   string           `json:"immutable_id"`
	Files         []registry.File  `json:"files"`
}

// Store is a content-addressed cache rooted at a local directory.
type Store struct {
	Root       string
	QuotaBytes int64

	stateMu      sync.Mutex
	locks        map[string]*keyLock
	usedBytes    int64
	reserved     int64
	usageStarted bool
}

type keyLock struct {
	gate chan struct{}
	refs int
}

// New constructs a cache store. QuotaBytes <= 0 means no byte quota.
func New(root string, quotaBytes int64) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("cache: root must not be empty")
	}
	if quotaBytes < 0 {
		return nil, errors.New("cache: quota must be non-negative")
	}
	return &Store{Root: filepath.Clean(root), QuotaBytes: quotaBytes, locks: make(map[string]*keyLock)}, nil
}

// Key returns the deterministic cache key for a locator and immutable pin.
func (s *Store) Key(locator registry.Locator, immutableID string) string {
	hasher := sha256.New()
	_, _ = fmt.Fprintf(hasher, "%s\x00%s\x00%s", strings.ToLower(locator.Scheme), locator.Reference, immutableID)
	return hex.EncodeToString(hasher.Sum(nil))
}

// EntryDir returns the entry metadata directory for key.
func (s *Store) EntryDir(key string) string {
	return filepath.Join(s.Root, "sources", key)
}

// EntryPath returns the manifest path for key.
func (s *Store) EntryPath(key string) string {
	return filepath.Join(s.EntryDir(key), "entry.json")
}

// ObjectPath returns the content-addressed object path for a sha256 digest.
func (s *Store) ObjectPath(digest string) (string, error) {
	hexDigest, err := digestHex(digest)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.Root, "objects", "sha256", hexDigest[:2], hexDigest), nil
}

// PartialPath returns the resumable partial-download path for a digest.
func (s *Store) PartialPath(digest string) (string, error) {
	path, err := s.ObjectPath(digest)
	if err != nil {
		return "", err
	}
	return path + ".partial", nil
}

// WriteEntry validates and atomically writes an entry manifest, returning its key.
func (s *Store) WriteEntry(entry Entry) (string, error) {
	if err := validateEntry(entry); err != nil {
		return "", err
	}
	key := s.Key(entry.Locator, entry.ImmutableID)
	unlock := s.lockKey("entry:" + key)
	defer unlock()
	dir := s.EntryDir(key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("cache: create entry directory: %w", err)
	}
	data, err := json.Marshal(entry, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("cache: encode entry: %w", err)
	}
	file, err := os.CreateTemp(dir, ".entry-*.tmp")
	if err != nil {
		return "", fmt.Errorf("cache: create entry temp: %w", err)
	}
	tempPath := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("cache: write entry: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("cache: sync entry: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("cache: close entry: %w", err)
	}
	if err := os.Rename(tempPath, s.EntryPath(key)); err != nil {
		return "", fmt.Errorf("cache: commit entry: %w", err)
	}
	cleanup = false
	if err := syncDir(dir); err != nil {
		return "", fmt.Errorf("cache: sync entry directory: %w", err)
	}
	return key, nil
}

// ReadEntry reads and validates an entry manifest by key.
func (s *Store) ReadEntry(key string) (Entry, error) {
	if strings.ContainsAny(key, `/\`) || key == "" || key == "." || key == ".." {
		return Entry{}, errors.New("cache: invalid entry key")
	}
	file, err := os.Open(s.EntryPath(key))
	if err != nil {
		if os.IsNotExist(err) {
			return Entry{}, errors.New("cache: entry not found")
		}
		return Entry{}, fmt.Errorf("cache: read entry: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxEntryBytes+1))
	if err != nil {
		return Entry{}, fmt.Errorf("cache: read entry: %w", err)
	}
	if len(data) > maxEntryBytes {
		return Entry{}, errors.New("cache: entry exceeds size limit")
	}
	var entry Entry
	if err := json.Unmarshal(data, &entry, json.RejectUnknownMembers(true)); err != nil {
		return Entry{}, fmt.Errorf("cache: decode entry: %w", err)
	}
	if err := validateEntry(entry); err != nil {
		return Entry{}, err
	}
	if s.Key(entry.Locator, entry.ImmutableID) != key {
		return Entry{}, errors.New("cache: entry key does not match manifest identity")
	}
	return entry, nil
}

// PutObject stores content under its declared sha256 digest, verifying content
// and quota before committing the object atomically.
func (s *Store) PutObject(digest string, data []byte) error {
	return s.PutObjectFrom(context.Background(), digest, bytes.NewReader(data))
}

// PutObjectFrom streams content under its declared sha256 digest into the
// content-addressed store without buffering the whole object in memory. It uses
// a unique temporary file, verifies digest/quota incrementally, fsyncs, and
// commits by atomic rename.
func (s *Store) PutObjectFrom(ctx context.Context, digest string, reader io.Reader) error {
	path, err := s.ObjectPath(digest)
	if err != nil {
		return err
	}
	if reader == nil {
		return errors.New("cache: object reader is required")
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("cache: put canceled: %w", err)
	}
	unlock := s.lockKey("object:" + digest)
	defer unlock()
	if err := s.ensureUsage(); err != nil {
		return fmt.Errorf("cache: quota scan: %w", err)
	}
	var oldSize int64
	existingValid := false
	if info, statErr := os.Stat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return errors.New("cache: existing object is not a regular file")
		}
		oldSize = info.Size()
		valid, verifyErr := verifyObjectFile(ctx, path, digest, oldSize)
		if verifyErr != nil {
			return fmt.Errorf("cache: verify existing object: %w", verifyErr)
		}
		existingValid = valid
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("cache: stat object: %w", statErr)
	}
	if existingValid {
		actual, _, err := hashReaderContext(ctx, reader)
		if err != nil {
			return fmt.Errorf("cache: hash object: %w", err)
		}
		if actual != digest {
			return errors.New("cache: object content does not match declared digest")
		}
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cache: create object directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("cache: create object temp: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return fmt.Errorf("cache: set object temp permissions: %w", err)
	}
	tempPath := file.Name()
	hasher := sha256.New()
	var reservedTotal int64
	copied, copyErr := copyWithContext(ctx, io.MultiWriter(file, hasher), reader, func(n int64) error {
		if err := s.reserveQuota(n); err != nil {
			return err
		}
		reservedTotal += n
		return nil
	})
	if copyErr != nil {
		_ = file.Close()
		_ = os.Remove(tempPath)
		s.adjustUsage(0, reservedTotal)
		return fmt.Errorf("cache: write object: %w", copyErr)
	}
	actualDigest := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if actualDigest != digest {
		_ = file.Close()
		_ = os.Remove(tempPath)
		s.adjustUsage(0, reservedTotal)
		return errors.New("cache: object content does not match declared digest")
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(tempPath)
		s.adjustUsage(0, reservedTotal)
		return fmt.Errorf("cache: sync object: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tempPath)
		s.adjustUsage(0, reservedTotal)
		return fmt.Errorf("cache: close object: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		s.adjustUsage(0, reservedTotal)
		return fmt.Errorf("cache: commit object: %w", err)
	}
	s.adjustUsage(copied-oldSize, reservedTotal)
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("cache: sync object directory: %w", err)
	}
	return nil
}

// ReadObject opens a stored object by digest.
func (s *Store) ReadObject(digest string) (io.ReadCloser, error) {
	path, err := s.ObjectPath(digest)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New("cache: object not found")
		}
		return nil, fmt.Errorf("cache: open object: %w", err)
	}
	return file, nil
}

// ResumeOffset returns the number of bytes already present in a partial object.
func (s *Store) ResumeOffset(digest string) (int64, error) {
	path, err := s.PartialPath(digest)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("cache: stat partial: %w", err)
	}
	return info.Size(), nil
}

// CheckQuota verifies that adding additional object bytes stays within quota.
// Quota accounting is incremental after a one-time initialization scan.
func (s *Store) CheckQuota(additional int64) error {
	if additional < 0 {
		return errors.New("cache: additional bytes must be non-negative")
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if err := s.ensureUsageLocked(); err != nil {
		return fmt.Errorf("cache: quota scan: %w", err)
	}
	if s.QuotaBytes > 0 && s.usedBytes+s.reserved+additional > s.QuotaBytes {
		return fmt.Errorf("cache: quota exceeded (%d + %d > %d)", s.usedBytes+s.reserved, additional, s.QuotaBytes)
	}
	return nil
}

func validateEntry(entry Entry) error {
	if entry.SchemaVersion != SchemaVersion {
		return fmt.Errorf("cache: schema_version must be %q", SchemaVersion)
	}
	if strings.TrimSpace(entry.Locator.Scheme) == "" || strings.TrimSpace(entry.Locator.Reference) == "" {
		return errors.New("cache: locator scheme and reference are required")
	}
	resolved := registry.Resolved{Locator: entry.Locator, ImmutableID: entry.ImmutableID, Files: entry.Files}
	return resolved.Validate()
}

func digestHex(digest string) (string, error) {
	const prefix = "sha256:"
	if !strings.HasPrefix(digest, prefix) {
		return "", errors.New("cache: digest must use lowercase sha256:<64-hex> format")
	}
	value := strings.TrimPrefix(digest, prefix)
	if strings.ToLower(value) != value || len(value) != 64 || strings.Trim(value, "0123456789abcdef") != "" {
		return "", errors.New("cache: digest must use lowercase sha256:<64-hex> format")
	}
	return value, nil
}

func (s *Store) lockKey(key string) func() {
	s.stateMu.Lock()
	if s.locks == nil {
		s.locks = make(map[string]*keyLock)
	}
	lock := s.locks[key]
	if lock == nil {
		lock = &keyLock{gate: make(chan struct{}, 1)}
		s.locks[key] = lock
	}
	lock.refs++
	s.stateMu.Unlock()
	lock.gate <- struct{}{}
	return func() {
		<-lock.gate
		s.stateMu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(s.locks, key)
		}
		s.stateMu.Unlock()
	}
}

func (s *Store) ensureUsage() error {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.ensureUsageLocked()
}

func (s *Store) ensureUsageLocked() error {
	if s.usageStarted {
		return nil
	}
	var used int64
	objectsRoot := filepath.Join(s.Root, "objects")
	err := filepath.WalkDir(objectsRoot, func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 || strings.HasPrefix(entry.Name(), ".tmp-") {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		if info.Mode().IsRegular() {
			used += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.usedBytes = used
	s.usageStarted = true
	return nil
}

func (s *Store) reserveQuota(amount int64) error {
	if amount < 0 {
		return errors.New("cache: reservation must be non-negative")
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if err := s.ensureUsageLocked(); err != nil {
		return fmt.Errorf("cache: quota scan: %w", err)
	}
	if s.QuotaBytes > 0 && s.usedBytes+s.reserved+amount > s.QuotaBytes {
		return fmt.Errorf("cache: quota exceeded (%d + %d > %d)", s.usedBytes+s.reserved, amount, s.QuotaBytes)
	}
	s.reserved += amount
	return nil
}

func (s *Store) adjustUsage(usedDelta, releaseReserved int64) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if !s.usageStarted {
		if err := s.ensureUsageLocked(); err != nil {
			s.usageStarted = true
		}
	}
	s.usedBytes += usedDelta
	if s.usedBytes < 0 {
		s.usedBytes = 0
	}
	s.reserved -= releaseReserved
	if s.reserved < 0 {
		s.reserved = 0
	}
}

func verifyObjectFile(ctx context.Context, path, digest string, size int64) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	actual, copied, err := hashReaderContext(ctx, file)
	if err != nil {
		return false, err
	}
	return copied == size && actual == digest, nil
}

func hashReaderContext(ctx context.Context, reader io.Reader) (string, int64, error) {
	hasher := sha256.New()
	copied, err := copyWithContext(ctx, hasher, reader, nil)
	if err != nil {
		return "", copied, err
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), copied, nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader, onChunk func(int64) error) (int64, error) {
	bufferPtr := copyBufferPool.Get().(*[]byte)
	defer copyBufferPool.Put(bufferPtr)
	buffer := *bufferPtr
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, readErr := src.Read(buffer)
		if n > 0 {
			if onChunk != nil {
				if err := onChunk(int64(n)); err != nil {
					return total, err
				}
			}
			written := 0
			for written < n {
				if err := ctx.Err(); err != nil {
					return total, err
				}
				count, writeErr := dst.Write(buffer[written:n])
				total += int64(count)
				written += count
				if writeErr != nil {
					return total, writeErr
				}
				if count == 0 {
					return total, io.ErrShortWrite
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return total, nil
			}
			return total, readErr
		}
	}
}

func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer handle.Close()
	return handle.Sync()
}
