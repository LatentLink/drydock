package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineWorkflowCLI(t *testing.T) {
	sourceDir := t.TempDir()
	for _, name := range []string{"config.json", "tokenizer_config.json", "chat_template.jinja", "README.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "inspect", "testdata", "text-model", name))
		if err != nil {
			t.Fatalf("ReadFile(%s) = %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(sourceDir, name), data, 0o600); err != nil {
			t.Fatalf("WriteFile(%s) = %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "model.gguf"), []byte("gguf-data"), 0o600); err != nil {
		t.Fatalf("WriteFile(model) = %v", err)
	}
	locator := "local://" + filepath.ToSlash(sourceDir)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	outDir := filepath.Join(t.TempDir(), "out")

	runOK := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("run(%v) = %d, stderr=%s", args, code, errOut.String())
		}
		return out.String()
	}
	if out := runOK("resolve", locator); !strings.Contains(out, `"immutable_id"`) || !strings.Contains(out, `"model.gguf"`) {
		t.Fatalf("resolve output = %s", out)
	}
	if out := runOK("fetch", locator, "--cache", cacheDir); !strings.Contains(out, `"key"`) {
		t.Fatalf("fetch output = %s", out)
	}
	if out := runOK("prepare", locator, "--out", outDir, "--format", "gguf", "--quantization", "q4_k_m", "--model-id", "m", "--version", "1"); !strings.Contains(out, `"spec_path"`) {
		t.Fatalf("prepare output = %s", out)
	}
	specPath := filepath.Join(outDir, "spec.json")
	if out := runOK("verify", specPath); !strings.Contains(out, `"valid":true`) {
		t.Fatalf("verify spec output = %s", out)
	}
	bundlePath := filepath.Join(outDir, "model.bundle")
	if out := runOK("bundle", outDir, "--out", bundlePath, "--retain", "1"); !strings.Contains(out, `"digest"`) {
		t.Fatalf("bundle output = %s", out)
	}
	if out := runOK("verify", bundlePath); !strings.Contains(out, `"valid":true`) {
		t.Fatalf("verify bundle output = %s", out)
	}
	if out := runOK("version"); !strings.Contains(out, "drydock") {
		t.Fatalf("version output = %s", out)
	}

	badTests := []struct {
		name string
		args []string
	}{
		{"no args", nil},
		{"unknown", []string{"bogus"}},
		{"missing locator", []string{"resolve"}},
		{"bad locator", []string{"resolve", "nonsense"}},
		{"missing verify target", []string{"verify"}},
		{"missing bundle file", []string{"verify", filepath.Join(outDir, "missing.bundle")}},
		{"prepare missing out", []string{"prepare", locator}},
		{"prepare non-local", []string{"prepare", "hf://org/model@rev", "--out", outDir}},
		{"bundle missing out", []string{"bundle", specPath}},
	}
	for _, test := range badTests {
		t.Run(test.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(test.args, &out, &errOut); code == 0 {
				t.Fatalf("run(%v) succeeded, want failure", test.args)
			}
		})
	}
}
