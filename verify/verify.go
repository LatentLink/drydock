// Package verify implements offline content, index, shard, and metadata
// verification over Drydock's cache layout. It never downloads content.
package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	json "encoding/json/v2"

	"github.com/LatentLink/drydock/cache"
	"github.com/LatentLink/drydock/registry"
)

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
	if store == nil {
		return Report{}, errors.New("verify: cache store is required")
	}
	entry, err := store.ReadEntry(key)
	if err != nil {
		return Report{}, fmt.Errorf("verify: read cache entry: %w", err)
	}
	sizes := make(map[string]int64, len(entry.Files))
	filesByPath := make(map[string]registry.File, len(entry.Files))
	var report Report
	for _, file := range entry.Files {
		if strings.TrimSpace(file.Digest) == "" {
			return Report{}, fmt.Errorf("verify: file %q has no declared digest", file.Path)
		}
		size, verifyErr := verifyObject(store, file)
		if verifyErr != nil {
			return Report{}, verifyErr
		}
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

func verifyObject(store *cache.Store, file registry.File) (int64, error) {
	handle, err := store.ReadObject(file.Digest)
	if err != nil {
		return 0, fmt.Errorf("verify: file %q: %w", file.Path, err)
	}
	defer handle.Close()
	hasher := sha256.New()
	size, err := io.Copy(hasher, handle)
	if err != nil {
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

func readObject(store *cache.Store, digest string) ([]byte, error) {
	handle, err := store.ReadObject(digest)
	if err != nil {
		return nil, fmt.Errorf("verify: read cache object: %w", err)
	}
	defer handle.Close()
	data, err := io.ReadAll(handle)
	if err != nil {
		return nil, errors.New("verify: read cache object failed")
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
