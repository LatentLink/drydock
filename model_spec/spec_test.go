package model_spec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeValidFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "valid.json"))
	if err != nil {
		t.Fatalf("ReadFile(valid.json) = %v", err)
	}
	spec, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode(valid.json) = %v", err)
	}
	if spec.SchemaVersion != SchemaVersion {
		t.Fatalf("SchemaVersion = %q, want %q", spec.SchemaVersion, SchemaVersion)
	}
	if spec.ModelID != "scout-model" || spec.Source != "hf://org/model@abc123def" {
		t.Fatalf("decoded identity = %+v", spec)
	}
	if len(spec.Artifacts) != 2 {
		t.Fatalf("len(Artifacts) = %d, want 2", len(spec.Artifacts))
	}
	if spec.Tokenizer == nil || spec.Tokenizer.VocabSize != 32000 {
		t.Fatalf("Tokenizer = %+v", spec.Tokenizer)
	}
	if spec.ChatTemplate == nil || spec.License == nil {
		t.Fatalf("expected chat_template and license")
	}
	if spec.Provenance.Source == "" {
		t.Fatal("Provenance.Source is empty")
	}
}

func TestDecodeInvalidFixtures(t *testing.T) {
	tests := []struct {
		file    string
		wantErr string
	}{
		{"invalid_unknown_field.json", "unknown object member"},
		{"invalid_schema_version.json", "schema_version"},
		{"invalid_primary_digest.json", "primary artifact digest"},
		{"invalid_primary_path.json", "no artifact location equals artifact_path"},
		{"invalid_duplicate_artifact_id.json", "duplicates"},
		{"invalid_hash_format.json", "sha256:<64-hex>"},
		{"invalid_missing_source.json", "source must not be empty"},
		{"invalid_no_artifacts.json", "artifacts must not be empty"},
		{"invalid_missing_tokenizer_digest.json", "tokenizer.digest"},
		{"invalid_chat_template_digest.json", "chat_template.digest"},
	}
	for _, test := range tests {
		t.Run(test.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", test.file))
			if err != nil {
				t.Fatalf("ReadFile(%s) = %v", test.file, err)
			}
			_, err = Decode(data)
			if err == nil {
				t.Fatalf("Decode(%s) succeeded, want error containing %q", test.file, test.wantErr)
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("Decode(%s) error = %q, want substring %q", test.file, err, test.wantErr)
			}
		})
	}
}

