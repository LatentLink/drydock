// Package verify implements offline content, index, shard, and metadata
// verification over Drydock's cache layout. It never downloads content.
package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"runtime"
	"strings"
	"sync"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/cache"
	"github.com/LatentLink/drydock/registry"
)

const (
	maxMetadataBytes = 4 << 20
	copyBufferSize   = 1 << 20
)

var hashBufferPool = sync.Pool{
	New: func() any {
		buffer := make([]byte, copyBufferSize)
		return &buffer
	},
}

// Report summarizes verified cache content and extracted metadata.
type Report struct {
	Files      int    `json:"files"`
	Shards     int    `json:"shards"`
	TotalBytes int64  `json:"total_bytes"`
	ModelType  string `json:"model_type,omitempty"`
	License    string `json:"license,omitempty"`
	Provenance string `json:"provenance,omitempty"`
}

type safetensorsIndex struct {
	Metadata struct {
		TotalSize int64 `json:"total_size"`
	} `json:"metadata"`
	WeightMap map[string]string `json:"weight_map"`
}

type modelMetadata struct {
	ModelType string `json:"model_type"`
	License   any    `json:"license"`
	Source    string `json:"_name_or_path"`
}

// Cache verifies all content-addressed objects in an entry, validates
// model.safetensors.index.json references and shard sizes/digests, and
// extracts partial license/provenance metadata from config.json when present.
func Cache(store *cache.Store, key string) (Report, error) {
	return CacheContext(context.Background(), store, key)
}

// CacheContext is the context-aware offline cache verification entrypoint.
// File hashing runs in a bounded worker pool while errors are reported in
// index order for deterministic results.
func CacheContext(ctx context.Context, store *cache.Store, key string) (Report, error) {
	if store == nil {
		return Report{}, errors.New("verify: cache store is required")
	}
	if err := ctx.Err(); err != nil {
		return Report{}, fmt.Errorf("verify: canceled: %w", err)
	}
	entry, err := store.ReadEntry(key)
	if err != nil {
		return Report{}, fmt.Errorf("verify: read cache entry: %w", err)
	}
	type result struct {
		size int64
		err  error
	}
	results := make([]result, len(entry.Files))
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > 8 {
		workers = 8
	}
	if len(entry.Files) < workers {
		workers = len(entry.Files)
	}
	if workers > 0 {
		jobs := make(chan int)
		var wait sync.WaitGroup
		for range workers {
			wait.Go(func() {
				for index := range jobs {
					file := entry.Files[index]
					if strings.TrimSpace(file.Digest) == "" {
						results[index] = result{err: fmt.Errorf("verify: file %q has no declared digest", file.Path)}
						continue
					}
					size, verifyErr := verifyObject(ctx, store, file)
					results[index] = result{size: size, err: verifyErr}
				}
			})
		}
		for index := range entry.Files {
			if err := ctx.Err(); err != nil {
				break
			}
			jobs <- index
		}
		close(jobs)
		wait.Wait()
		if err := ctx.Err(); err != nil {
			return Report{}, fmt.Errorf("verify: canceled: %w", err)
		}
	}
	sizes := make(map[string]int64, len(entry.Files))
	filesByPath := make(map[string]registry.File, len(entry.Files))
	var report Report
	for index, file := range entry.Files {
		if results[index].err != nil {
			return Report{}, results[index].err
		}
		size := results[index].size
		sizes[file.Path] = size
		filesByPath[file.Path] = file
		report.Files++
		report.TotalBytes += size
	}
	indexFile, ok := filesByPath["model.safetensors.index.json"]
	if !ok {
		return Report{}, errors.New("verify: model.safetensors.index.json is missing from cache entry")
	}
	indexData, err := readObject(store, indexFile.Digest)
	if err != nil {
		return Report{}, err
	}
	var index safetensorsIndex
	if err := json.Unmarshal(indexData, &index, json.RejectUnknownMembers(false)); err != nil {
		return Report{}, fmt.Errorf("verify: invalid model.safetensors.index.json: %w", err)
	}
	if len(index.WeightMap) == 0 {
		return Report{}, errors.New("verify: model.safetensors.index.json weight_map must not be empty")
	}
	shards := make(map[string]struct{})
	var totalShardBytes int64
	for _, shard := range index.WeightMap {
		shards[shard] = struct{}{}
	}
	for shard := range shards {
		if path.Clean(shard) != shard || strings.HasPrefix(shard, "../") || strings.Contains(shard, "\\") {
			return Report{}, fmt.Errorf("verify: index references invalid shard path %q", shard)
		}
		file, exists := filesByPath[shard]
		if !exists {
			return Report{}, fmt.Errorf("verify: index references missing shard %q", shard)
		}
		if file.Size < 0 {
			return Report{}, fmt.Errorf("verify: shard %q has invalid size", shard)
		}
		totalShardBytes += sizes[shard]
		report.Shards++
	}
	if index.Metadata.TotalSize > 0 && index.Metadata.TotalSize != totalShardBytes {
		return Report{}, fmt.Errorf("verify: index metadata total_size %d does not equal shard bytes %d", index.Metadata.TotalSize, totalShardBytes)
	}
	if configFile, ok := filesByPath["config.json"]; ok {
		configData, err := readObject(store, configFile.Digest)
		if err != nil {
			return Report{}, err
		}
		var metadata modelMetadata
		if err := json.Unmarshal(configData, &metadata, json.RejectUnknownMembers(false)); err != nil {
			return Report{}, errors.New("verify: invalid config.json")
		}
		report.ModelType = metadata.ModelType
		report.License = stringifyLicense(metadata.License)
		report.Provenance = metadata.Source
	}
	return report, nil
}

