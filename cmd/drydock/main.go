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

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/adapters/source/hf"
	httpsource "github.com/LatentLink/drydock/adapters/source/http"
	"github.com/LatentLink/drydock/adapters/source/local"
	"github.com/LatentLink/drydock/bundle"
	"github.com/LatentLink/drydock/cache"
	"github.com/LatentLink/drydock/emit"
	"github.com/LatentLink/drydock/model_spec"
	"github.com/LatentLink/drydock/registry"
)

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

func defaultRouter(endpoint, credentialRef string) (*registry.Router, error) {
	cfg := hf.Config{Endpoint: endpoint}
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
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 {
		fmt.Fprintln(stderr, "usage: drydock resolve <locator> [--endpoint url]")
		return 2
	}
	router, err := defaultRouter(*endpoint, *credentialRef)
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
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 || strings.TrimSpace(*cacheDir) == "" {
		fmt.Fprintln(stderr, "usage: drydock fetch <locator> --cache <dir> [--endpoint url]")
		return 2
	}
	router, err := defaultRouter(*endpoint, *credentialRef)
	if err != nil {
		fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
		return 1
	}
	source, resolved, err := router.Resolve(context.Background(), positionals[0])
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
			reader, openErr := source.Open(context.Background(), resolved, file, registry.OpenOptions{})
			if openErr != nil {
				fmt.Fprintf(stderr, "drydock fetch: %v\n", openErr)
				return 1
			}
			data, readErr := io.ReadAll(reader)
			_ = reader.Close()
			if readErr != nil {
				fmt.Fprintf(stderr, "drydock fetch: read %q failed\n", file.Path)
				return 1
			}
			digest = digestOf(data)
			if err := store.PutObject(digest, data); err != nil {
				fmt.Fprintf(stderr, "drydock fetch: %v\n", err)
				return 1
			}
		} else {
			expectedSize := file.Size
			if expectedSize == 0 {
				expectedSize = -1
			}
			err := store.DownloadObject(context.Background(), digest, expectedSize, func(offset int64) (io.ReadCloser, error) {
				return source.Open(context.Background(), resolved, file, registry.OpenOptions{Offset: offset})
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
	positionals, err := parseCommandFlags(fs, args)
	if err != nil {
		return flagCode(err)
	}
	if len(positionals) != 1 || strings.TrimSpace(*outDir) == "" {
		fmt.Fprintln(stderr, "usage: drydock prepare <local://dir> --out <dir> [--format gguf] [--quantization q4_k_m]")
		return 2
	}
	if strings.ToLower(*format) != "gguf" {
		fmt.Fprintln(stderr, "drydock prepare: offline v1 prepare supports existing GGUF artifacts only")
		return 1
	}
	router, err := defaultRouter(*endpoint, *credentialRef)
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	source, locator, err := router.Parse(positionals[0])
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	resolved, err := source.Resolve(context.Background(), locator)
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	var selected *registry.File
	var metadataDir string
	var metadataFS iofs.FS
	var openSelected func() (io.ReadCloser, error)
	if locator.Scheme == "local" {
		for i := range resolved.Files {
			if strings.HasSuffix(strings.ToLower(resolved.Files[i].Path), ".gguf") {
				selected = &resolved.Files[i]
				break
			}
		}
		if selected == nil {
			fmt.Fprintln(stderr, "drydock prepare: no existing GGUF artifact found; conversion toolchain is not configured in this CLI")
			return 1
		}
		metadataDir = filepath.FromSlash(locator.Reference)
		fileCopy := *selected
		openSelected = func() (io.ReadCloser, error) {
			return source.Open(context.Background(), resolved, fileCopy, registry.OpenOptions{})
		}
	} else {
		if strings.TrimSpace(*cacheDir) == "" {
			fmt.Fprintln(stderr, "drydock prepare: --cache is required for fetched sources; run drydock fetch first")
			return 2
		}
		store, err := cache.New(*cacheDir, 0)
		if err != nil {
			fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
			return 1
		}
		entry, err := store.ReadEntry(store.Key(resolved.Locator, resolved.ImmutableID))
		if err != nil {
			fmt.Fprintf(stderr, "drydock prepare: source is not in cache; run drydock fetch first: %v\n", err)
			return 1
		}
		for i := range entry.Files {
			if strings.HasSuffix(strings.ToLower(entry.Files[i].Path), ".gguf") {
				selected = &entry.Files[i]
				break
			}
		}
		if selected == nil {
			fmt.Fprintln(stderr, "drydock prepare: no existing GGUF artifact found; conversion toolchain is not configured in this CLI")
			return 1
		}
		metadataFS = store.EntryFS(entry)
		fileCopy := *selected
		openSelected = func() (io.ReadCloser, error) {
			return store.ReadObject(fileCopy.Digest)
		}
	}
	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	reader, err := openSelected()
	if err != nil {
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	outputPath := filepath.Join(*outDir, "model.gguf")
	output, err := os.OpenFile(outputPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = reader.Close()
		fmt.Fprintf(stderr, "drydock prepare: %v\n", err)
		return 1
	}
	hasher := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(output, hasher), reader)
	_ = reader.Close()
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		fmt.Fprintln(stderr, "drydock prepare: copy artifact failed")
		return 1
	}
	actualDigest := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if selected.Digest != "" && selected.Digest != actualDigest {
		fmt.Fprintln(stderr, "drydock prepare: prepared artifact digest does not match source manifest")
		return 1
	}
	spec, err := emit.Emit(emit.Request{
		Source: locator.String(), ModelID: *modelID, Version: *version, Variant: *variant,
		Format: *format, Quantization: *quant, ArtifactPath: outputPath,
		MetadataDir: metadataDir, MetadataFS: metadataFS,
		Provenance: &model_spec.Provenance{Source: resolved.Locator.String(), Version: resolved.ImmutableID},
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
	target := positionals[0]
	if strings.HasSuffix(strings.ToLower(target), ".bundle") || !isDir(target) && !looksLikeJSON(target) {
		spec, err := bundle.Verify(target)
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
	data, err := os.ReadFile(specPath) //nolint:gosec // explicit operator-supplied local path for offline CLI.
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
		fileData, err := os.ReadFile(artifact.Location)
		if err != nil {
			fmt.Fprintf(stderr, "drydock verify: artifact %q: %v\n", artifact.ID, err)
			return 1
		}
		if digestOf(fileData) != artifact.Digest || int64(len(fileData)) != artifact.SizeBytes {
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
	data, err := os.ReadFile(specPath) //nolint:gosec // explicit operator-supplied local path for offline CLI.
	if err != nil {
		fmt.Fprintf(stderr, "drydock bundle: %v\n", err)
		return 1
	}
	spec, err := model_spec.Decode(data)
	if err != nil {
		fmt.Fprintf(stderr, "drydock bundle: %v\n", err)
		return 1
	}
	digest, err := bundle.Create(spec, *out)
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
		if fs.Lookup(name) == nil {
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

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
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
