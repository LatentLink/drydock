// Package bundle creates and verifies deterministic offline Drydock bundles
// containing a validated drydock-model/v1 spec and its artifact bytes.
package bundle

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/model_spec"
)

const specEntry = "spec.json"

// Create writes a deterministic uncompressed tar bundle and returns its
// sha256 digest. All timestamps/ownership/modes are normalized.
func Create(spec model_spec.Spec, outputPath string) (string, error) {
	if err := spec.Validate(); err != nil {
		return "", err
	}
	if strings.TrimSpace(outputPath) == "" {
		return "", errors.New("bundle: output path is required")
	}
	artifacts := append([]model_spec.Artifact(nil), spec.Artifacts...)
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].ID < artifacts[j].ID })
	seen := map[string]struct{}{}
	for _, artifact := range artifacts {
		if strings.ContainsAny(artifact.ID, `/\`) || artifact.ID == "." || artifact.ID == ".." {
			return "", fmt.Errorf("bundle: artifact id %q is not bundle-safe", artifact.ID)
		}
		if _, exists := seen[artifact.ID]; exists {
			return "", fmt.Errorf("bundle: duplicate artifact id %q", artifact.ID)
		}
		seen[artifact.ID] = struct{}{}
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return "", fmt.Errorf("bundle: create output directory: %w", err)
	}
	tempPath := outputPath + ".tmp"
	file, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("bundle: create bundle: %w", err)
	}
	hasher := sha256.New()
	writer := tar.NewWriter(io.MultiWriter(file, hasher))
	closeWithErr := func(cause error) (string, error) {
		_ = writer.Close()
		_ = file.Close()
		_ = os.Remove(tempPath)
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
		data, readErr := os.ReadFile(artifact.Location)
		if readErr != nil {
			return closeWithErr(fmt.Errorf("bundle: read artifact %q: %w", artifact.ID, readErr))
		}
		digest := digestOf(data)
		if digest != artifact.Digest || int64(len(data)) != artifact.SizeBytes {
			return closeWithErr(fmt.Errorf("bundle: artifact %q content does not match spec", artifact.ID))
		}
		if err := writeEntry(writer, "artifacts/"+artifact.ID, data); err != nil {
			return closeWithErr(err)
		}
	}
	if err := writer.Close(); err != nil {
		_ = file.Close()
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("bundle: finalize bundle: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("bundle: close bundle: %w", err)
	}
	if err := os.Rename(tempPath, outputPath); err != nil {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("bundle: commit bundle: %w", err)
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
}

// Verify validates a bundle's spec and artifact bytes against declared digests/sizes.
func Verify(path string) (model_spec.Spec, error) {
	file, err := os.Open(path)
	if err != nil {
		return model_spec.Spec{}, fmt.Errorf("bundle: open: %w", err)
	}
	defer file.Close()
	reader := tar.NewReader(file)
	var specData []byte
	artifacts := make(map[string][]byte)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return model_spec.Spec{}, errors.New("bundle: malformed archive")
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			return model_spec.Spec{}, errors.New("bundle: read archive entry failed")
		}
		switch {
		case header.Name == specEntry:
			specData = data
		case strings.HasPrefix(header.Name, "artifacts/"):
			artifacts[strings.TrimPrefix(header.Name, "artifacts/")] = data
		default:
			return model_spec.Spec{}, fmt.Errorf("bundle: unexpected archive entry %q", header.Name)
		}
	}
	if len(specData) == 0 {
		return model_spec.Spec{}, errors.New("bundle: spec.json is missing")
	}
	spec, err := model_spec.Decode(specData)
	if err != nil {
		return model_spec.Spec{}, err
	}
	for _, artifact := range spec.Artifacts {
		data, ok := artifacts[artifact.ID]
		if !ok {
			return model_spec.Spec{}, fmt.Errorf("bundle: artifact %q is missing", artifact.ID)
		}
		if digestOf(data) != artifact.Digest || int64(len(data)) != artifact.SizeBytes {
			return model_spec.Spec{}, fmt.Errorf("bundle: artifact %q does not match spec", artifact.ID)
		}
	}
	if len(artifacts) != len(spec.Artifacts) {
		return model_spec.Spec{}, errors.New("bundle: archive contains unexpected artifact entries")
	}
	return spec, nil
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
	sort.Slice(bundles, func(i, j int) bool {
		if !bundles[i].modTime.Equal(bundles[j].modTime) {
			return bundles[i].modTime.After(bundles[j].modTime)
		}
		return bundles[i].name > bundles[j].name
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

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
