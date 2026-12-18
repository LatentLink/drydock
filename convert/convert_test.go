package convert

import (
	"context"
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
	if r.write && len(args) >= 3 && strings.HasSuffix(args[len(args)-1], "") {
		if output := args[len(args)-2]; strings.HasSuffix(output, ".gguf") {
			if err := os.WriteFile(output, []byte("gguf-data"), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestPrepareGGUFFakeToolchain(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "config.json"), []byte(`{"model_type":"llama"}`), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	out := t.TempDir()
	runner := &recordingRunner{write: true}
	result, err := PrepareGGUF(context.Background(), ConversionRequest{
		SourceDir: source, OutputDir: out, ModelType: "llama", Quantization: "q4_k_m",
		Toolchain: Toolchain{
			PythonPath: "/opt/pinned/python", ConvertScriptPath: "/opt/pinned/convert_hf_to_gguf.py",
			QuantizeBinaryPath: "/opt/pinned/llama-quantize", Version: "pinned-v1", Runner: runner,
		},
	})
	if err != nil {
		t.Fatalf("PrepareGGUF() = %v", err)
	}
	if result.ToolchainVersion != "pinned-v1" || len(result.Commands) != 2 || len(runner.commands) != 2 {
		t.Fatalf("result = %+v runner=%+v", result, runner.commands)
	}
	if result.OutputPath != filepath.Join(out, "model.gguf") {
		t.Fatalf("OutputPath = %q", result.OutputPath)
	}
	first := runner.commands[0]
	if first.Executable != "/opt/pinned/python" || !slices.Equal(first.Args, []string{"/opt/pinned/convert_hf_to_gguf.py", source, "--outfile", filepath.Join(out, "converted.gguf"), "--outtype", "f16"}) {
		t.Fatalf("first command = %+v", first)
	}
	second := runner.commands[1]
	if second.Executable != "/opt/pinned/llama-quantize" || !slices.Equal(second.Args, []string{filepath.Join(out, "converted.gguf"), filepath.Join(out, "model.gguf"), "q4_k_m"}) {
		t.Fatalf("second command = %+v", second)
	}
}

func TestPrepareGGUFFailClosed(t *testing.T) {
	source := t.TempDir()
	out := t.TempDir()
	valid := ConversionRequest{
		SourceDir: source, OutputDir: out, ModelType: "llama", Quantization: "q4_k_m",
		Toolchain: Toolchain{PythonPath: "/p", ConvertScriptPath: "/c", QuantizeBinaryPath: "/q", Version: "v", Runner: &recordingRunner{write: true}},
	}
	tests := []struct {
		name   string
		mutate func(*ConversionRequest)
	}{
		{"missing source dir", func(r *ConversionRequest) { r.SourceDir = "" }},
		{"missing output dir", func(r *ConversionRequest) { r.OutputDir = "" }},
		{"unsupported architecture", func(r *ConversionRequest) { r.ModelType = "vision" }},
		{"missing quantization", func(r *ConversionRequest) { r.Quantization = "" }},
		{"missing toolchain", func(r *ConversionRequest) { r.Toolchain.PythonPath = "" }},
		{"missing source path", func(r *ConversionRequest) { r.SourceDir = filepath.Join(r.SourceDir, "missing") }},
		{"runner failure", func(r *ConversionRequest) { r.Toolchain.Runner = &recordingRunner{write: true, failAt: 1} }},
		{"missing output", func(r *ConversionRequest) { r.Toolchain.Runner = &recordingRunner{write: false} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := valid
			test.mutate(&req)
			if _, err := PrepareGGUF(context.Background(), req); err == nil {
				t.Fatal("PrepareGGUF() succeeded, want error")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PrepareGGUF(ctx, valid); err == nil {
		t.Fatal("PrepareGGUF(canceled) succeeded")
	}
}
