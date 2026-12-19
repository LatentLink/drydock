// Package emit builds deterministic drydock-model/v1 specs from prepared local
// artifacts and inspected metadata. It never creates engine.ModelDescriptor
// values and imports only stdlib + Drydock core packages.
package emit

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
	"runtime"
	"strings"
	"sync"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/inspect"
	"github.com/LatentLink/drydock/model_spec"
)

const copyBufferSize = 1 << 20

var hashBufferPool = sync.Pool{
	New: func() any {
		buffer := make([]byte, copyBufferSize)
		return &buffer
	},
}

var metadataArtifacts = []struct {
	name   string
	id     string
	kind   string
	format string
}{
	{"config.json", "config", "metadata", "json"},
	{"tokenizer_config.json", "tokenizer-config", "tokenizer", "json"},
	{"tokenizer.json", "tokenizer", "tokenizer", "json"},
	{"chat_template.jinja", "chat-template", "chat-template", "jinja"},
	{"README.md", "model-card", "metadata", "markdown"},
}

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
	return BuildContext(context.Background(), req)
}

// BuildContext builds and validates a drydock-model/v1 spec, streaming
// large artifact/metadata hashing with context cancellation.
func BuildContext(ctx context.Context, req Request) (model_spec.Spec, error) {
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
	digest, size, err := fileDigestContext(ctx, artifactPath)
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
	metadataInspected := false
	if req.MetadataFS != nil || strings.TrimSpace(req.MetadataDir) != "" {
		metadataInspected = true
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
	if metadataInspected && strings.TrimSpace(req.MetadataDir) != "" {
		metadataDir := filepath.Clean(req.MetadataDir)
		for _, def := range metadataArtifacts {
			digest, size, found, err := metadataFileDigest(ctx, req.MetadataFS, metadataDir, def.name)
			if err != nil {
				return model_spec.Spec{}, fmt.Errorf("emit: hash metadata %s: %w", def.name, err)
			}
			if !found {
				continue
			}
			spec.Artifacts = append(spec.Artifacts, model_spec.Artifact{
				ID:        def.id,
				Kind:      def.kind,
				Platform:  "any",
				Format:    def.format,
				Digest:    digest,
				Location:  filepath.Join(metadataDir, def.name),
				SizeBytes: size,
			})
		}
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
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("emit: create spec directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".spec-*.tmp")
	if err != nil {
		return fmt.Errorf("emit: create spec temp: %w", err)
	}
	tempPath := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("emit: set spec permissions: %w", err)
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		return fmt.Errorf("emit: write spec: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("emit: sync spec: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("emit: close spec: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("emit: commit spec: %w", err)
	}
	cleanup = false
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("emit: sync spec directory: %w", err)
	}
	return nil
}

func metadataFileDigest(ctx context.Context, metadataFS fs.FS, metadataDir, name string) (string, int64, bool, error) {
	if metadataFS != nil {
		info, err := fs.Stat(metadataFS, name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return "", 0, false, nil
			}
			return "", 0, false, err
		}
		if !info.Mode().IsRegular() {
			return "", 0, false, fmt.Errorf("%s is not a regular file", name)
		}
		file, err := metadataFS.Open(name)
		if err != nil {
			return "", 0, false, err
		}
		defer file.Close()
		digest, size, err := hashReaderContext(ctx, file)
		return digest, size, true, err
	}
	path := filepath.Join(metadataDir, name)
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", 0, false, nil
		}
		return "", 0, false, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, false, fmt.Errorf("%s is not a regular file", name)
	}
	digest, size, err := fileDigestContext(ctx, path)
	return digest, size, true, err
}

func fileDigestContext(ctx context.Context, path string) (string, int64, error) {
	handle, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer handle.Close()
	return hashReaderContext(ctx, handle)
}

func hashReaderContext(ctx context.Context, reader io.Reader) (string, int64, error) {
	bufferPtr := hashBufferPool.Get().(*[]byte)
	defer hashBufferPool.Put(bufferPtr)
	buffer := *bufferPtr
	hasher := sha256.New()
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return "", total, err
		}
		n, readErr := reader.Read(buffer)
		if n > 0 {
			if _, err := hasher.Write(buffer[:n]); err != nil {
				return "", total, err
			}
			total += int64(n)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), total, nil
			}
			return "", total, readErr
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
