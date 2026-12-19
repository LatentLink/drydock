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
	commit := strings.Repeat("a", 40)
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
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": commit, "siblings": siblings})
			return
		}
		prefix := "/org/model/resolve/" + commit + "/"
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
	if code, _, _ := runCmd("fetch", "hf://org/model@rev1", "--endpoint", server.URL, "--credential-ref", "env:DRYDOCK_TEST_TOKEN", "--cache", cacheDir); code == 0 {
		t.Fatal("fetch over insecure http without explicit opt-in succeeded")
	}
	if code, out, errOut := runCmd("fetch", "hf://org/model@rev1", "--endpoint", server.URL, "--allow-insecure-http", "--credential-ref", "env:DRYDOCK_TEST_TOKEN", "--cache", cacheDir); code != 0 {
		t.Fatalf("fetch code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut := runCmd("prepare", "hf://org/model@rev1", "--endpoint", server.URL, "--allow-insecure-http", "--credential-ref", "env:DRYDOCK_TEST_TOKEN", "--cache", cacheDir, "--out", outDir, "--format", "gguf", "--quantization", "q4_k_m", "--model-id", "m", "--version", "1")
	if code != 0 {
		t.Fatalf("prepare code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, errOut := runCmd("verify", filepath.Join(outDir, "spec.json")); code != 0 {
		t.Fatalf("verify code=%d err=%s", code, errOut)
	}
	// Missing credential fails closed.
	t.Setenv("DRYDOCK_EMPTY", "")
	if code, _, _ := runCmd("fetch", "hf://org/model@rev1", "--endpoint", server.URL, "--allow-insecure-http", "--credential-ref", "env:DRYDOCK_EMPTY", "--cache", cacheDir); code == 0 {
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

func TestConversionCLIFixtureAndPinnedToolchain(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(sourceDir, "model.safetensors"), []byte("safetensors-data"), 0o600); err != nil {
		t.Fatalf("WriteFile(safetensors) = %v", err)
	}
	toolDir := t.TempDir()
	pythonScript := filepath.Join(toolDir, "python.sh")
	if err := os.WriteFile(pythonScript, []byte("#!/bin/sh\nout=\"\"\nwhile [ $# -gt 0 ]; do\n  if [ \"$1\" = \"--outfile\" ]; then out=\"$2\"; shift 2; else shift; fi\ndone\n[ -n \"$out\" ] || exit 1\nprintf 'converted-f16' > \"$out\"\n"), 0o700); err != nil {
		t.Fatalf("WriteFile(python) = %v", err)
	}
	convertScript := filepath.Join(toolDir, "convert_hf_to_gguf.py")
	convertScriptData := []byte("convert-script\n")
	if err := os.WriteFile(convertScript, convertScriptData, 0o600); err != nil {
		t.Fatalf("WriteFile(convert script) = %v", err)
	}
	quantizeScript := filepath.Join(toolDir, "llama-quantize.sh")
	quantizeData := []byte("#!/bin/sh\n[ $# -ge 3 ] || exit 1\nprintf 'converted-gguf-data' > \"$2\"\n")
	if err := os.WriteFile(quantizeScript, quantizeData, 0o700); err != nil {
		t.Fatalf("WriteFile(quantize) = %v", err)
	}
	convertSum := sha256.Sum256(convertScriptData)
	quantizeSum := sha256.Sum256(quantizeData)
	convertDigest := "sha256:" + hex.EncodeToString(convertSum[:])
	quantizeDigest := "sha256:" + hex.EncodeToString(quantizeSum[:])
	locator := "local://" + filepath.ToSlash(sourceDir)
	baseArgs := func(outDir, convertPin string) []string {
		return []string{
			"prepare", locator, "--out", outDir, "--format", "gguf", "--quantization", "q4_k_m",
			"--model-id", "m", "--version", "1",
			"--toolchain-python", pythonScript,
			"--toolchain-convert-script", convertScript,
			"--toolchain-convert-script-digest", convertPin,
			"--toolchain-quantize", quantizeScript,
			"--toolchain-quantize-digest", quantizeDigest,
			"--toolchain-version", "fixture-v1",
		}
	}
	outDir := filepath.Join(t.TempDir(), "out")
	var out, errOut bytes.Buffer
	if code := run(baseArgs(outDir, convertDigest), &out, &errOut); code != 0 {
		t.Fatalf("conversion prepare code=%d stderr=%s", code, errOut.String())
	}
	converted, err := os.ReadFile(filepath.Join(outDir, "model.gguf"))
	if err != nil || string(converted) != "converted-gguf-data" {
		t.Fatalf("converted model = %q, %v", converted, err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "converted.gguf")); !os.IsNotExist(err) {
		t.Fatalf("intermediate converted.gguf remained: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "config.json")); err != nil {
		t.Fatalf("metadata config not copied to output: %v", err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"verify", filepath.Join(outDir, "spec.json")}, &out, &errOut); code != 0 {
		t.Fatalf("verify converted spec code=%d stderr=%s", code, errOut.String())
	}

	badOut := filepath.Join(t.TempDir(), "bad-out")
	out.Reset()
	errOut.Reset()
	wrongPin := "sha256:" + strings.Repeat("0", 64)
	if code := run(baseArgs(badOut, wrongPin), &out, &errOut); code == 0 {
		t.Fatal("conversion with mismatched tool digest succeeded")
	}
	if _, err := os.Stat(filepath.Join(badOut, "model.gguf")); !os.IsNotExist(err) {
		t.Fatalf("failed conversion left model.gguf: %v", err)
	}
	if _, err := os.Stat(filepath.Join(badOut, "converted.gguf")); !os.IsNotExist(err) {
		t.Fatalf("failed conversion left converted.gguf: %v", err)
	}
	optionOut := filepath.Join(t.TempDir(), "option-out")
	args := baseArgs(optionOut, convertDigest)
	args[7] = "-q4" // --quantization value with leading dash
	out.Reset()
	errOut.Reset()
	if code := run(args, &out, &errOut); code == 0 {
		t.Fatal("conversion with option-like quantization succeeded")
	}
	noToolOut := filepath.Join(t.TempDir(), "notool-out")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"prepare", locator, "--out", noToolOut, "--format", "gguf", "--quantization", "q4_k_m"}, &out, &errOut); code == 0 {
		t.Fatal("prepare without existing GGUF or toolchain succeeded")
	}
}
