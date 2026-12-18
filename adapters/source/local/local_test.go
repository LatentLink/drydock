package local

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LatentLink/drydock/registry"
)

func TestLocalResolveAndOpen(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatalf("WriteFile(a) = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "b.txt"), []byte("world"), 0o600); err != nil {
		t.Fatalf("WriteFile(b) = %v", err)
	}
	source := New()
	raw := "local://" + filepath.ToSlash(root)
	locator, err := source.Parse(raw)
	if err != nil {
		t.Fatalf("Parse() = %v", err)
	}
	resolved, err := source.Resolve(context.Background(), locator)
	if err != nil {
		t.Fatalf("Resolve() = %v", err)
	}
	if len(resolved.Files) != 2 || resolved.Files[0].Path != "a.txt" || resolved.Files[1].Path != "sub/b.txt" {
		t.Fatalf("files = %+v", resolved.Files)
	}
	if !strings.HasPrefix(resolved.Files[0].Digest, "sha256:") || resolved.Files[0].Size != 5 {
		t.Fatalf("file = %+v", resolved.Files[0])
	}
	reader, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{Offset: 1})
	if err != nil {
		t.Fatalf("Open(offset) = %v", err)
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(data) != "ello" {
		t.Fatalf("Open(offset) = %q, %v", data, err)
	}
	if _, err := source.Open(context.Background(), resolved, registry.File{Path: "../escape"}, registry.OpenOptions{}); err == nil {
		t.Fatal("Open(escape) succeeded")
	}
	if _, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{Offset: -1}); err == nil {
		t.Fatal("Open(negative offset) succeeded")
	}
}

func TestLocalErrorsAndParse(t *testing.T) {
	source := New()
	for _, raw := range []string{"file:///tmp", "local://", "local://"} {
		if _, err := source.Parse(raw); err == nil {
			t.Fatalf("Parse(%q) succeeded, want error", raw)
		}
	}
	empty := t.TempDir()
	locator, _ := source.Parse("local://" + filepath.ToSlash(empty))
	if _, err := source.Resolve(context.Background(), locator); err == nil {
		t.Fatal("Resolve(empty) succeeded")
	}
	missing, _ := source.Parse("local://" + filepath.ToSlash(filepath.Join(empty, "missing")))
	if _, err := source.Resolve(context.Background(), missing); err == nil {
		t.Fatal("Resolve(missing) succeeded")
	}
	filePath := filepath.Join(empty, "file")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	fileLocator, _ := source.Parse("local://" + filepath.ToSlash(filePath))
	if _, err := source.Resolve(context.Background(), fileLocator); err == nil {
		t.Fatal("Resolve(file path) succeeded")
	}
	if _, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "x"}); err == nil {
		t.Fatal("Resolve(wrong scheme) succeeded")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := source.Resolve(canceled, locator); err == nil {
		t.Fatal("Resolve(canceled) succeeded")
	}
}
