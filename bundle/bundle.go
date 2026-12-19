// Package bundle creates and verifies deterministic offline Drydock bundles
// containing a validated drydock-model/v1 spec and its artifact bytes.
package bundle

import (
	"archive/tar"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/model_spec"
)

const (
	specEntry      = "spec.json"
	maxSpecBytes   = 4 << 20
	maxTarEntries  = 4096
	copyBufferSize = 1 << 20
)

var copyBufferPool = sync.Pool{
	New: func() any {
		buffer := make([]byte, copyBufferSize)
		return &buffer
	},
}

// Create writes a deterministic uncompressed tar bundle and returns its
// sha256 digest. All timestamps/ownership/modes are normalized.
func Create(spec model_spec.Spec, outputPath string) (string, error) {
	return CreateContext(context.Background(), spec, outputPath)
}

// CreateContext streams artifacts into a deterministic uncompressed tar
// bundle without loading them into memory, fsyncs the temp file, and atomically
// commits it by rename.
func CreateContext(ctx context.Context, spec model_spec.Spec, outputPath string) (string, error) {
	if err := spec.Validate(); err != nil {
		return "", err
	}
	if strings.TrimSpace(outputPath) == "" {
		return "", errors.New("bundle: output path is required")
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("bundle: create canceled: %w", err)
	}
	artifacts := slices.Clone(spec.Artifacts)
	slices.SortFunc(artifacts, func(a, b model_spec.Artifact) int { return cmp.Compare(a.ID, b.ID) })
	seen := map[string]struct{}{}
	for _, artifact := range artifacts {
		if !bundleSafeID(artifact.ID) {
			return "", fmt.Errorf("bundle: artifact id %q is not bundle-safe", artifact.ID)
		}
		if _, exists := seen[artifact.ID]; exists {
			return "", fmt.Errorf("bundle: duplicate artifact id %q", artifact.ID)
		}
		seen[artifact.ID] = struct{}{}
	}
	dir := filepath.Dir(outputPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("bundle: create output directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".bundle-*.tmp")
	if err != nil {
		return "", fmt.Errorf("bundle: create bundle temp: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("bundle: set bundle temp permissions: %w", err)
	}
	tempPath := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	hasher := sha256.New()
	writer := tar.NewWriter(io.MultiWriter(file, hasher))
	closeWithErr := func(cause error) (string, error) {
		_ = writer.Close()
		_ = file.Close()
		return "", cause
	}
	specData, err := marshalSpec(spec)
	if err != nil {
		return closeWithErr(err)
	}
	if err := writeEntry(writer, specEntry, specData); err != nil {
		return closeWithErr(err)
	}
	for _, artifact := range artifacts {
		if err := ctx.Err(); err != nil {
			return closeWithErr(fmt.Errorf("bundle: create canceled: %w", err))
		}
		if err := writeArtifact(ctx, writer, artifact); err != nil {
			return closeWithErr(err)
		}
	}
	if err := writer.Close(); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("bundle: finalize bundle: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("bundle: sync bundle: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("bundle: close bundle: %w", err)
	}
	if err := os.Rename(tempPath, outputPath); err != nil {
		return "", fmt.Errorf("bundle: commit bundle: %w", err)
	}
	cleanup = false
	if err := syncDir(dir); err != nil {
		return "", fmt.Errorf("bundle: sync bundle directory: %w", err)
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
}

// Verify validates a bundle's spec and artifact bytes against declared digests/sizes.
func Verify(path string) (model_spec.Spec, error) {
	return VerifyContext(context.Background(), path)
}

// VerifyContext validates a bundle by streaming artifact entries with bounded
// metadata/spec caps and deterministic tar-entry limits; no entry is buffered
// whole in memory.
func VerifyContext(ctx context.Context, path string) (model_spec.Spec, error) {
	file, err := os.Open(path)
	if err != nil {
		return model_spec.Spec{}, fmt.Errorf("bundle: open: %w", err)
	}
	defer file.Close()
	type entryMeta struct {
		size int64
	}
	entries := map[string]entryMeta{}
	var specData []byte
	var specSize int64
	entryCount := 0
	reader := tar.NewReader(file)
	for {
		if err := ctx.Err(); err != nil {
			return model_spec.Spec{}, fmt.Errorf("bundle: verify canceled: %w", err)
		}
		header, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return model_spec.Spec{}, errors.New("bundle: malformed archive")
		}
		entryCount++
		if entryCount > maxTarEntries {
			return model_spec.Spec{}, errors.New("bundle: archive has too many entries")
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != 0 {
			return model_spec.Spec{}, fmt.Errorf("bundle: unexpected archive entry type for %q", header.Name)
		}
		if header.Size < 0 {
			return model_spec.Spec{}, errors.New("bundle: malformed archive entry size")
		}
		if _, duplicate := entries[header.Name]; duplicate {
			return model_spec.Spec{}, fmt.Errorf("bundle: duplicate archive entry %q", header.Name)
		}
		switch {
		case header.Name == specEntry:
			if header.Size > maxSpecBytes {
				return model_spec.Spec{}, errors.New("bundle: spec.json exceeds size limit")
			}
			data, readErr := io.ReadAll(io.LimitReader(reader, maxSpecBytes+1))
			if readErr != nil {
				return model_spec.Spec{}, errors.New("bundle: read archive entry failed")
			}
			if int64(len(data)) > maxSpecBytes || int64(len(data)) != header.Size {
				return model_spec.Spec{}, errors.New("bundle: spec.json size mismatch")
			}
			specData = data
			specSize = header.Size
			entries[header.Name] = entryMeta{size: header.Size}
		case strings.HasPrefix(header.Name, "artifacts/"):
			id := strings.TrimPrefix(header.Name, "artifacts/")
			if !bundleSafeID(id) {
				return model_spec.Spec{}, fmt.Errorf("bundle: unexpected archive entry %q", header.Name)
			}
			entries[header.Name] = entryMeta{size: header.Size}
		default:
			return model_spec.Spec{}, fmt.Errorf("bundle: unexpected archive entry %q", header.Name)
		}
	}
	if len(specData) == 0 || specSize == 0 {
		return model_spec.Spec{}, errors.New("bundle: spec.json is missing")
	}
	spec, err := model_spec.Decode(specData)
	if err != nil {
		return model_spec.Spec{}, err
	}
	expected := make(map[string]model_spec.Artifact, len(spec.Artifacts))
	for _, artifact := range spec.Artifacts {
		if !bundleSafeID(artifact.ID) {
			return model_spec.Spec{}, fmt.Errorf("bundle: artifact id %q is not bundle-safe", artifact.ID)
		}
		name := "artifacts/" + artifact.ID
		meta, ok := entries[name]
		if !ok {
			return model_spec.Spec{}, fmt.Errorf("bundle: artifact %q is missing", artifact.ID)
		}
		if meta.size != artifact.SizeBytes {
			return model_spec.Spec{}, fmt.Errorf("bundle: artifact %q size does not match spec", artifact.ID)
		}
		expected[name] = artifact
	}
	if len(entries) != len(spec.Artifacts)+1 {
		return model_spec.Spec{}, errors.New("bundle: archive contains unexpected artifact entries")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return model_spec.Spec{}, fmt.Errorf("bundle: rewind: %w", err)
	}
	verified := make(map[string]struct{}, len(expected))
	reader = tar.NewReader(file)
	for {
		if err := ctx.Err(); err != nil {
			return model_spec.Spec{}, fmt.Errorf("bundle: verify canceled: %w", err)
		}
		header, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return model_spec.Spec{}, errors.New("bundle: malformed archive")
		}
		if header.Name == specEntry {
			continue
		}
		artifact, ok := expected[header.Name]
		if !ok {
			return model_spec.Spec{}, fmt.Errorf("bundle: unexpected archive entry %q", header.Name)
		}
		hasher := sha256.New()
		count, readErr := copyTarEntry(ctx, hasher, reader, artifact.SizeBytes)
		if readErr != nil {
			return model_spec.Spec{}, fmt.Errorf("bundle: read archive entry %q failed", artifact.ID)
		}
		if count != artifact.SizeBytes {
			return model_spec.Spec{}, fmt.Errorf("bundle: artifact %q size does not match spec", artifact.ID)
		}
		if "sha256:"+hex.EncodeToString(hasher.Sum(nil)) != artifact.Digest {
			return model_spec.Spec{}, fmt.Errorf("bundle: artifact %q does not match spec", artifact.ID)
		}
		verified[header.Name] = struct{}{}
	}
	if len(verified) != len(expected) {
		return model_spec.Spec{}, errors.New("bundle: artifact entries are incomplete")
	}
	return spec, nil
}

func writeArtifact(ctx context.Context, writer *tar.Writer, artifact model_spec.Artifact) error {
	file, err := os.Open(artifact.Location)
	if err != nil {
		return fmt.Errorf("bundle: read artifact %q: %w", artifact.ID, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("bundle: stat artifact %q: %w", artifact.ID, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("bundle: artifact %q is not a regular file", artifact.ID)
	}
	if info.Size() != artifact.SizeBytes {
		return fmt.Errorf("bundle: artifact %q content does not match spec", artifact.ID)
	}
	header := &tar.Header{
		Name:    "artifacts/" + artifact.ID,
		Mode:    0o600,
		Size:    artifact.SizeBytes,
		ModTime: time.Unix(0, 0).UTC(),
		Uid:     0,
		Gid:     0,
	}
	if err := writer.WriteHeader(header); err != nil {
		return fmt.Errorf("bundle: write header: %w", err)
	}
	hasher := sha256.New()
	count, err := copyReaderContext(ctx, io.MultiWriter(writer, hasher), file, artifact.SizeBytes)
	if err != nil {
		return err
	}
	if count != artifact.SizeBytes {
		return fmt.Errorf("bundle: artifact %q content does not match spec", artifact.ID)
	}
	var extra [1]byte
	extraCount, extraErr := file.Read(extra[:])
	if extraCount != 0 || (extraErr != nil && !errors.Is(extraErr, io.EOF)) {
		return fmt.Errorf("bundle: artifact %q content does not match spec", artifact.ID)
	}
	if "sha256:"+hex.EncodeToString(hasher.Sum(nil)) != artifact.Digest {
		return fmt.Errorf("bundle: artifact %q content does not match spec", artifact.ID)
	}
	return nil
}

func copyReaderContext(ctx context.Context, dst io.Writer, src io.Reader, limit int64) (int64, error) {
	bufferPtr := copyBufferPool.Get().(*[]byte)
	defer copyBufferPool.Put(bufferPtr)
	buffer := *bufferPtr
	var total int64
	remaining := limit
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return total, fmt.Errorf("bundle: create canceled: %w", err)
		}
		chunk := int64(len(buffer))
		if remaining < chunk {
			chunk = remaining
		}
		n, readErr := src.Read(buffer[:chunk])
		if n > 0 {
			written := 0
			for written < n {
				count, writeErr := dst.Write(buffer[written:n])
				total += int64(count)
				written += count
				if writeErr != nil {
					return total, fmt.Errorf("bundle: write entry: %w", writeErr)
				}
				if count == 0 {
					return total, io.ErrShortWrite
				}
			}
			remaining -= int64(n)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return total, nil
			}
			return total, fmt.Errorf("bundle: read artifact: %w", readErr)
		}
	}
	return total, nil
}

func copyTarEntry(ctx context.Context, dst io.Writer, src io.Reader, limit int64) (int64, error) {
	bufferPtr := copyBufferPool.Get().(*[]byte)
	defer copyBufferPool.Put(bufferPtr)
	buffer := *bufferPtr
	var total int64
	remaining := limit
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		chunk := int64(len(buffer))
		if remaining < chunk {
			chunk = remaining
		}
		n, readErr := src.Read(buffer[:chunk])
		if n > 0 {
			if _, writeErr := dst.Write(buffer[:n]); writeErr != nil {
				return total, writeErr
			}
			total += int64(n)
			remaining -= int64(n)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return total, nil
			}
			return total, readErr
		}
	}
	return total, nil
}

