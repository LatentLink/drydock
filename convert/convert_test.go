package convert

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSelectVariantDeterministic(t *testing.T) {
	available := []Variant{
		{ID: "z-safetensors", Format: "safetensors", Quantization: "none"},
		{ID: "b-gguf-q4", Format: "gguf", Quantization: "q4_k_m"},
		{ID: "a-gguf-q4", Format: "gguf", Quantization: "q4_k_m"},
	}
	selected, err := SelectVariant(available, "", "")
	if err != nil || selected.ID != "a-gguf-q4" {
		t.Fatalf("SelectVariant(default) = %+v, %v", selected, err)
	}
	selected, err = SelectVariant(available, "gguf", "q4_k_m")
	if err != nil || selected.ID != "a-gguf-q4" {
		t.Fatalf("SelectVariant(gguf q4) = %+v, %v", selected, err)
	}
	selected, err = SelectVariant(available, "safetensors", "")
	if err != nil || selected.ID != "z-safetensors" {
		t.Fatalf("SelectVariant(safetensors) = %+v, %v", selected, err)
	}
	if _, err := SelectVariant(nil, "", ""); err == nil {
		t.Fatal("SelectVariant(empty) succeeded")
	}
	if _, err := SelectVariant(available, "gguf", "q8_0"); err == nil {
		t.Fatal("SelectVariant(no match) succeeded")
	}
	if _, err := SelectVariant([]Variant{{ID: "", Format: "gguf"}}, "", ""); err == nil {
		t.Fatal("SelectVariant(invalid variant) succeeded")
	}
}

func TestValidateArchitecture(t *testing.T) {
	for _, modelType := range []string{"llama", "Mistral", "qwen2", "gemma"} {
		if err := ValidateArchitecture(modelType); err != nil {
			t.Fatalf("ValidateArchitecture(%q) = %v", modelType, err)
		}
	}
	for _, modelType := range []string{"", "qwen2_vl", "vision", "unknown"} {
		if err := ValidateArchitecture(modelType); err == nil {
			t.Fatalf("ValidateArchitecture(%q) succeeded", modelType)
		}
	}
}

type recordingRunner struct {
	commands []Command
	write    bool
	failAt   int
}

