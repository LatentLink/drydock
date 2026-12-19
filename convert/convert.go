// Package convert implements Drydock's deterministic variant selection and
// pinned-toolchain safetensors-to-GGUF preparation boundary. It is a pure core
// package: stdlib only, no network, no shell, and no Quay descriptors.
package convert

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	slices.SortFunc(candidates, func(a, b Variant) int { return cmp.Compare(a.ID, b.ID) })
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

// ExecRunner is the production command runner. It executes the command
// directly with discarded output and a minimal allowlisted environment.
type ExecRunner struct {
	Env []string
}

// Run executes the command directly with a minimal environment.
func (r ExecRunner) Run(ctx context.Context, executable string, args []string) error {
	environment, err := buildEnvironment(r.Env)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Env = environment
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("convert: pinned command failed: %w", err)
	}
	return nil
}

var allowedEnvironmentKeys = []string{
	"CUDA_HOME",
	"CUDA_PATH",
	"DYLD_LIBRARY_PATH",
	"HOME",
	"LANG",
	"LC_ALL",
	"LD_LIBRARY_PATH",
	"PATH",
	"PYTHONHOME",
	"PYTHONPATH",
	"TMPDIR",
	"VIRTUAL_ENV",
}

func isAllowedEnvironmentKey(key string) bool {
	_, ok := slices.BinarySearch(allowedEnvironmentKeys, key)
	return ok
}

func validateEnvEntries(entries []string) error {
	seen := map[string]struct{}{}
	for _, entry := range entries {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key == "" || strings.ContainsAny(key, " \t\r\n\x00") || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("convert: environment entries must be safe KEY=VALUE pairs")
		}
		if !isAllowedEnvironmentKey(key) {
			return fmt.Errorf("convert: environment key %q is not allowlisted", key)
		}
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("convert: duplicate environment key %q", key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func buildEnvironment(overrides []string) ([]string, error) {
	if err := validateEnvEntries(overrides); err != nil {
		return nil, err
	}
	values := make(map[string]string, len(allowedEnvironmentKeys))
	for _, key := range allowedEnvironmentKeys {
		if value, ok := os.LookupEnv(key); ok {
			values[key] = value
		}
	}
	for _, entry := range overrides {
		key, value, _ := strings.Cut(entry, "=")
		values[key] = value
	}
	environment := make([]string, 0, len(values))
	for _, key := range allowedEnvironmentKeys {
		if value, ok := values[key]; ok {
			environment = append(environment, key+"="+value)
		}
	}
	return environment, nil
}

// Toolchain pins the conversion tools used at prepare time. Tool artifacts
// must be regular files whose sha256 digests match the pinned values.
type Toolchain struct {
	PythonPath           string
	ConvertScriptPath    string
	ConvertScriptDigest  string
	QuantizeBinaryPath   string
	QuantizeBinaryDigest string
	Version              string
	Env                  []string
	Runner               CommandRunner
}

func (t Toolchain) validate() error {
	required := []struct {
		name  string
		value string
	}{
		{"python path", t.PythonPath},
		{"convert script path", t.ConvertScriptPath},
		{"convert script digest", t.ConvertScriptDigest},
		{"quantize binary path", t.QuantizeBinaryPath},
		{"quantize binary digest", t.QuantizeBinaryDigest},
		{"version", t.Version},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("convert: pinned toolchain %s is required", field.name)
		}
	}
	for _, digest := range []struct {
		name  string
		value string
	}{
		{"convert script digest", t.ConvertScriptDigest},
		{"quantize binary digest", t.QuantizeBinaryDigest},
	} {
		if err := validateSHA256(digest.name, digest.value); err != nil {
			return err
		}
	}
	for _, path := range []struct {
		name  string
		value string
	}{
		{"python path", t.PythonPath},
		{"convert script path", t.ConvertScriptPath},
		{"quantize binary path", t.QuantizeBinaryPath},
	} {
		if err := validateSafeArgument(path.name, path.value); err != nil {
			return err
		}
	}
	return validateEnvEntries(t.Env)
}

func (t Toolchain) verifyTools(ctx context.Context) error {
	checks := []struct {
		name   string
		path   string
		digest string
	}{
		{"convert script", t.ConvertScriptPath, t.ConvertScriptDigest},
		{"quantize binary", t.QuantizeBinaryPath, t.QuantizeBinaryDigest},
	}
	for _, check := range checks {
		info, err := os.Stat(check.path)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("convert: pinned %s is unavailable", check.name)
		}
		actual, err := hashFileContext(ctx, check.path)
		if err != nil {
			return fmt.Errorf("convert: hash pinned %s: %w", check.name, err)
		}
		if actual != check.digest {
			return fmt.Errorf("convert: pinned %s digest does not match configured digest", check.name)
		}
	}
	info, err := os.Stat(t.PythonPath)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("convert: pinned python interpreter is unavailable")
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
	OutputPath           string    `json:"output_path"`
	ToolchainVersion     string    `json:"toolchain_version"`
	ConvertScriptDigest  string    `json:"convert_script_digest"`
	QuantizeBinaryDigest string    `json:"quantize_binary_digest"`
	Commands             []Command `json:"commands"`
}

