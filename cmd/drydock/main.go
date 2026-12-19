// Command drydock is the thin composition-root CLI for Drydock's offline
// source/cache/spec/bundle workflow. It wires explicit source adapters and
// never emits Quay engine descriptors.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/adapters/source/hf"
	httpsource "github.com/LatentLink/drydock/adapters/source/http"
	"github.com/LatentLink/drydock/adapters/source/local"
	"github.com/LatentLink/drydock/bundle"
	"github.com/LatentLink/drydock/cache"
	"github.com/LatentLink/drydock/convert"
	"github.com/LatentLink/drydock/emit"
	"github.com/LatentLink/drydock/inspect"
	"github.com/LatentLink/drydock/model_spec"
	"github.com/LatentLink/drydock/registry"
	"github.com/LatentLink/drydock/verify"
)

const (
	maxSpecBytes   = 4 << 20
	copyBufferSize = 1 << 20
)

var metadataFileNames = []string{"config.json", "tokenizer_config.json", "tokenizer.json", "chat_template.jinja", "README.md"}

var copyBufferPool = sync.Pool{
	New: func() any {
		buffer := make([]byte, copyBufferSize)
		return &buffer
	},
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: drydock <resolve|fetch|prepare|verify|bundle|version> ...")
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, "drydock v1-dev")
		return 0
	case "resolve":
		return runResolve(args[1:], stdout, stderr)
	case "fetch":
		return runFetch(args[1:], stdout, stderr)
	case "prepare":
		return runPrepare(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "bundle":
		return runBundle(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "drydock: unknown command %q\n", args[0])
		return 2
	}
}

func defaultRouter(endpoint, credentialRef string, allowInsecureHTTP bool) (*registry.Router, error) {
	cfg := hf.Config{Endpoint: endpoint, AllowInsecureHTTP: allowInsecureHTTP}
	if strings.TrimSpace(credentialRef) != "" {
		cfg.TokenRef = credentialRef
		cfg.Secrets = cliSecretResolver{}
	}
	hfSource, err := hf.New(cfg)
	if err != nil {
		return nil, err
	}
	return registry.NewRouter(hfSource, local.New(), httpsource.New(httpsource.Config{}))
}

func runResolve(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("resolve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", "", "HF-compatible hub endpoint")
	credentialRef := fs.String("credential-ref", "", "credential ref: env:NAME or file:PATH")
	allowInsecureHTTP := fs.Bool("allow-insecure-http", false, "explicitly allow insecure http endpoints for local testing")
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 {
		fmt.Fprintln(stderr, "usage: drydock resolve <locator> [--endpoint url]")
		return 2
	}
	router, err := defaultRouter(*endpoint, *credentialRef, *allowInsecureHTTP)
	if err != nil {
		fmt.Fprintf(stderr, "drydock resolve: %v\n", err)
		return 1
	}
	_, resolved, err := router.Resolve(context.Background(), positionals[0])
	if err != nil {
		fmt.Fprintf(stderr, "drydock resolve: %v\n", err)
		return 1
	}
	return writeJSON(stdout, stderr, resolved)
}

