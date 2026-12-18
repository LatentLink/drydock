package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestPrivateHFFixtureFetchAndPrepare(t *testing.T) {
	const token = "private-secret-token"
	files := map[string][]byte{}
	for _, name := range []string{"config.json", "tokenizer_config.json", "chat_template.jinja", "README.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "inspect", "testdata", "text-model", name))
		if err != nil {
			t.Fatalf("ReadFile(%s) = %v", name, err)
		}
		files[name] = data
	}
	files["model.gguf"] = []byte("gguf-data")
	sum := sha256.Sum256(files["model.gguf"])
	ggufDigest := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/models/org/model/revision/rev1" {
			siblings := []map[string]any{}
			for name, data := range files {
				entry := map[string]any{"rfilename": name, "size": len(data)}
				if name == "model.gguf" {
					entry["lfs"] = map[string]any{"oid": ggufDigest, "size": len(data)}
				}
				siblings = append(siblings, entry)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": "commit123", "siblings": siblings})
			return
		}
		const prefix = "/org/model/resolve/commit123/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		data, ok := files[strings.TrimPrefix(r.URL.Path, prefix)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	t.Setenv("DRYDOCK_TEST_TOKEN", token)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	outDir := filepath.Join(t.TempDir(), "out")
	runCmd := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := run(args, &out, &errOut)
		if strings.Contains(out.String()+errOut.String(), token) {
			t.Fatalf("command output leaked token: %s%s", out.String(), errOut.String())
		}
		return code, out.String(), errOut.String()
	}
	if code, out, errOut := runCmd("fetch", "hf://org/model@rev1", "--endpoint", server.URL, "--credential-ref", "env:DRYDOCK_TEST_TOKEN", "--cache", cacheDir); code != 0 {
		t.Fatalf("fetch code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut := runCmd("prepare", "hf://org/model@rev1", "--endpoint", server.URL, "--credential-ref", "env:DRYDOCK_TEST_TOKEN", "--cache", cacheDir, "--out", outDir, "--format", "gguf", "--quantization", "q4_k_m", "--model-id", "m", "--version", "1")
	if code != 0 {
		t.Fatalf("prepare code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, errOut := runCmd("verify", filepath.Join(outDir, "spec.json")); code != 0 {
		t.Fatalf("verify code=%d err=%s", code, errOut)
	}
	// Missing credential fails closed.
	t.Setenv("DRYDOCK_EMPTY", "")
	if code, _, _ := runCmd("fetch", "hf://org/model@rev1", "--endpoint", server.URL, "--credential-ref", "env:DRYDOCK_EMPTY", "--cache", cacheDir); code == 0 {
		t.Fatal("fetch with empty credential succeeded")
	}
}

func TestCLISecretResolver(t *testing.T) {
	t.Setenv("DRYDOCK_RESOLVER_TOKEN", "value")
	resolver := cliSecretResolver{}
	value, err := resolver.Resolve(context.Background(), "env:DRYDOCK_RESOLVER_TOKEN")
	if err != nil || value != "value" {
		t.Fatalf("Resolve(env) = %q, %v", value, err)
	}
	if _, err := resolver.Resolve(context.Background(), "env:DRYDOCK_MISSING_TOKEN"); err == nil {
		t.Fatal("Resolve(missing env) succeeded")
	}
	if _, err := resolver.Resolve(context.Background(), "env:"); err == nil {
		t.Fatal("Resolve(empty ref) succeeded")
	}
	if _, err := resolver.Resolve(context.Background(), "keyring://x"); err == nil {
		t.Fatal("Resolve(unsupported scheme) succeeded")
	}
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("file-token\n"), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	if value, err := resolver.Resolve(context.Background(), "file:"+file); err != nil || value != "file-token" {
		t.Fatalf("Resolve(file) = %q, %v", value, err)
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatalf("Chmod() = %v", err)
	}
	if _, err := resolver.Resolve(context.Background(), "file:"+file); err == nil {
		t.Fatal("Resolve(loose permissions) succeeded")
	}
	if _, err := resolver.Resolve(context.Background(), "file:"+filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("Resolve(missing file) succeeded")
	}
}
