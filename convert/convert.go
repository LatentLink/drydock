// Package convert implements Drydock's deterministic variant selection and
// pinned-toolchain safetensors-to-GGUF preparation boundary. It is a pure core
// package: stdlib only, no network, no shell, and no Quay descriptors.
package convert

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Variant describes one available prepared runtime variant.
type Variant struct {
	ID           string `json:"id"`
	Format       string `json:"format"`
	Quantization string `json:"quantization,omitempty"`
	Path         string `json:"path,omitempty"`
}

// SelectVariant deterministically chooses a variant. With no requested format
// it prefers an existing GGUF variant; requested format/quantization must match.
func SelectVariant(available []Variant, requestedFormat, requestedQuantization string) (Variant, error) {
	if len(available) == 0 {
		return Variant{}, errors.New("convert: no variants available")
	}
	format := strings.ToLower(strings.TrimSpace(requestedFormat))
	quantization := strings.ToLower(strings.TrimSpace(requestedQuantization))
	var candidates []Variant
	for _, variant := range available {
		if strings.TrimSpace(variant.ID) == "" || strings.TrimSpace(variant.Format) == "" {
			return Variant{}, errors.New("convert: variant id and format are required")
		}
		if format != "" && strings.ToLower(variant.Format) != format {
			continue
		}
		if quantization != "" && strings.ToLower(variant.Quantization) != quantization {
			continue
		}
		candidates = append(candidates, variant)
	}
	if format == "" && quantization == "" {
		var ggufCandidates []Variant
		for _, candidate := range candidates {
			if strings.ToLower(candidate.Format) == "gguf" {
				ggufCandidates = append(ggufCandidates, candidate)
			}
		}
		if len(ggufCandidates) > 0 {
			candidates = ggufCandidates
		}
	}
	if len(candidates) == 0 {
		return Variant{}, fmt.Errorf("convert: no variant matches format %q quantization %q", requestedFormat, requestedQuantization)
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	return candidates[0], nil
}

var supportedArchitectures = map[string]struct{}{
	"llama":   {},
	"mistral": {},
	"qwen2":   {},
	"gemma":   {},
}

// ValidateArchitecture rejects architectures outside the documented D2
// conversion matrix and any multimodal/vision marker.
func ValidateArchitecture(modelType string) error {
	value := strings.ToLower(strings.TrimSpace(modelType))
	if value == "" {
		return errors.New("convert: model type is required")
	}
	if _, ok := supportedArchitectures[value]; !ok {
		return fmt.Errorf("convert: unsupported architecture %q for v1 text-only GGUF preparation", modelType)
	}
	return nil
}

// Command is one pinned toolchain invocation.
type Command struct {
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
}

// CommandRunner runs one pinned executable without a shell.
type CommandRunner interface {
	Run(ctx context.Context, executable string, args []string) error
}

// ExecRunner is the production command runner.
type ExecRunner struct{}

// Run executes the command directly with discarded output.
func (ExecRunner) Run(ctx context.Context, executable string, args []string) error {
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("convert: pinned command failed: %w", err)
	}
	return nil
}

// Toolchain pins the conversion tools used at prepare time.
type Toolchain struct {
	PythonPath         string
	ConvertScriptPath  string
	QuantizeBinaryPath string
	Version            string
	Runner             CommandRunner
}

func (t Toolchain) validate() error {
	if strings.TrimSpace(t.PythonPath) == "" || strings.TrimSpace(t.ConvertScriptPath) == "" || strings.TrimSpace(t.QuantizeBinaryPath) == "" || strings.TrimSpace(t.Version) == "" {
		return errors.New("convert: pinned toolchain paths and version are required")
	}
	return nil
}

// ConversionRequest asks for deterministic safetensors -> GGUF preparation.
type ConversionRequest struct {
	SourceDir    string
	OutputDir    string
	ModelType    string
	Quantization string
	Toolchain    Toolchain
}

// ConversionResult records the output and exact pinned commands executed.
type ConversionResult struct {
	OutputPath       string    `json:"output_path"`
	ToolchainVersion string    `json:"toolchain_version"`
	Commands         []Command `json:"commands"`
}

// PrepareGGUF runs the pinned conversion + quantization boundary with a mockable
// runner. It performs no network access and fails closed on any missing output.
func PrepareGGUF(ctx context.Context, req ConversionRequest) (ConversionResult, error) {
	if strings.TrimSpace(req.SourceDir) == "" || strings.TrimSpace(req.OutputDir) == "" {
		return ConversionResult{}, errors.New("convert: source and output directories are required")
	}
	if err := ValidateArchitecture(req.ModelType); err != nil {
		return ConversionResult{}, err
	}
	if strings.TrimSpace(req.Quantization) == "" {
		return ConversionResult{}, errors.New("convert: target quantization is required")
	}
	if err := req.Toolchain.validate(); err != nil {
		return ConversionResult{}, err
	}
	info, err := os.Stat(req.SourceDir)
	if err != nil || !info.IsDir() {
		return ConversionResult{}, errors.New("convert: source directory does not exist")
	}
	runner := req.Toolchain.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	if err := os.MkdirAll(req.OutputDir, 0o700); err != nil {
		return ConversionResult{}, fmt.Errorf("convert: create output directory: %w", err)
	}
	convertedPath := filepath.Join(req.OutputDir, "converted.gguf")
	finalPath := filepath.Join(req.OutputDir, "model.gguf")
	commands := []Command{
		{
			Executable: req.Toolchain.PythonPath,
			Args: []string{
				req.Toolchain.ConvertScriptPath,
				req.SourceDir,
				"--outfile", convertedPath,
				"--outtype", "f16",
			},
		},
		{
			Executable: req.Toolchain.QuantizeBinaryPath,
			Args: []string{
				convertedPath,
				finalPath,
				req.Quantization,
			},
		},
	}
	for _, command := range commands {
		if err := ctx.Err(); err != nil {
			return ConversionResult{}, fmt.Errorf("convert: preparation canceled: %w", err)
		}
		if err := runner.Run(ctx, command.Executable, command.Args); err != nil {
			return ConversionResult{}, err
		}
	}
	outputInfo, err := os.Stat(finalPath)
	if err != nil || !outputInfo.Mode().IsRegular() || outputInfo.Size() == 0 {
		return ConversionResult{}, errors.New("convert: prepared GGUF output is missing or empty")
	}
	return ConversionResult{
		OutputPath:       finalPath,
		ToolchainVersion: req.Toolchain.Version,
		Commands:         commands,
	}, nil
}