func runFetch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", "", "HF-compatible hub endpoint")
	credentialRef := fs.String("credential-ref", "", "credential ref: env:NAME or file:PATH")
	cacheDir := fs.String("cache", "", "cache root directory")
	allowInsecureHTTP := fs.Bool("allow-insecure-http", false, "explicitly allow insecure http endpoints for local testing")
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 || strings.TrimSpace(*cacheDir) == "" {
		fmt.Fprintln(stderr, "usage: drydock fetch <locator> --cache <dir> [--endpoint url]")
		return 2
	}
	ctx := context.Background()
	router, err := defaultRouter(*endpoint, *credentialRef, *allowInsecureHTTP)
	if err != nil {
		fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
		return 1
	}
	source, resolved, err := router.Resolve(ctx, positionals[0])
	if err != nil {
		fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
		return 1
	}
	store, err := cache.New(*cacheDir, 0)
	if err != nil {
		fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
		return 1
	}
	files := make([]registry.File, 0, len(resolved.Files))
	for _, file := range resolved.Files {
		digest := file.Digest
		if digest == "" {
			reader, openErr := source.Open(ctx, resolved, file, registry.OpenOptions{})
			if openErr != nil {
				fmt.Fprintf(stderr, "drydock fetch: %v\n", openErr)
				return 1
			}
			digest, err = putUnknownObject(ctx, store, reader)
			closeErr := reader.Close()
			if err != nil {
				fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
				return 1
			}
			if closeErr != nil {
				fmt.Fprintln(stderr, "drydock fetch: close source stream failed")
				return 1
			}
		} else {
			expectedSize := file.Size
			if expectedSize == 0 {
				expectedSize = -1
			}
			err := store.DownloadObject(ctx, digest, expectedSize, func(offset int64) (io.ReadCloser, error) {
				return source.Open(ctx, resolved, file, registry.OpenOptions{Offset: offset})
			})
			if err != nil {
				fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
				return 1
			}
		}
		actualSize, sizeErr := store.ObjectSize(digest)
		if sizeErr != nil {
			fmt.Fprintf(stderr, "drydock fetch: %v\n", sizeErr)
			return 1
		}
		file.Digest = digest
		file.Size = actualSize
		files = append(files, file)
	}
	entry := cache.Entry{SchemaVersion: cache.SchemaVersion, Locator: resolved.Locator, ImmutableID: resolved.ImmutableID, Files: files}
	key, err := store.WriteEntry(entry)
	if err != nil {
		fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
		return 1
	}
	return writeJSON(stdout, stderr, map[string]any{"key": key, "entry": entry})
}

func putUnknownObject(ctx context.Context, store *cache.Store, reader io.Reader) (string, error) {
	if err := os.MkdirAll(store.Root, 0o700); err != nil {
		return "", fmt.Errorf("create cache root: %w", err)
	}
	tempFile, err := os.CreateTemp(store.Root, ".fetch-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create staging file: %w", err)
	}
	tempPath := tempFile.Name()
	defer func() { _ = os.Remove(tempPath) }()
	hasher := sha256.New()
	if _, err := copyContext(ctx, io.MultiWriter(tempFile, hasher), reader); err != nil {
		_ = tempFile.Close()
		return "", fmt.Errorf("read source metadata: %w", err)
	}
	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		return "", fmt.Errorf("sync staging file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return "", fmt.Errorf("close staging file: %w", err)
	}
	digest := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	staged, err := os.Open(tempPath)
	if err != nil {
		return "", fmt.Errorf("open staging file: %w", err)
	}
	err = store.PutObjectFrom(ctx, digest, staged)
	_ = staged.Close()
	if err != nil {
		return "", err
	}
	return digest, nil
}