// PrepareGGUF runs the pinned conversion + quantization boundary with a mockable
// runner. It performs no network access, validates pinned tool digests and
// arguments against option injection, uses an allowlisted subprocess env, and
// cleans up intermediate/failed output files.
func PrepareGGUF(ctx context.Context, req ConversionRequest) (ConversionResult, error) {
	if err := ctx.Err(); err != nil {
		return ConversionResult{}, fmt.Errorf("convert: preparation canceled: %w", err)
	}
	if strings.TrimSpace(req.SourceDir) == "" || strings.TrimSpace(req.OutputDir) == "" {
		return ConversionResult{}, errors.New("convert: source and output directories are required")
	}
	if err := validateSafeArgument("source directory", req.SourceDir); err != nil {
		return ConversionResult{}, err
	}
	if err := validateSafeArgument("output directory", req.OutputDir); err != nil {
		return ConversionResult{}, err
	}
	if err := ValidateArchitecture(req.ModelType); err != nil {
		return ConversionResult{}, err
	}
	if strings.TrimSpace(req.Quantization) == "" {
		return ConversionResult{}, errors.New("convert: target quantization is required")
	}
	if err := validateQuantization(req.Quantization); err != nil {
		return ConversionResult{}, err
	}
	if err := req.Toolchain.validate(); err != nil {
		return ConversionResult{}, err
	}
	if err := req.Toolchain.verifyTools(ctx); err != nil {
		return ConversionResult{}, err
	}
	info, err := os.Stat(req.SourceDir)
	if err != nil || !info.IsDir() {
		return ConversionResult{}, errors.New("convert: source directory does not exist")
	}
	runner := req.Toolchain.Runner
	if runner == nil {
		runner = ExecRunner{Env: req.Toolchain.Env}
	}
	if err := os.MkdirAll(req.OutputDir, 0o700); err != nil {
		return ConversionResult{}, fmt.Errorf("convert: create output directory: %w", err)
	}
	convertedPath := filepath.Join(req.OutputDir, "converted.gguf")
	finalPath := filepath.Join(req.OutputDir, "model.gguf")
	for _, path := range []struct {
		name  string
		value string
	}{
		{"converted output path", convertedPath},
		{"final output path", finalPath},
	} {
		if err := validateSafeArgument(path.name, path.value); err != nil {
			return ConversionResult{}, err
		}
	}
	_, statErr := os.Stat(finalPath)
	finalExisted := statErr == nil
	completed := false
	defer func() {
		_ = os.Remove(convertedPath)
		if !completed && !finalExisted {
			_ = os.Remove(finalPath)
		}
	}()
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
	completed = true
	return ConversionResult{
		OutputPath:           finalPath,
		ToolchainVersion:     req.Toolchain.Version,
		ConvertScriptDigest:  req.Toolchain.ConvertScriptDigest,
		QuantizeBinaryDigest: req.Toolchain.QuantizeBinaryDigest,
		Commands:             commands,
	}, nil
}

func validateSafeArgument(name, value string) error {
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("convert: %s must not start with '-'", name)
	}
	for _, r := range value {
		if r == 0 || r < 0x20 || r == 0x7f {
			return fmt.Errorf("convert: %s contains control characters", name)
		}
	}
	return nil
}

func validateQuantization(value string) error {
	if err := validateSafeArgument("quantization", value); err != nil {
		return err
	}
	if strings.HasPrefix(value, ".") {
		return errors.New("convert: quantization must start with an alphanumeric character")
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return errors.New("convert: quantization contains unsupported characters")
	}
	return nil
}

func validateSHA256(name, value string) error {
	const prefix = "sha256:"
	if !strings.HasPrefix(value, prefix) {
		return fmt.Errorf("convert: %s must use lowercase sha256:<64-hex> format", name)
	}
	hexValue := strings.TrimPrefix(value, prefix)
	if strings.ToLower(hexValue) != hexValue || len(hexValue) != 64 || strings.Trim(hexValue, "0123456789abcdef") != "" {
		return fmt.Errorf("convert: %s must use lowercase sha256:<64-hex> format", name)
	}
	return nil
}

var hashBufferPool = sync.Pool{
	New: func() any {
		buffer := make([]byte, 64<<10)
		return &buffer
	},
}

func hashFileContext(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	bufferPtr := hashBufferPool.Get().(*[]byte)
	defer hashBufferPool.Put(bufferPtr)
	buffer := *bufferPtr
	hasher := sha256.New()
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			if _, err := hasher.Write(buffer[:n]); err != nil {
				return "", err
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
			}
			return "", readErr
		}
	}
}