func writeEntry(writer *tar.Writer, name string, data []byte) error {
	header := &tar.Header{
		Name:    name,
		Mode:    0o600,
		Size:    int64(len(data)),
		ModTime: time.Unix(0, 0).UTC(),
		Uid:     0,
		Gid:     0,
	}
	if err := writer.WriteHeader(header); err != nil {
		return fmt.Errorf("bundle: write header: %w", err)
	}
	if _, err := writer.Write(data); err != nil {
		return fmt.Errorf("bundle: write entry: %w", err)
	}
	return nil
}

// RetentionResult reports bundle retention decisions.
type RetentionResult struct {
	Removed []string `json:"removed"`
	Kept    []string `json:"kept"`
}

// Retain keeps the newest keep .bundle files in dir and removes older ones
// deterministically (modtime, then name). Rollback safety: Create writes a
// temporary file and never replaces the target until validation succeeds.
func Retain(dir string, keep int) (RetentionResult, error) {
	if keep < 1 {
		return RetentionResult{}, errors.New("bundle: retention keep must be at least 1")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return RetentionResult{}, errors.New("bundle: retention directory does not exist")
		}
		return RetentionResult{}, fmt.Errorf("bundle: read retention directory: %w", err)
	}
	type candidate struct {
		path    string
		name    string
		modTime time.Time
	}
	var bundles []candidate
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".bundle") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return RetentionResult{}, fmt.Errorf("bundle: stat bundle: %w", err)
		}
		bundles = append(bundles, candidate{path: filepath.Join(dir, entry.Name()), name: entry.Name(), modTime: info.ModTime()})
	}
	slices.SortFunc(bundles, func(a, b candidate) int {
		if !a.modTime.Equal(b.modTime) {
			if a.modTime.After(b.modTime) {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.name, a.name)
	})
	result := RetentionResult{Removed: []string{}, Kept: []string{}}
	for i, bundle := range bundles {
		if i < keep {
			result.Kept = append(result.Kept, bundle.path)
			continue
		}
		if err := os.Remove(bundle.path); err != nil && !os.IsNotExist(err) {
			return result, fmt.Errorf("bundle: remove expired bundle: %w", err)
		}
		result.Removed = append(result.Removed, bundle.path)
	}
	return result, nil
}

func marshalSpec(spec model_spec.Spec) ([]byte, error) {
	data, err := json.Marshal(spec, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("bundle: encode spec: %w", err)
	}
	return data, nil
}

func bundleSafeID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && id != "." && id != ".."
}

func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer handle.Close()
	return handle.Sync()
}