func (r *recordingRunner) Run(_ context.Context, executable string, args []string) error {
	r.commands = append(r.commands, Command{Executable: executable, Args: append([]string(nil), args...)})
	if r.failAt > 0 && len(r.commands) == r.failAt {
		return errors.New("injected runner failure")
	}
	if r.write && len(args) >= 3 {
		if output := args[len(args)-2]; strings.HasSuffix(output, ".gguf") {
			if err := os.WriteFile(output, []byte("gguf-data"), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

func fixtureToolchain(t *testing.T, runner CommandRunner) Toolchain {
	t.Helper()
	dir := t.TempDir()
	pythonPath := filepath.Join(dir, "python")
	convertScript := filepath.Join(dir, "convert_hf_to_gguf.py")
	quantizeBinary := filepath.Join(dir, "llama-quantize")
	for path, content := range map[string]string{
		pythonPath:     "python-fixture\n",
		convertScript:  "convert-script-fixture\n",
		quantizeBinary: "quantize-binary-fixture\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatalf("WriteFile(%s) = %v", path, err)
		}
	}
	return Toolchain{
		PythonPath:           pythonPath,
		ConvertScriptPath:    convertScript,
		ConvertScriptDigest:  testSHA256([]byte("convert-script-fixture\n")),
		QuantizeBinaryPath:   quantizeBinary,
		QuantizeBinaryDigest: testSHA256([]byte("quantize-binary-fixture\n")),
		Version:              "pinned-v1",
		Runner:               runner,
	}
}

func TestPrepareGGUFFakeToolchain(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "config.json"), []byte(`{"model_type":"llama"}`), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	out := t.TempDir()
	runner := &recordingRunner{write: true}
	toolchain := fixtureToolchain(t, runner)
	result, err := PrepareGGUF(context.Background(), ConversionRequest{
		SourceDir: source, OutputDir: out, ModelType: "llama", Quantization: "q4_k_m",
		Toolchain: toolchain,
	})
	if err != nil {
		t.Fatalf("PrepareGGUF() = %v", err)
	}
	if result.ToolchainVersion != "pinned-v1" || len(result.Commands) != 2 || len(runner.commands) != 2 {
		t.Fatalf("result = %+v runner=%+v", result, runner.commands)
	}
	if result.ConvertScriptDigest != toolchain.ConvertScriptDigest || result.QuantizeBinaryDigest != toolchain.QuantizeBinaryDigest {
		t.Fatalf("result digests = %+v", result)
	}
	if result.OutputPath != filepath.Join(out, "model.gguf") {
		t.Fatalf("OutputPath = %q", result.OutputPath)
	}
	first := runner.commands[0]
	if first.Executable != toolchain.PythonPath || !slices.Equal(first.Args, []string{toolchain.ConvertScriptPath, source, "--outfile", filepath.Join(out, "converted.gguf"), "--outtype", "f16"}) {
		t.Fatalf("first command = %+v", first)
	}
	second := runner.commands[1]
	if second.Executable != toolchain.QuantizeBinaryPath || !slices.Equal(second.Args, []string{filepath.Join(out, "converted.gguf"), filepath.Join(out, "model.gguf"), "q4_k_m"}) {
		t.Fatalf("second command = %+v", second)
	}
	if _, err := os.Stat(filepath.Join(out, "converted.gguf")); !os.IsNotExist(err) {
		t.Fatalf("intermediate converted.gguf still exists: %v", err)
	}
}

func TestPrepareGGUFFailClosed(t *testing.T) {
	source := t.TempDir()
	valid := ConversionRequest{
		SourceDir: source, OutputDir: t.TempDir(), ModelType: "llama", Quantization: "q4_k_m",
		Toolchain: fixtureToolchain(t, &recordingRunner{write: true}),
	}
	tests := []struct {
		name   string
		mutate func(*ConversionRequest)
	}{
		{"missing source dir", func(r *ConversionRequest) { r.SourceDir = "" }},
		{"missing output dir", func(r *ConversionRequest) { r.OutputDir = "" }},
		{"unsupported architecture", func(r *ConversionRequest) { r.ModelType = "vision" }},
		{"missing quantization", func(r *ConversionRequest) { r.Quantization = "" }},
		{"option-like quantization", func(r *ConversionRequest) { r.Quantization = "--help" }},
		{"short option-like quantization", func(r *ConversionRequest) { r.Quantization = "-q4" }},
		{"unsafe quantization chars", func(r *ConversionRequest) { r.Quantization = "q4;rm" }},
		{"missing toolchain", func(r *ConversionRequest) { r.Toolchain.PythonPath = "" }},
		{"missing convert digest", func(r *ConversionRequest) { r.Toolchain.ConvertScriptDigest = "" }},
		{"wrong convert digest", func(r *ConversionRequest) { r.Toolchain.ConvertScriptDigest = testSHA256([]byte("other")) }},
		{"wrong quantize digest", func(r *ConversionRequest) { r.Toolchain.QuantizeBinaryDigest = testSHA256([]byte("other")) }},
		{"missing convert script", func(r *ConversionRequest) { r.Toolchain.ConvertScriptPath = filepath.Join(r.SourceDir, "missing") }},
		{"disallowed env key", func(r *ConversionRequest) { r.Toolchain.Env = []string{"HF_TOKEN=secret"} }},
		{"missing source path", func(r *ConversionRequest) { r.SourceDir = filepath.Join(r.SourceDir, "missing") }},
		{"runner failure", func(r *ConversionRequest) { r.Toolchain.Runner = &recordingRunner{write: true, failAt: 1} }},
		{"missing output", func(r *ConversionRequest) { r.Toolchain.Runner = &recordingRunner{write: false} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := valid
			req.OutputDir = t.TempDir()
			test.mutate(&req)
			if _, err := PrepareGGUF(context.Background(), req); err == nil {
				t.Fatal("PrepareGGUF() succeeded, want error")
			}
			if _, err := os.Stat(filepath.Join(req.OutputDir, "model.gguf")); !os.IsNotExist(err) {
				t.Fatalf("failed PrepareGGUF left model.gguf: %v", err)
			}
			if _, err := os.Stat(filepath.Join(req.OutputDir, "converted.gguf")); !os.IsNotExist(err) {
				t.Fatalf("failed PrepareGGUF left converted.gguf: %v", err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PrepareGGUF(ctx, valid); err == nil {
		t.Fatal("PrepareGGUF(canceled) succeeded")
	}
}

func TestBuildEnvironmentAllowlist(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("DRYDOCK_SECRET_TOKEN", "must-not-leak")
	environment, err := buildEnvironment([]string{"PYTHONPATH=/pinned"})
	if err != nil {
		t.Fatalf("buildEnvironment() = %v", err)
	}
	joined := strings.Join(environment, "\x00")
	if !strings.Contains(joined, "PATH=/usr/bin") || !strings.Contains(joined, "PYTHONPATH=/pinned") {
		t.Fatalf("environment = %v", environment)
	}
	if strings.Contains(joined, "DRYDOCK_SECRET_TOKEN") || strings.Contains(joined, "must-not-leak") {
		t.Fatalf("environment inherited disallowed variable: %v", environment)
	}
	for _, bad := range [][]string{{"HF_TOKEN=secret"}, {"PATH=/bin", "PATH=/usr/bin"}, {"BAD KEY=value"}, {"PATH=/bin\nINJECT=1"}} {
		if _, err := buildEnvironment(bad); err == nil {
			t.Fatalf("buildEnvironment(%v) succeeded", bad)
		}
	}
}

func testSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