func runPrepare(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("prepare", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", "", "HF-compatible hub endpoint")
	credentialRef := fs.String("credential-ref", "", "credential ref: env:NAME or file:PATH")
	cacheDir := fs.String("cache", "", "cache root directory (required for fetched HF sources)")
	outDir := fs.String("out", "", "output artifact/spec directory")
	format := fs.String("format", "gguf", "prepared format (v1 offline: gguf)")
	quant := fs.String("quantization", "", "quantization label")
	modelID := fs.String("model-id", "model", "model id")
	version := fs.String("version", "1.0.0", "model version")
	variant := fs.String("variant", "", "variant id")
	allowInsecureHTTP := fs.Bool("allow-insecure-http", false, "explicitly allow insecure http endpoints for local testing")
	pythonPath := fs.String("toolchain-python", "", "pinned Python interpreter path")
	convertScript := fs.String("toolchain-convert-script", "", "pinned convert_hf_to_gguf.py path")
	convertScriptDigest := fs.String("toolchain-convert-script-digest", "", "pinned convert script sha256 digest")
	quantizeBinary := fs.String("toolchain-quantize", "", "pinned llama-quantize binary path")
	quantizeDigest := fs.String("toolchain-quantize-digest", "", "pinned llama-quantize sha256 digest")
	toolchainVersion := fs.String("toolchain-version", "", "pinned conversion toolchain version label")
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 || strings.TrimSpace(*outDir) == "" {
		fmt.Fprintln(stderr, "usage: drydock prepare <local://dir> --out <dir> [--format gguf] [--quantization q4_k_m] [pinned toolchain flags]")
		return 2
	}
	if strings.ToLower(*format) != "gguf" {
		fmt.Fprintln(stderr, "drydock prepare: offline v1 prepare supports GGUF artifacts only")
		return 1
	}
	ctx := context.Background()
	router, err := defaultRouter(*endpoint, *credentialRef, *allowInsecureHTTP)
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	source, locator, err := router.Parse(positionals[0])
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	resolved, err := source.Resolve(ctx, locator)
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	var selected *registry.File
	var localSourceDir string
	var metadataDir string
	var metadataFS iofs.FS
	var store *cache.Store
	var entry cache.Entry
	if locator.Scheme == "local" {
		localSourceDir = filepath.FromSlash(locator.Reference)
		metadataDir = localSourceDir
		for i := range resolved.Files {
			if strings.HasSuffix(strings.ToLower(resolved.Files[i].Path), ".gguf") {
				copyFile := resolved.Files[i]
				selected = &copyFile
				break
			}
		}
	} else {
		if strings.TrimSpace(*cacheDir) == "" {
			fmt.Fprintln(stderr, "drydock prepare: --cache is required for fetched sources; run drydock fetch first")
			return 2
		}
		store, err = cache.New(*cacheDir, 0)
		if err != nil {
			fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
			return 1
		}
		entry, err = store.ReadEntry(store.Key(resolved.Locator, resolved.ImmutableID))
		if err != nil {
			fmt.Fprintf(stderr, "drydock prepare: source is not in cache; run drydock fetch first: %v\n", err)
			return 1
		}
		metadataFS = store.EntryFS(entry)
		for i := range entry.Files {
			if strings.HasSuffix(strings.ToLower(entry.Files[i].Path), ".gguf") {
				copyFile := entry.Files[i]
				selected = &copyFile
				break
			}
		}
	}
	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	outputPath := filepath.Join(*outDir, "model.gguf")
	toolchain := convert.Toolchain{
		PythonPath:           strings.TrimSpace(*pythonPath),
		ConvertScriptPath:    strings.TrimSpace(*convertScript),
		ConvertScriptDigest:  strings.TrimSpace(*convertScriptDigest),
		QuantizeBinaryPath:   strings.TrimSpace(*quantizeBinary),
		QuantizeBinaryDigest: strings.TrimSpace(*quantizeDigest),
		Version:              strings.TrimSpace(*toolchainVersion),
	}
	toolConfigured := toolchain.PythonPath != "" || toolchain.ConvertScriptPath != "" || toolchain.ConvertScriptDigest != "" ||
		toolchain.QuantizeBinaryPath != "" || toolchain.QuantizeBinaryDigest != "" || toolchain.Version != ""
	if selected != nil {
		var openSelected func() (io.ReadCloser, error)
		if locator.Scheme == "local" {
			fileCopy := *selected
			openSelected = func() (io.ReadCloser, error) {
				return source.Open(ctx, resolved, fileCopy, registry.OpenOptions{})
			}
		} else {
			fileCopy := *selected
			openSelected = func() (io.ReadCloser, error) {
				return store.ReadObject(fileCopy.Digest)
			}
		}
		if err := copySelectedGGUF(ctx, openSelected, *selected, outputPath); err != nil {
			fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
			return 1
		}
	} else {
		if !toolConfigured {
			fmt.Fprintln(stderr, "drydock prepare: no existing GGUF artifact found; configure pinned conversion toolchain flags (--toolchain-python, --toolchain-convert-script, --toolchain-convert-script-digest, --toolchain-quantize, --toolchain-quantize-digest, --toolchain-version)")
			return 1
		}
		if strings.TrimSpace(*quant) == "" {
			fmt.Fprintln(stderr, "drydock prepare: conversion requires --quantization")
			return 1
		}
		var modelType string
		if locator.Scheme == "local" {
			meta, inspectErr := inspect.LoadDir(localSourceDir)
			if inspectErr != nil {
				fmt.Fprintf(stderr, "drydock prepare: %v\n", inspectErr)
				return 1
			}
			modelType = meta.ModelType
		} else {
			meta, inspectErr := inspect.Inspect(metadataFS)
			if inspectErr != nil {
				fmt.Fprintf(stderr, "drydock prepare: %v\n", inspectErr)
				return 1
			}
			modelType = meta.ModelType
		}
		conversionSourceDir := localSourceDir
		if locator.Scheme != "local" {
			tempDir, tempErr := os.MkdirTemp("", "drydock-convert-*")
			if tempErr != nil {
				fmt.Fprintf(stderr, "drydock prepare: %v\n", tempErr)
				return 1
			}
			defer func() { _ = os.RemoveAll(tempDir) }()
			if err := materializeEntry(ctx, store, entry, tempDir); err != nil {
				fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
				return 1
			}
			conversionSourceDir = tempDir
		}
		result, convertErr := convert.PrepareGGUF(ctx, convert.ConversionRequest{
			SourceDir:    conversionSourceDir,
			OutputDir:    *outDir,
			ModelType:    modelType,
			Quantization: *quant,
			Toolchain:    toolchain,
		})
		if convertErr != nil {
			fmt.Fprintf(stderr, "drydock prepare: %v\n", convertErr)
			return 1
		}
		outputPath = result.OutputPath
	}
	if locator.Scheme == "local" {
		err = copyMetadataFromDir(ctx, metadataDir, *outDir)
	} else {
		err = copyMetadataFromFS(ctx, metadataFS, *outDir)
	}
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	spec, err := emit.BuildContext(ctx, emit.Request{
		Source: locator.String(), ModelID: *modelID, Version: *version, Variant: *variant,
		Format: *format, Quantization: *quant, ArtifactPath: outputPath,
		MetadataDir: *outDir,
		Provenance:  &model_spec.Provenance{Source: resolved.Locator.String(), Version: resolved.ImmutableID},
	})
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	specPath := filepath.Join(*outDir, "spec.json")
	if err := emit.Write(specPath, spec); err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	return writeJSON(stdout, stderr, map[string]any{"spec": spec, "spec_path": specPath})
}

func copySelectedGGUF(ctx context.Context, open func() (io.ReadCloser, error), selected registry.File, outputPath string) error {
	reader, err := open()
	if err != nil {
		return err
	}
	defer reader.Close()
	dir := filepath.Dir(outputPath)
	file, err := os.CreateTemp(dir, ".gguf-*.tmp")
	if err != nil {
		return fmt.Errorf("create staging GGUF: %w", err)
	}
	tempPath := file.Name()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = os.Remove(tempPath)
		return fmt.Errorf("set staging GGUF permissions: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	hasher := sha256.New()
	size, err := copyContext(ctx, io.MultiWriter(file, hasher), reader)
	if err != nil {
		_ = file.Close()
		return fmt.Errorf("copy artifact failed: %w", err)
	}
	actualDigest := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if selected.Digest != "" && selected.Digest != actualDigest {
		_ = file.Close()
		return errors.New("prepared artifact digest does not match source manifest")
	}
	if selected.Size > 0 && size != selected.Size {
		_ = file.Close()
		return errors.New("prepared artifact size does not match source manifest")
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync prepared artifact: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close prepared artifact: %w", err)
	}
	if err := os.Rename(tempPath, outputPath); err != nil {
		return fmt.Errorf("commit prepared artifact: %w", err)
	}
	cleanup = false
	return syncDir(dir)
}

func materializeEntry(ctx context.Context, store *cache.Store, entry cache.Entry, dir string) error {
	for _, file := range entry.Files {
		if strings.TrimSpace(file.Digest) == "" {
			return fmt.Errorf("cache entry file %q has no digest", file.Path)
		}
		cleaned := filepath.Clean(filepath.FromSlash(file.Path))
		if cleaned == "." || filepath.IsAbs(cleaned) || strings.HasPrefix(filepath.ToSlash(cleaned), "../") || cleaned == ".." {
			return fmt.Errorf("cache entry file path %q is unsafe", file.Path)
		}
		dest := filepath.Join(dir, cleaned)
		relative, err := filepath.Rel(dir, dest)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return fmt.Errorf("cache entry file path %q escapes staging directory", file.Path)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return fmt.Errorf("create conversion source directory: %w", err)
		}
		reader, err := store.ReadObject(file.Digest)
		if err != nil {
			return err
		}
		err = materializeFile(ctx, dest, reader, file.Digest)
		_ = reader.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func materializeFile(ctx context.Context, dest string, reader io.Reader, expectedDigest string) error {
	file, err := os.CreateTemp(filepath.Dir(dest), ".source-*.tmp")
	if err != nil {
		return fmt.Errorf("create conversion source temp: %w", err)
	}
	tempPath := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("set conversion source permissions: %w", err)
	}
	hasher := sha256.New()
	if _, err := copyContext(ctx, io.MultiWriter(file, hasher), reader); err != nil {
		_ = file.Close()
		return fmt.Errorf("copy conversion source: %w", err)
	}
	if "sha256:"+hex.EncodeToString(hasher.Sum(nil)) != expectedDigest {
		_ = file.Close()
		return errors.New("conversion source digest does not match cache entry")
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync conversion source: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close conversion source: %w", err)
	}
	if err := os.Rename(tempPath, dest); err != nil {
		return fmt.Errorf("commit conversion source: %w", err)
	}
	cleanup = false
	return nil
}

func copyMetadataFromDir(ctx context.Context, sourceDir, destDir string) error {
	for _, name := range metadataFileNames {
		sourcePath := filepath.Join(sourceDir, name)
		info, err := os.Stat(sourcePath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("stat metadata %s: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("metadata %s must be a regular file", name)
		}
		destPath := filepath.Join(destDir, name)
		if filepath.Clean(sourcePath) == filepath.Clean(destPath) {
			continue
		}
		file, err := os.Open(sourcePath)
		if err != nil {
			return fmt.Errorf("open metadata %s: %w", name, err)
		}
		err = copyToFileAtomic(ctx, destPath, file)
		_ = file.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func copyMetadataFromFS(ctx context.Context, fsys iofs.FS, destDir string) error {
	for _, name := range metadataFileNames {
		info, err := iofs.Stat(fsys, name)
		if err != nil {
			if errors.Is(err, iofs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat metadata %s: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("metadata %s must be a regular file", name)
		}
		file, err := fsys.Open(name)
		if err != nil {
			return fmt.Errorf("open metadata %s: %w", name, err)
		}
		err = copyToFileAtomic(ctx, filepath.Join(destDir, name), file)
		_ = file.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func copyToFileAtomic(ctx context.Context, dest string, reader io.Reader) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create metadata directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".meta-*.tmp")
	if err != nil {
		return fmt.Errorf("create metadata temp: %w", err)
	}
	tempPath := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("set metadata permissions: %w", err)
	}
	if _, err := copyContext(ctx, file, reader); err != nil {
		_ = file.Close()
		return fmt.Errorf("copy metadata: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync metadata: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close metadata: %w", err)
	}
	if err := os.Rename(tempPath, dest); err != nil {
		return fmt.Errorf("commit metadata: %w", err)
	}
	cleanup = false
	return syncDir(dir)
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 {
		fmt.Fprintln(stderr, "usage: drydock verify <spec.json|dir|bundle>")
		return 2
	}
	ctx := context.Background()
	target := positionals[0]
	if strings.HasSuffix(strings.ToLower(target), ".bundle") || !isDir(target) && !looksLikeJSON(target) {
		spec, err := bundle.VerifyContext(ctx, target)
		if err != nil {
			fmt.Fprintf(stderr, "drydock verify: %v\n", err)
			return 1
		}
		return writeJSON(stdout, stderr, map[string]any{"valid": true, "bundle": target, "spec": spec})
	}
	specPath := target
	if isDir(target) {
		specPath = filepath.Join(target, "spec.json")
	}
	data, err := readFileLimited(specPath, maxSpecBytes)
	if err != nil {
		fmt.Fprintf(stderr, "drydock verify: %v\n", err)
		return 1
	}
	spec, err := model_spec.Decode(data)
	if err != nil {
		fmt.Fprintf(stderr, "drydock verify: %v\n", err)
		return 1
	}
	for _, artifact := range spec.Artifacts {
		digest, size, hashErr := verify.HashFile(ctx, artifact.Location)
		if hashErr != nil {
			fmt.Fprintf(stderr, "drydock verify: artifact %q: %v\n", artifact.ID, hashErr)
			return 1
		}
		if digest != artifact.Digest || size != artifact.SizeBytes {
			fmt.Fprintf(stderr, "drydock verify: artifact %q does not match spec\n", artifact.ID)
			return 1
		}
	}
	return writeJSON(stdout, stderr, map[string]any{"valid": true, "spec": spec})
}

func runBundle(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bundle", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "output bundle path")
	retain := fs.Int("retain", 0, "retain newest N .bundle files in output directory")
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 || strings.TrimSpace(*out) == "" {
		fmt.Fprintln(stderr, "usage: drydock bundle <spec.json|dir> --out <bundle path> [--retain N]")
		return 2
	}
	specPath := positionals[0]
	if isDir(specPath) {
		specPath = filepath.Join(specPath, "spec.json")
	}
	data, err := readFileLimited(specPath, maxSpecBytes)
	if err != nil {
		fmt.Fprintf(stderr, "drydock bundle: %v\n", err)
		return 1
	}
	spec, err := model_spec.Decode(data)
	if err != nil {
		fmt.Fprintf(stderr, "drydock bundle: %v\n", err)
		return 1
	}
	digest, err := bundle.CreateContext(context.Background(), spec, *out)
	if err != nil {
		fmt.Fprintf(stderr, "drydock bundle: %v\n", err)
		return 1
	}
	result := map[string]any{"bundle": *out, "digest": digest}
	if *retain > 0 {
		retention, retainErr := bundle.Retain(filepath.Dir(*out), *retain)
		if retainErr != nil {
			fmt.Fprintf(stderr, "drydock bundle: %v\n", retainErr)
			return 1
		}
		result["retention"] = retention
	}
	return writeJSON(stdout, stderr, result)
}

func parseCommandFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flagArgs []string
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positionals = append(positionals, arg)
			continue
		}
		flagArgs = append(flagArgs, arg)
		name := strings.TrimLeft(arg, "-")
		if cut, _, ok := strings.Cut(name, "="); ok {
			name = cut
		}
		definition := fs.Lookup(name)
		if definition == nil {
			continue
		}
		if boolFlag, ok := definition.Value.(interface{ IsBoolFlag() bool }); ok && boolFlag.IsBoolFlag() {
			continue
		}
		if !strings.Contains(arg, "=") && i+1 < len(args) {
			flagArgs = append(flagArgs, args[i+1])
			i++
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	return positionals, nil
}

func flagCode(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}

func isDir(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // explicit operator-supplied local path for offline CLI.
	return err == nil && info.IsDir()
}

func looksLikeJSON(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".json")
}

func readFileLimited(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path) //nolint:gosec // explicit operator-supplied local path for offline CLI.
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds size limit", filepath.Base(path))
	}
	return data, nil
}

func copyContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	bufferPtr := copyBufferPool.Get().(*[]byte)
	defer copyBufferPool.Put(bufferPtr)
	buffer := *bufferPtr
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, readErr := src.Read(buffer)
		if n > 0 {
			written := 0
			for written < n {
				if err := ctx.Err(); err != nil {
					return total, err
				}
				count, writeErr := dst.Write(buffer[written:n])
				total += int64(count)
				written += count
				if writeErr != nil {
					return total, writeErr
				}
				if count == 0 {
					return total, io.ErrShortWrite
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return total, nil
			}
			return total, readErr
		}
	}
}

func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer handle.Close()
	return handle.Sync()
}

func writeJSON(stdout, stderr io.Writer, value any) int {
	data, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		fmt.Fprintf(stderr, "drydock: encode output: %v\n", err)
		return 1
	}
	if _, err := fmt.Fprintln(stdout, string(data)); err != nil {
		fmt.Fprintf(stderr, "drydock: write output: %v\n", err)
		return 1
	}
	return 0
}
