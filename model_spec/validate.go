package model_spec

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// Validate checks a spec's schema version, canonical fields, digest/path
// semantics, and artifact invariants.
func (s Spec) Validate() error {
	if s.SchemaVersion != SchemaVersion {
		return fmt.Errorf("model_spec: schema_version must be %q, got %q", SchemaVersion, s.SchemaVersion)
	}
	required := []struct {
		name  string
		value string
	}{
		{"source", s.Source},
		{"model_id", s.ModelID},
		{"version", s.Version},
		{"format", s.Format},
		{"artifact_path", s.ArtifactPath},
		{"hash", s.Hash},
		{"provenance.source", s.Provenance.Source},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("model_spec: %s must not be empty", field.name)
		}
	}
	if err := validateSHA256("hash", s.Hash); err != nil {
		return err
	}
	if len(s.Artifacts) == 0 {
		return fmt.Errorf("model_spec: artifacts must not be empty")
	}
	seen := make(map[string]struct{}, len(s.Artifacts))
	seenLocations := make(map[string]struct{}, len(s.Artifacts))
	primaryIndex := -1
	for i, artifact := range s.Artifacts {
		if err := validateArtifact(i, artifact); err != nil {
			return err
		}
		if _, ok := seen[artifact.ID]; ok {
			return fmt.Errorf("model_spec: artifacts[%d].id duplicates %q", i, artifact.ID)
		}
		seen[artifact.ID] = struct{}{}
		if _, ok := seenLocations[artifact.Location]; ok {
			return fmt.Errorf("model_spec: artifacts[%d].location duplicates %q", i, artifact.Location)
		}
		seenLocations[artifact.Location] = struct{}{}
		if artifact.Location == s.ArtifactPath {
			if primaryIndex != -1 {
				return fmt.Errorf("model_spec: multiple artifacts have location equal to artifact_path %q", s.ArtifactPath)
			}
			primaryIndex = i
		}
	}
	if primaryIndex == -1 {
		return fmt.Errorf("model_spec: no artifact location equals artifact_path %q", s.ArtifactPath)
	}
	primary := s.Artifacts[primaryIndex]
	if primary.Digest != s.Hash {
		return fmt.Errorf("model_spec: primary artifact digest %q does not equal hash %q", primary.Digest, s.Hash)
	}
	if primary.Format != s.Format {
		return fmt.Errorf("model_spec: primary artifact format %q does not equal format %q", primary.Format, s.Format)
	}
	if s.Quantization != "" && primary.Quantization != s.Quantization {
		return fmt.Errorf("model_spec: primary artifact quantization %q does not equal quantization %q", primary.Quantization, s.Quantization)
	}
	if s.Tokenizer != nil {
		if strings.TrimSpace(s.Tokenizer.Name) == "" {
			return fmt.Errorf("model_spec: tokenizer.name must not be empty when tokenizer is set")
		}
		if s.Tokenizer.VocabSize < 0 {
			return fmt.Errorf("model_spec: tokenizer.vocab_size must be non-negative")
		}
		if err := validateSHA256("tokenizer.digest", s.Tokenizer.Digest); err != nil {
			return err
		}
	}
	if s.ChatTemplate != nil {
		if strings.TrimSpace(s.ChatTemplate.Name) == "" {
			return fmt.Errorf("model_spec: chat_template.name must not be empty when chat_template is set")
		}
		if err := validateSHA256("chat_template.digest", s.ChatTemplate.Digest); err != nil {
			return err
		}
	}
	if s.License != nil && strings.TrimSpace(s.License.SPDX) == "" && strings.TrimSpace(s.License.Name) == "" {
		return fmt.Errorf("model_spec: license must set spdx or name when license is present")
	}
	return nil
}

func validateArtifact(index int, artifact Artifact) error {
	required := []struct {
		name  string
		value string
	}{
		{"id", artifact.ID},
		{"kind", artifact.Kind},
		{"platform", artifact.Platform},
		{"format", artifact.Format},
		{"digest", artifact.Digest},
		{"location", artifact.Location},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("model_spec: artifacts[%d].%s must not be empty", index, field.name)
		}
	}
	if err := validateSHA256(fmt.Sprintf("artifacts[%d].digest", index), artifact.Digest); err != nil {
		return err
	}
	if artifact.SizeBytes < 0 {
		return fmt.Errorf("model_spec: artifacts[%d].size_bytes must be non-negative", index)
	}
	return nil
}

func validateSHA256(field, value string) error {
	const prefix = "sha256:"
	if !strings.HasPrefix(value, prefix) {
		return fmt.Errorf("model_spec: %s must use lowercase sha256:<64-hex> format", field)
	}
	hexValue := strings.TrimPrefix(value, prefix)
	if strings.ToLower(hexValue) != hexValue {
		return fmt.Errorf("model_spec: %s must use lowercase sha256:<64-hex> format", field)
	}
	decoded, err := hex.DecodeString(hexValue)
	if err != nil || len(decoded) != 32 {
		return fmt.Errorf("model_spec: %s must use lowercase sha256:<64-hex> format", field)
	}
	return nil
}
