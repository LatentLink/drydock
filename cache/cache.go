// Package cache owns Drydock's deterministic content-addressed cache layout,
// entry metadata, quota checks, and resume hooks. Core cache code imports only
// the standard library and the registry port types.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/registry"
)

// SchemaVersion identifies the cache entry manifest schema.
const SchemaVersion = "drydock-cache/v1"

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
}

// New constructs a cache store. QuotaBytes <= 0 means no byte quota.
func New(root string, quotaBytes int64) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("cache: root must not be empty")
	}
	if quotaBytes < 0 {
		return nil, errors.New("cache: quota must be non-negative")
	}
	return &Store{Root: filepath.Clean(root), QuotaBytes: quotaBytes}, nil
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
	dir := s.EntryDir(key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("cache: create entry directory: %w", err)
	}
	data, err := json.Marshal(entry, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("cache: encode entry: %w", err)
	}
	tempPath := s.EntryPath(key) + ".tmp"
	if err := os.WriteFile(tempPath, data, 0o600); err != nil {
		return "", fmt.Errorf("cache: write entry: %w", err)
	}
	if err := os.Rename(tempPath, s.EntryPath(key)); err != nil {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("cache: commit entry: %w", err)
	}
	return key, nil
}

// ReadEntry reads and validates an entry manifest by key.
func (s *Store) ReadEntry(key string) (Entry, error) {
	if strings.ContainsAny(key, `/\`) || key == "" || key == "." || key == ".." {
		return Entry{}, errors.New("cache: invalid entry key")
	}
	data, err := os.ReadFile(s.EntryPath(key))
	if err != nil {
		if os.IsNotExist(err) {
			return Entry{}, errors.New("cache: entry not found")
		}
		return Entry{}, fmt.Errorf("cache: read entry: %w", err)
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
	path, err := s.ObjectPath(digest)
	if err != nil {
		return err
	}
	if err := s.CheckQuota(int64(len(data))); err != nil {
		return err
	}
	if existing, err := os.ReadFile(path); err == nil {
		if actualDigest(existing) == digest && len(existing) == len(data) && actualDigest(data) == digest {
			return nil
		}
	}
	if actualDigest(data) != digest {
		return errors.New("cache: object content does not match declared digest")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("cache: create object directory: %w", err)
	}
	tempPath := path + ".tmp"
	if err := os.WriteFile(tempPath, data, 0o600); err != nil {
		return fmt.Errorf("cache: write object: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("cache: commit object: %w", err)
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
func (s *Store) CheckQuota(additional int64) error {
	if additional < 0 {
		return errors.New("cache: additional bytes must be non-negative")
	}
	if s.QuotaBytes <= 0 {
		return nil
	}
	var used int64
	objectsRoot := filepath.Join(s.Root, "objects")
	err := filepath.Walk(objectsRoot, func(_ string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if !info.IsDir() && !strings.HasSuffix(info.Name(), ".partial") && !strings.HasSuffix(info.Name(), ".tmp") {
			used += info.Size()
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("cache: quota scan: %w", err)
	}
	if used+additional > s.QuotaBytes {
		return fmt.Errorf("cache: quota exceeded (%d + %d > %d)", used, additional, s.QuotaBytes)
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

func actualDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
