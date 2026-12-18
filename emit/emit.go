// Package emit builds deterministic drydock-model/v1 specs from prepared local
// artifacts and inspected metadata. It never creates engine.ModelDescriptor
// values and imports only stdlib + Drydock core packages.
package emit

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/inspect"
	"github.com/LatentLink/drydock/model_spec"
)

// Request describes one prepared artifact to emit as a spec.
type Request struct {
	Source       string
	ModelID      string
	Version      string
	Variant      string
	Format       string
	Quantization string
	ArtifactPath string
	MetadataDir  string
	MetadataFS   fs.FS
	Platform     string
	Provenance   *model_spec.Provenance
}

// Emit builds and validates a drydock-model/v1 spec from prepared artifacts.
func Emit(req Request) (model_spec.Spec, error) {
	required := []struct {
		name  string
		value string
	}{
		{"source", req.Source},
		{"model_id", req.ModelID},
		{"version", req.Version},
		{"format", req.Format},
		{"artifact_path", req.ArtifactPath},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return model_spec.Spec{}, fmt.Errorf("emit: %s is required", field.name)
		}
	}
	artifactPath := filepath.Clean(req.ArtifactPath)
	info, err := os.Stat(artifactPath)
	if err != nil || !info.Mode().IsRegular() {
		return model_spec.Spec{}, errors.New("emit: primary artifact must be an existing regular file")
	}
	digest, size, err := fileDigest(artifactPath)
	if err != nil {
		return model_spec.Spec{}, fmt.Errorf("emit: hash artifact: %w", err)
	}
	platform := strings.TrimSpace(req.Platform)
	if platform == "" {
		platform = runtime.GOOS + "-" + runtime.GOARCH
	}
	artifact := model_spec.Artifact{
		ID:           "primary",
		Kind:         "weights",
		Platform:     platform,
		Format:       req.Format,
		Quantization: req.Quantization,
		Digest:       digest,
		Location:     artifactPath,
		SizeBytes:    size,
	}
	spec := model_spec.Spec{
		SchemaVersion: model_spec.SchemaVersion,
		Source:        req.Source,
		ModelID:       req.ModelID,
		Version:       req.Version,
		Variant:       req.Variant,
		Format:        req.Format,
		Quantization:  req.Quantization,
		ArtifactPath:  artifactPath,
		Hash:          digest,
		Provenance:    model_spec.Provenance{Source: req.Source},
		Artifacts:     []model_spec.Artifact{artifact},
	}
	if req.MetadataFS != nil || strings.TrimSpace(req.MetadataDir) != "" {
		var meta inspect.Metadata
		var inspectErr error
		if req.MetadataFS != nil {
			meta, inspectErr = inspect.Inspect(req.MetadataFS)
		} else {
			meta, inspectErr = inspect.LoadDir(req.MetadataDir)
		}
		if inspectErr != nil {
			return model_spec.Spec{}, fmt.Errorf("emit: inspect metadata: %w", inspectErr)
		}
		spec.Tokenizer = meta.Tokenizer
		spec.ChatTemplate = meta.ChatTemplate
		spec.License = meta.License
		if meta.Provenance != nil && strings.TrimSpace(meta.Provenance.Source) != "" {
			spec.Provenance = *meta.Provenance
		}
	}
	if req.Provenance != nil {
		spec.Provenance = *req.Provenance
	}
	if err := spec.Validate(); err != nil {
		return model_spec.Spec{}, err
	}
	return spec, nil
}

// Write atomically writes a validated spec as deterministic JSON.
func Write(path string, spec model_spec.Spec) error {
	if err := spec.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(spec, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("emit: encode spec: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("emit: create spec directory: %w", err)
	}
	tempPath := path + ".tmp"
	if err := os.WriteFile(tempPath, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("emit: write spec: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("emit: commit spec: %w", err)
	}
	return nil
}

func fileDigest(path string) (string, int64, error) {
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
