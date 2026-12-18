package cache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LatentLink/drydock/registry"
)

func TestDownloadObjectResumeAndVerify(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := []byte("streamed-content")
	digest := digestOf(content)
	partial, err := store.PartialPath(digest)
	if err != nil {
		t.Fatalf("PartialPath() = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(partial, content[:5], 0o600); err != nil {
		t.Fatalf("WriteFile(partial) = %v", err)
	}
	offsets := []int64{}
	err = store.DownloadObject(context.Background(), digest, int64(len(content)), func(offset int64) (io.ReadCloser, error) {
		offsets = append(offsets, offset)
		return io.NopCloser(bytes.NewReader(content[offset:])), nil
	})
	if err != nil {
		t.Fatalf("DownloadObject() = %v", err)
	}
	if len(offsets) != 1 || offsets[0] != 5 {
		t.Fatalf("resume offsets = %v, want [5]", offsets)
	}
	reader, err := store.ReadObject(digest)
	if err != nil {
		t.Fatalf("ReadObject() = %v", err)
	}
	got, _ := io.ReadAll(reader)
	_ = reader.Close()
	if string(got) != string(content) {
		t.Fatalf("content = %q", got)
	}
	size, err := store.ObjectSize(digest)
	if err != nil || size != int64(len(content)) {
		t.Fatalf("ObjectSize() = %d, %v", size, err)
	}
	// Existing object returns without calling opener.
	err = store.DownloadObject(context.Background(), digest, int64(len(content)), func(int64) (io.ReadCloser, error) {
		return nil, errors.New("must not open")
	})
	if err != nil {
		t.Fatalf("DownloadObject(existing) = %v", err)
	}
}

func TestDownloadObjectFailuresAndEntryFS(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := []byte("abc")
	digest := digestOf(content)
	if err := store.DownloadObject(context.Background(), digest, 99, func(int64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(content)), nil
	}); err == nil {
		t.Fatal("DownloadObject(size mismatch) succeeded")
	}
	if err := store.DownloadObject(context.Background(), digest, -1, func(int64) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("wrong")), nil
	}); err == nil {
		t.Fatal("DownloadObject(digest mismatch) succeeded")
	}
	if err := store.DownloadObject(context.Background(), digest, -1, func(int64) (io.ReadCloser, error) {
		return nil, errors.New("open failed")
	}); err == nil {
		t.Fatal("DownloadObject(opener error) succeeded")
	}
	if err := store.DownloadObject(context.Background(), digest, -1, nil); err == nil {
		t.Fatal("DownloadObject(nil opener) succeeded")
	}
	if err := store.PutObject(digest, content); err != nil {
		t.Fatalf("PutObject() = %v", err)
	}
	entry := Entry{SchemaVersion: SchemaVersion, Locator: registry.Locator{Scheme: "local", Reference: "fixture"}, ImmutableID: "id", Files: []registry.File{
		{Path: "a.txt", Size: 3, Digest: digest},
	}}
	fsys := store.EntryFS(entry)
	data, err := fsys.ReadFile("a.txt")
	if err != nil || string(data) != "abc" {
		t.Fatalf("ReadFile() = %q, %v", data, err)
	}
	info, err := fsys.Stat("a.txt")
	if err != nil || info.Size() != 3 || info.IsDir() {
		t.Fatalf("Stat() = %+v, %v", info, err)
	}
	file, err := fsys.Open("a.txt")
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	_ = file.Close()
	if _, err := fsys.ReadFile("missing"); err == nil {
		t.Fatal("ReadFile(missing) succeeded")
	}
	if _, err := fsys.ReadFile("../a.txt"); err == nil {
		t.Fatal("ReadFile(traversal) succeeded")
	}
}
