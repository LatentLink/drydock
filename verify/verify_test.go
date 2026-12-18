package verify

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LatentLink/drydock/cache"
	"github.com/LatentLink/drydock/registry"
)

func TestCacheVerifyValidAndMutants(t *testing.T) {
	store, entry, key := fixtureCache(t)
	report, err := Cache(store, key)
	if err != nil {
		t.Fatalf("Cache(valid) = %v", err)
	}
	if report.Files != 3 || report.Shards != 1 || report.ModelType != "llama" || report.License != "Apache-2.0" || report.Provenance == "" {
		t.Fatalf("report = %+v", report)
	}

	t.Run("missing index", func(t *testing.T) {
		mutated := entry
		var files []registry.File
		for _, file := range entry.Files {
			if file.Path != "model.safetensors.index.json" {
				files = append(files, file)
			}
		}
		mutated.Files = files
		k, err := store.WriteEntry(mutated)
		if err != nil {
			t.Fatalf("WriteEntry() = %v", err)
		}
		if _, err := Cache(store, k); err == nil || !strings.Contains(err.Error(), "index.json") {
			t.Fatalf("Cache(missing index) = %v", err)
		}
	})

	t.Run("missing object", func(t *testing.T) {
		mutated := entry
		mutated.Files = append(append([]registry.File(nil), entry.Files...), registry.File{Path: "extra.bin", Size: 1, Digest: "sha256:" + strings.Repeat("b", 64)})
		k, err := store.WriteEntry(mutated)
		if err != nil {
			t.Fatalf("WriteEntry() = %v", err)
		}
		if _, err := Cache(store, k); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("Cache(missing object) = %v", err)
		}
	})

	t.Run("corrupt object content", func(t *testing.T) {
		path, err := store.ObjectPath(entry.Files[2].Digest)
		if err != nil {
			t.Fatalf("ObjectPath() = %v", err)
		}
		if err := os.WriteFile(path, []byte("secret-token-leak-value!"), 0o600); err != nil {
			t.Fatalf("WriteFile(corrupt) = %v", err)
		}
		_, err = Cache(store, key)
		if err == nil {
			t.Fatal("Cache(corrupt) succeeded")
		}
		if strings.Contains(err.Error(), "secret-token-leak-value") {
			t.Fatalf("error echoed corrupt content: %v", err)
		}
	})

	t.Run("shard missing", func(t *testing.T) {
		mutated := entry
		mutated.Files = nil
		for _, file := range entry.Files {
			if file.Path != "model-00001-of-00001.safetensors" {
				mutated.Files = append(mutated.Files, file)
			}
		}
		k, err := store.WriteEntry(mutated)
		if err != nil {
			t.Fatalf("WriteEntry() = %v", err)
		}
		if _, err := Cache(store, k); err == nil || !strings.Contains(err.Error(), "missing shard") {
			t.Fatalf("Cache(missing shard) = %v", err)
		}
	})
}

func TestCacheRejectsMissingStoreAndEntry(t *testing.T) {
	if _, err := Cache(nil, "key"); err == nil {
		t.Fatal("Cache(nil) succeeded")
	}
	store, err := cache.New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("cache.New() = %v", err)
	}
	if _, err := Cache(store, "missing"); err == nil {
		t.Fatal("Cache(missing entry) succeeded")
	}
}

func fixtureCache(t *testing.T) (*cache.Store, cache.Entry, string) {
	t.Helper()
	store, err := cache.New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("cache.New() = %v", err)
	}
	files := make([]registry.File, 0, 3)
	for _, name := range []string{"config.json", "model.safetensors.index.json", "model-00001-of-00001.safetensors"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatalf("ReadFile(%s) = %v", name, err)
		}
		digest := testDigest(data)
		if err := store.PutObject(digest, data); err != nil {
			t.Fatalf("PutObject(%s) = %v", name, err)
		}
		files = append(files, registry.File{Path: name, Size: int64(len(data)), Digest: digest})
	}
	entry := cache.Entry{
		SchemaVersion: cache.SchemaVersion,
		Locator:       registry.Locator{Scheme: "local", Reference: "fixture"},
		ImmutableID:   "fixture-commit",
		Files:         files,
	}
	key, err := store.WriteEntry(entry)
	if err != nil {
		t.Fatalf("WriteEntry() = %v", err)
	}
	return store, entry, key
}

func testDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
