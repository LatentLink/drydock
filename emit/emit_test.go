package emit

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/LatentLink/drydock/model_spec"
)

func TestEmitAndWriteSpec(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"config.json", "tokenizer_config.json", "chat_template.jinja", "README.md"} {
		data, err := os.ReadFile(filepath.Join("..", "inspect", "testdata", "text-model", name))
		if err != nil {
			t.Fatalf("ReadFile(%s) = %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatalf("WriteFile(%s) = %v", name, err)
		}
	}
	artifact := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(artifact, []byte("gguf-data"), 0o600); err != nil {
		t.Fatalf("WriteFile(artifact) = %v", err)
	}
	spec, err := Emit(Request{
		Source: "local://mirror", ModelID: "scout-model", Version: "1.0.0", Variant: "gguf-q4",
		Format: "gguf", Quantization: "q4_k_m", ArtifactPath: artifact, MetadataDir: dir, Platform: "linux-amd64",
	})
	if err != nil {
		t.Fatalf("Emit() = %v", err)
	}
	if spec.Hash == "" || spec.Tokenizer == nil || spec.ChatTemplate == nil || spec.License == nil || len(spec.Artifacts) != 5 {
		t.Fatalf("spec = %+v", spec)
	}
	if spec.Artifacts[0].Location != artifact || spec.Artifacts[0].SizeBytes != 9 {
		t.Fatalf("artifact = %+v", spec.Artifacts[0])
	}
	if spec.Tokenizer.Digest == "" || spec.ChatTemplate.Digest == "" {
		t.Fatalf("metadata digests missing: tokenizer=%+v chat=%+v", spec.Tokenizer, spec.ChatTemplate)
	}
	artifactIDs := map[string]bool{}
	for _, artifact := range spec.Artifacts[1:] {
		artifactIDs[artifact.ID] = true
		if artifact.Digest == "" || artifact.SizeBytes <= 0 {
			t.Fatalf("metadata artifact = %+v", artifact)
		}
	}
	for _, id := range []string{"config", "tokenizer-config", "chat-template", "model-card"} {
		if !artifactIDs[id] {
			t.Fatalf("missing metadata artifact %q in %v", id, artifactIDs)
		}
	}
	specPath := filepath.Join(dir, "spec.json")
	if err := Write(specPath, spec); err != nil {
		t.Fatalf("Write() = %v", err)
	}
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("ReadFile(spec) = %v", err)
	}
	decoded, err := model_spec.Decode(data)
	if err != nil {
		t.Fatalf("model_spec.Decode() = %v", err)
	}
	if decoded.ModelID != spec.ModelID || decoded.Hash != spec.Hash {
		t.Fatalf("decoded = %+v", decoded)
	}
	// Invalid requests fail closed.
	if _, err := Emit(Request{}); err == nil {
		t.Fatal("Emit(empty) succeeded")
	}
	if _, err := Emit(Request{Source: "s", ModelID: "m", Version: "1", Format: "gguf", ArtifactPath: filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("Emit(missing artifact) succeeded")
	}
	if err := Write(specPath, model_spec.Spec{}); err == nil {
		t.Fatal("Write(invalid spec) succeeded")
	}
}

func TestEmitMetadataDigestsAndRejectsMissingConfig(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(artifact, []byte("gguf-data"), 0o600); err != nil {
		t.Fatalf("WriteFile(artifact) = %v", err)
	}
	config := []byte(`{"model_type":"llama","vocab_size":32000}`)
	tokenizer := []byte(`{"tokenizer_class":"LlamaTokenizer","chat_template":"{{x}}"}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), config, 0o600); err != nil {
		t.Fatalf("WriteFile(config) = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tokenizer_config.json"), tokenizer, 0o600); err != nil {
		t.Fatalf("WriteFile(tokenizer) = %v", err)
	}
	spec, err := Emit(Request{
		Source: "local://mirror", ModelID: "m", Version: "1", Format: "gguf", ArtifactPath: artifact, MetadataDir: dir,
	})
	if err != nil {
		t.Fatalf("Emit() = %v", err)
	}
	if spec.Tokenizer == nil || spec.Tokenizer.Digest != testSHA256(tokenizer) {
		t.Fatalf("tokenizer = %+v", spec.Tokenizer)
	}
	if spec.ChatTemplate == nil || spec.ChatTemplate.Digest != testSHA256(tokenizer) {
		t.Fatalf("chat_template = %+v", spec.ChatTemplate)
	}
	if _, err := Emit(Request{
		Source: "local://mirror", ModelID: "m", Version: "1", Format: "gguf", ArtifactPath: artifact, MetadataDir: t.TempDir(),
	}); err == nil {
		t.Fatal("Emit(metadata missing config) succeeded")
	}
}

func testSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
