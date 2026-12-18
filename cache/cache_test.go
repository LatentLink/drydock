package cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/LatentLink/drydock/registry"
)

func TestEntryRoundTripAndObjectOperations(t *testing.T) {
	store, err := New(t.TempDir(), 1024)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := []byte("hello-cache")
	digest := digestOf(content)
	entry := Entry{
		SchemaVersion: SchemaVersion,
		Locator:       registry.Locator{Scheme: "custom", Reference: "repo@pin"},
		ImmutableID:   "pin",
		Files:         []registry.File{{Path: "a.txt", Size: int64(len(content)), Digest: digest}},
	}
	key, err := store.WriteEntry(entry)
	if err != nil {
		t.Fatalf("WriteEntry() = %v", err)
	}
	if key != store.Key(entry.Locator, entry.ImmutableID) {
		t.Fatalf("key mismatch")
	}
	read, err := store.ReadEntry(key)
	if err != nil {
		t.Fatalf("ReadEntry() = %v", err)
	}
	if read.ImmutableID != "pin" || len(read.Files) != 1 {
		t.Fatalf("entry = %+v", read)
	}
	if err := store.PutObject(digest, content); err != nil {
		t.Fatalf("PutObject() = %v", err)
	}
	reader, err := store.ReadObject(digest)
	if err != nil {
		t.Fatalf("ReadObject() = %v", err)
	}
	got, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("ReadObject() = %q, %v", got, err)
	}
	partial, err := store.PartialPath(digest)
	if err != nil {
		t.Fatalf("PartialPath() = %v", err)
	}
	if err := os.MkdirAll(store.Root+"/objects/sha256", 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(partial, []byte("part"), 0o600); err != nil {
		t.Fatalf("WriteFile(partial) = %v", err)
	}
	offset, err := store.ResumeOffset(digest)
	if err != nil || offset != 4 {
		t.Fatalf("ResumeOffset() = %d, %v", offset, err)
	}
}

func TestCacheErrorsAndQuota(t *testing.T) {
	store, err := New(t.TempDir(), 4)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	if _, err := New("", 0); err == nil {
		t.Fatal("New(empty) succeeded")
	}
	if _, err := New("root", -1); err == nil {
		t.Fatal("New(negative quota) succeeded")
	}
	content := []byte("hello") // 5 bytes over quota 4
	digest := digestOf(content)
	if err := store.PutObject(digest, content); err == nil {
		t.Fatal("PutObject(over quota) succeeded")
	}
	store.QuotaBytes = 100
	if err := store.PutObject(digest, []byte("other")); err == nil {
		t.Fatal("PutObject(digest mismatch) succeeded")
	}
	if err := store.PutObject("bad", content); err == nil {
		t.Fatal("PutObject(bad digest) succeeded")
	}
	if _, err := store.ObjectPath("sha256:" + strings.Repeat("A", 64)); err == nil {
		t.Fatal("ObjectPath(uppercase digest) succeeded")
	}
	if _, err := store.ReadObject(digest); err == nil {
		t.Fatal("ReadObject(missing) succeeded")
	}
	if err := store.CheckQuota(-1); err == nil {
		t.Fatal("CheckQuota(negative) succeeded")
	}
	entry := Entry{SchemaVersion: SchemaVersion, Locator: registry.Locator{Scheme: "custom", Reference: "x"}, ImmutableID: "id", Files: []registry.File{{Path: "a.txt", Size: 1, Digest: digest}}}
	key, err := store.WriteEntry(entry)
	if err != nil {
		t.Fatalf("WriteEntry() = %v", err)
	}
	if _, err := store.ReadEntry(key + "x"); err == nil {
		t.Fatal("ReadEntry(missing key) succeeded")
	}
	if _, err := store.ReadEntry("../escape"); err == nil {
		t.Fatal("ReadEntry(traversal) succeeded")
	}
	if _, err := store.WriteEntry(Entry{}); err == nil {
		t.Fatal("WriteEntry(empty) succeeded")
	}
}

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
