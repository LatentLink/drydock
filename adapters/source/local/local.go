// Package local implements Drydock's offline local-mirror source adapter for
// local:// locators. It imports only the standard library and the registry
// source-port contract.
package local

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/LatentLink/drydock/registry"
)

// Source implements registry.Source for local:// directory mirrors.
type Source struct{}

// New constructs a local mirror source adapter.
func New() *Source { return &Source{} }

// Scheme returns the local source scheme.
func (*Source) Scheme() string { return "local" }

// Parse validates and normalizes a local://path locator.
func (*Source) Parse(raw string) (registry.Locator, error) {
	trimmed := strings.TrimSpace(raw)
	const prefix = "local://"
	if !strings.HasPrefix(strings.ToLower(trimmed), prefix) {
		return registry.Locator{}, registry.NewError(registry.ErrorInvalidLocator, "local.parse", "locator must start with local://")
	}
	path := strings.TrimSpace(trimmed[len(prefix):])
	if path == "" {
		return registry.Locator{}, registry.NewError(registry.ErrorInvalidLocator, "local.parse", "local path must not be empty")
	}
	cleaned := filepath.Clean(filepath.FromSlash(path))
	if cleaned == "." {
		return registry.Locator{}, registry.NewError(registry.ErrorInvalidLocator, "local.parse", "local path must not be empty")
	}
	return registry.Locator{Scheme: "local", Reference: filepath.ToSlash(cleaned)}, nil
}

// Resolve walks the local mirror directory and returns a deterministic file
// manifest with computed content digests.
func (*Source) Resolve(ctx context.Context, locator registry.Locator) (registry.Resolved, error) {
	if locator.Scheme != "local" {
		return registry.Resolved{}, registry.Errorf(registry.ErrorInvalidLocator, "local.resolve", "unexpected scheme %q", locator.Scheme)
	}
	root := filepath.Clean(filepath.FromSlash(locator.Reference))
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return registry.Resolved{}, registry.NewError(registry.ErrorNotFound, "local.resolve", "local mirror path does not exist")
		}
		return registry.Resolved{}, registry.NewError(registry.ErrorUnavailable, "local.resolve", "cannot access local mirror path")
	}
	if !info.IsDir() {
		return registry.Resolved{}, registry.NewError(registry.ErrorInvalidLocator, "local.resolve", "local mirror path must be a directory")
	}
	var files []registry.File
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return registry.Errorf(registry.ErrorIntegrity, "local.resolve", "non-regular file %q is not supported", path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		digest, size, err := hashFile(path)
		if err != nil {
			return err
		}
		files = append(files, registry.File{Path: relative, Size: size, Digest: digest})
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return registry.Resolved{}, registry.NewError(registry.ErrorUnavailable, "local.resolve", "local mirror scan canceled")
		}
		return registry.Resolved{}, registry.NewError(registry.ErrorIntegrity, "local.resolve", "failed to scan local mirror")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if len(files) == 0 {
		return registry.Resolved{}, registry.NewError(registry.ErrorNotFound, "local.resolve", "local mirror contains no files")
	}
	immutable := immutableID(files)
	resolved := registry.Resolved{
		Locator:           registry.Locator{Scheme: "local", Reference: filepath.ToSlash(root)},
		RequestedRevision: "",
		ImmutableID:       "sha256:" + immutable,
		Files:             files,
	}
	if err := resolved.Validate(); err != nil {
		return registry.Resolved{}, err
	}
	return resolved, nil
}

// Open opens one file from the local mirror with an optional offset.
func (*Source) Open(ctx context.Context, resolved registry.Resolved, file registry.File, opts registry.OpenOptions) (io.ReadCloser, error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, registry.NewError(registry.ErrorUnavailable, "local.open", "local open canceled")
	}
	if opts.Offset < 0 {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "local.open", "offset must be non-negative")
	}
	if resolved.Locator.Scheme != "local" {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "local.open", "invalid resolved source")
	}
	known := false
	for _, candidate := range resolved.Files {
		if candidate.Path == file.Path {
			known = true
			break
		}
	}
	if !known || strings.TrimSpace(file.Path) == "" || strings.HasPrefix(file.Path, "/") || strings.Contains(file.Path, "..") {
		return nil, registry.NewError(registry.ErrorNotFound, "local.open", "file is not in resolved manifest")
	}
	root := filepath.Clean(filepath.FromSlash(resolved.Locator.Reference))
	fullPath := filepath.Join(root, filepath.FromSlash(file.Path))
	rel, err := filepath.Rel(root, fullPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "local.open", "file path escapes local mirror root")
	}
	handle, err := os.Open(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, registry.NewError(registry.ErrorNotFound, "local.open", "local file does not exist")
		}
		return nil, registry.NewError(registry.ErrorUnavailable, "local.open", "cannot open local file")
	}
	if opts.Offset > 0 {
		if _, err := handle.Seek(opts.Offset, io.SeekStart); err != nil {
			_ = handle.Close()
			return nil, registry.NewError(registry.ErrorInvalidLocator, "local.open", "invalid offset")
		}
	}
	return handle, nil
}

func hashFile(path string) (string, int64, error) {
	handle, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer handle.Close()
	hasher := sha256.New()
	size, err := io.Copy(hasher, handle)
	if err != nil {
		return "", 0, err
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), size, nil
}

func immutableID(files []registry.File) string {
	hasher := sha256.New()
	for _, file := range files {
		_, _ = fmt.Fprintf(hasher, "%s\x00%d\x00%s\n", file.Path, file.Size, file.Digest)
	}
	return hex.EncodeToString(hasher.Sum(nil))
}