func TestDecodeRejectsTrailingAndMalformedJSON(t *testing.T) {
	valid, err := os.ReadFile(filepath.Join("testdata", "valid.json"))
	if err != nil {
		t.Fatalf("ReadFile(valid.json) = %v", err)
	}
	for name, data := range map[string]string{
		"trailing-value":  string(valid) + ` {"schema_version":"x"}`,
		"malformed":       `{"schema_version":`,
		"empty":           ``,
		"case-variant":    strings.Replace(string(valid), `"schema_version"`, `"Schema_Version"`, 1),
		"duplicate-field": strings.Replace(string(valid), `"model_id": "scout-model"`, `"model_id": "x", "model_id": "scout-model"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode([]byte(data)); err == nil {
				t.Fatalf("Decode(%s) succeeded, want error", name)
			}
		})
	}
}

func TestValidateRejectsInvalidMetadataAndArtifacts(t *testing.T) {
	base := validSpec(t)
	tests := []struct {
		name    string
		mutate  func(*Spec)
		wantErr string
	}{
		{
			name:    "uppercase digest",
			mutate:  func(s *Spec) { s.Hash = "sha256:" + strings.Repeat("A", 64); s.Artifacts[0].Digest = s.Hash },
			wantErr: "lowercase sha256:<64-hex>",
		},
		{
			name:    "primary format mismatch",
			mutate:  func(s *Spec) { s.Artifacts[0].Format = "safetensors" },
			wantErr: "primary artifact format",
		},
		{
			name:    "primary quantization mismatch",
			mutate:  func(s *Spec) { s.Artifacts[0].Quantization = "q8_0" },
			wantErr: "primary artifact quantization",
		},
		{
			name:    "duplicate artifact location",
			mutate:  func(s *Spec) { s.Artifacts[1].Location = s.Artifacts[0].Location },
			wantErr: "location duplicates",
		},
		{
			name:    "empty model id",
			mutate:  func(s *Spec) { s.ModelID = " " },
			wantErr: "model_id must not be empty",
		},
		{
			name:    "empty version",
			mutate:  func(s *Spec) { s.Version = "" },
			wantErr: "version must not be empty",
		},
		{
			name:    "empty format",
			mutate:  func(s *Spec) { s.Format = "" },
			wantErr: "format must not be empty",
		},
		{
			name:    "empty provenance source",
			mutate:  func(s *Spec) { s.Provenance.Source = "" },
			wantErr: "provenance.source must not be empty",
		},
		{
			name:    "artifact missing id",
			mutate:  func(s *Spec) { s.Artifacts[0].ID = "" },
			wantErr: "artifacts[0].id must not be empty",
		},
		{
			name:    "artifact missing kind",
			mutate:  func(s *Spec) { s.Artifacts[0].Kind = "" },
			wantErr: "artifacts[0].kind must not be empty",
		},
		{
			name:    "artifact missing platform",
			mutate:  func(s *Spec) { s.Artifacts[0].Platform = "" },
			wantErr: "artifacts[0].platform must not be empty",
		},
		{
			name:    "artifact missing format",
			mutate:  func(s *Spec) { s.Artifacts[0].Format = "" },
			wantErr: "artifacts[0].format must not be empty",
		},
		{
			name:    "artifact missing digest",
			mutate:  func(s *Spec) { s.Artifacts[0].Digest = "" },
			wantErr: "artifacts[0].digest must not be empty",
		},
		{
			name:    "artifact missing location",
			mutate:  func(s *Spec) { s.Artifacts[0].Location = "" },
			wantErr: "artifacts[0].location must not be empty",
		},
		{
			name:    "artifact negative size",
			mutate:  func(s *Spec) { s.Artifacts[0].SizeBytes = -1 },
			wantErr: "size_bytes must be non-negative",
		},
		{
			name:    "tokenizer empty name",
			mutate:  func(s *Spec) { s.Tokenizer.Name = "" },
			wantErr: "tokenizer.name must not be empty",
		},
		{
			name:    "tokenizer negative vocab",
			mutate:  func(s *Spec) { s.Tokenizer.VocabSize = -1 },
			wantErr: "tokenizer.vocab_size must be non-negative",
		},
		{
			name:    "tokenizer missing digest",
			mutate:  func(s *Spec) { s.Tokenizer.Digest = "" },
			wantErr: "tokenizer.digest",
		},
		{
			name:    "chat template invalid digest",
			mutate:  func(s *Spec) { s.ChatTemplate.Digest = "sha256:short" },
			wantErr: "chat_template.digest",
		},
		{
			name:    "chat template empty name",
			mutate:  func(s *Spec) { s.ChatTemplate.Name = "" },
			wantErr: "chat_template.name must not be empty",
		},
		{
			name:    "license empty metadata",
			mutate:  func(s *Spec) { s.License = &License{} },
			wantErr: "license must set spdx or name",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			spec := base
			spec.Artifacts = append([]Artifact(nil), base.Artifacts...)
			spec.Tokenizer = cloneTokenizer(base.Tokenizer)
			spec.ChatTemplate = cloneChatTemplate(base.ChatTemplate)
			spec.License = cloneLicense(base.License)
			test.mutate(&spec)
			err := spec.Validate()
			if err == nil {
				t.Fatalf("Validate() succeeded, want error containing %q", test.wantErr)
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("Validate() error = %q, want substring %q", err, test.wantErr)
			}
		})
	}
}

func TestRoundTripJSON(t *testing.T) {
	spec := validSpec(t)
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	decoded, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode(Marshal()) = %v", err)
	}
	if decoded.ModelID != spec.ModelID || decoded.Hash != spec.Hash || len(decoded.Artifacts) != len(spec.Artifacts) {
		t.Fatalf("round-trip mismatch: %+v", decoded)
	}
}

func validSpec(t *testing.T) Spec {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "valid.json"))
	if err != nil {
		t.Fatalf("ReadFile(valid.json) = %v", err)
	}
	spec, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode(valid.json) = %v", err)
	}
	return spec
}

func cloneTokenizer(in *Tokenizer) *Tokenizer {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func cloneChatTemplate(in *ChatTemplate) *ChatTemplate {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func cloneLicense(in *License) *License {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