func verifyObject(ctx context.Context, store *cache.Store, file registry.File) (int64, error) {
	handle, err := store.ReadObject(file.Digest)
	if err != nil {
		return 0, fmt.Errorf("verify: file %q: %w", file.Path, err)
	}
	defer handle.Close()
	hasher := sha256.New()
	size, err := hashContext(ctx, hasher, handle)
	if err != nil {
		if ctx.Err() != nil {
			return 0, fmt.Errorf("verify: file %q: canceled: %w", file.Path, ctx.Err())
		}
		return 0, fmt.Errorf("verify: file %q: read failed", file.Path)
	}
	actual := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if actual != file.Digest {
		return 0, fmt.Errorf("verify: file %q content digest does not match declared digest", file.Path)
	}
	if size != file.Size {
		return 0, fmt.Errorf("verify: file %q size %d does not match declared size %d", file.Path, size, file.Size)
	}
	return size, nil
}

// HashFile streams a local file through sha256 and returns its digest and size.
func HashFile(ctx context.Context, path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hasher := sha256.New()
	size, err := hashContext(ctx, hasher, file)
	if err != nil {
		return "", size, err
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), size, nil
}

func hashContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	bufferPtr := hashBufferPool.Get().(*[]byte)
	defer hashBufferPool.Put(bufferPtr)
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

func readObject(store *cache.Store, digest string) ([]byte, error) {
	handle, err := store.ReadObject(digest)
	if err != nil {
		return nil, fmt.Errorf("verify: read cache object: %w", err)
	}
	defer handle.Close()
	data, err := io.ReadAll(io.LimitReader(handle, maxMetadataBytes+1))
	if err != nil {
		return nil, errors.New("verify: read cache object failed")
	}
	if len(data) > maxMetadataBytes {
		return nil, errors.New("verify: cache metadata object exceeds size limit")
	}
	return data, nil
}

func stringifyLicense(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case map[string]any:
		if spdx, ok := typed["spdx"].(string); ok {
			return spdx
		}
		if name, ok := typed["name"].(string); ok {
			return name
		}
	}
	return ""
}
