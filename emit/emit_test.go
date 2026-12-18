package emit

import (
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
	if spec.Hash == "" || spec.Tokenizer == nil || spec.ChatTemplate == nil || spec.License == nil || len(spec.Artifacts) != 1 {
		t.Fatalf("spec = %+v", spec)
	}
	if spec.Artifacts[0].Location != artifact || spec.Artifacts[0].SizeBytes != 9 {
		t.Fatalf("artifact = %+v", spec.Artifacts[0])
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
