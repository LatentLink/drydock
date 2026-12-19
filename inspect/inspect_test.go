package inspect

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestInspectDirValidTextModel(t *testing.T) {
	meta, err := LoadDir(filepath.Join("testdata", "text-model"))
	if err != nil {
		t.Fatalf("LoadDir() = %v", err)
	}
	if !meta.TextOnly || meta.ModelType != "llama" || meta.Architecture != "LlamaForCausalLM" || meta.VocabSize != 32000 {
		t.Fatalf("metadata = %+v", meta)
	}
	if meta.Tokenizer == nil || meta.Tokenizer.Name != "LlamaTokenizer" || meta.Tokenizer.VocabSize != 32000 || meta.Tokenizer.Digest == "" {
		t.Fatalf("tokenizer = %+v", meta.Tokenizer)
	}
	if meta.ChatTemplate == nil || meta.ChatTemplate.Name != "chat_template" || meta.ChatTemplate.Format != "jinja" || meta.ChatTemplate.Digest == "" {
		t.Fatalf("chat template = %+v", meta.ChatTemplate)
	}
	if meta.License == nil || meta.License.SPDX != "Apache-2.0" {
		t.Fatalf("license = %+v", meta.License)
	}
	if meta.Provenance == nil || meta.Provenance.Source != "hf://org/model@rev" {
		t.Fatalf("provenance = %+v", meta.Provenance)
	}
}

func TestInspectTextOnlyAndFailClosed(t *testing.T) {
	base := fstest.MapFS{
		"config.json": {Data: []byte(`{"model_type":"llama","architectures":["LlamaForCausalLM"],"vocab_size":32000}`)},
	}
	if meta, err := Inspect(base); err != nil || !meta.TextOnly || meta.Tokenizer != nil || meta.ChatTemplate != nil {
		t.Fatalf("Inspect(text) meta=%+v err=%v", meta, err)
	}
	tests := []struct {
		name string
		fsys fstest.MapFS
	}{
		{"missing config", fstest.MapFS{}},
		{"malformed config", fstest.MapFS{"config.json": {Data: []byte(`{`)}}},
		{"no identity", fstest.MapFS{"config.json": {Data: []byte(`{}`)}}},
		{"vision config", fstest.MapFS{"config.json": {Data: []byte(`{"model_type":"llama","vision_config":{}}`)}}},
		{"non-text modality", fstest.MapFS{"config.json": {Data: []byte(`{"model_type":"llama","modalities":["image"]}`)}}},
		{"vision model type", fstest.MapFS{"config.json": {Data: []byte(`{"model_type":"qwen2_vl"}`)}}},
		{"malformed tokenizer config", fstest.MapFS{
			"config.json":           {Data: []byte(`{"model_type":"llama"}`)},
			"tokenizer_config.json": {Data: []byte(`{`)},
		}},
		{"template mismatch", fstest.MapFS{
			"config.json":           {Data: []byte(`{"model_type":"llama"}`)},
			"tokenizer_config.json": {Data: []byte(`{"chat_template":"a"}`)},
			"chat_template.jinja":   {Data: []byte("b")},
		}},
		{"empty template file", fstest.MapFS{
			"config.json":         {Data: []byte(`{"model_type":"llama"}`)},
			"chat_template.jinja": {Data: []byte("   ")},
		}},
		{"bad license", fstest.MapFS{"config.json": {Data: []byte(`{"model_type":"llama","license":{}}`)}}},
		{"empty license string", fstest.MapFS{"config.json": {Data: []byte(`{"model_type":"llama","license":""}`)}}},
		{"template array", fstest.MapFS{
			"config.json":           {Data: []byte(`{"model_type":"llama"}`)},
			"tokenizer_config.json": {Data: []byte(`{"chat_template":[{"name":"x"}]}`)},
		}},
		{"bad tokenizer template type", fstest.MapFS{
			"config.json":           {Data: []byte(`{"model_type":"llama"}`)},
			"tokenizer_config.json": {Data: []byte(`{"chat_template":123}`)},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Inspect(test.fsys); err == nil {
				t.Fatal("Inspect() succeeded, want error")
			}
		})
	}
	if _, err := LoadDir(""); err == nil {
		t.Fatal("LoadDir(empty) succeeded")
	}
	if _, err := Inspect(nil); err == nil {
		t.Fatal("Inspect(nil) succeeded")
	}
}

func TestInspectFallbacksAndFrontmatterLicense(t *testing.T) {
	fsys := fstest.MapFS{
		"config.json":    {Data: []byte(`{"architectures":["LlamaForCausalLM"],"vocab_size":8192}`)},
		"tokenizer.json": {Data: []byte(`{}`)},
		"README.md":      {Data: []byte("---\nlicense: mit\n---\n")},
	}
	meta, err := Inspect(fsys)
	if err != nil {
		t.Fatalf("Inspect() = %v", err)
	}
	if meta.ModelType != "LlamaForCausalLM" || meta.Tokenizer == nil || meta.Tokenizer.Name != "tokenizer" {
		t.Fatalf("metadata = %+v", meta)
	}
	if meta.License == nil || meta.License.SPDX != "mit" {
		t.Fatalf("license = %+v", meta.License)
	}
	// Missing tokenizer files must not overclaim metadata.
	meta, err = Inspect(fstest.MapFS{"config.json": {Data: []byte(`{"model_type":"llama"}`)}})
	if err != nil {
		t.Fatalf("Inspect(no tokenizer) = %v", err)
	}
	if meta.Tokenizer != nil || meta.ChatTemplate != nil || meta.License != nil {
		t.Fatalf("unexpected overclaim: %+v", meta)
	}
	// String license and tokenizer_config template fallback.
	meta, err = Inspect(fstest.MapFS{
		"config.json":           {Data: []byte(`{"model_type":"llama","license":"apache-2.0"}`)},
		"tokenizer_config.json": {Data: []byte(`{"chat_template":"{{x}}"}`)},
	})
	if err != nil {
		t.Fatalf("Inspect(fallbacks) = %v", err)
	}
	if meta.License == nil || meta.License.SPDX != "apache-2.0" || meta.ChatTemplate == nil || meta.ChatTemplate.Name != "tokenizer_config" {
		t.Fatalf("metadata = %+v", meta)
	}
	// Directory path wrapper works.
	if _, err := os.Stat(filepath.Join("testdata", "text-model", "config.json")); err != nil {
		t.Fatalf("fixture missing: %v", err)
	}
}
