package httpsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LatentLink/drydock/registry"
)

func TestParseAndResolveStaticURL(t *testing.T) {
	digest := strings.Repeat("a", 64)
	raw := "https://example.invalid/path/model.gguf#sha256=" + digest + "&size=42"
	source := New(Config{})
	locator, err := source.Parse(raw)
	if err != nil {
		t.Fatalf("Parse() = %v", err)
	}
	if locator.Scheme != "https" || locator.Reference != raw {
		t.Fatalf("locator = %+v", locator)
	}
	resolved, err := source.Resolve(context.Background(), locator)
	if err != nil {
		t.Fatalf("Resolve() = %v", err)
	}
	if resolved.ImmutableID != "sha256:"+digest || len(resolved.Files) != 1 || resolved.Files[0].Path != "model.gguf" || resolved.Files[0].Size != 42 {
		t.Fatalf("resolved = %+v", resolved)
	}
	for _, bad := range []string{
		"http://example.invalid/model.gguf#sha256=" + digest + "&size=1",
		"https://example.invalid/model.gguf",
		"https://example.invalid/model.gguf#sha256=" + strings.Repeat("A", 64) + "&size=1",
		"https://example.invalid/model.gguf#sha256=" + digest + "&size=-1",
		"https://example.invalid/model.gguf#sha256=" + digest,
		"https://example.invalid/model.gguf#sha256=" + digest + "&size=1&extra=x",
		"https://user@example.invalid/model.gguf#sha256=" + digest + "&size=1",
		"https://example.invalid/#sha256=" + digest + "&size=1",
	} {
		if _, err := source.Parse(bad); err == nil {
			t.Fatalf("Parse(%q) succeeded", bad)
		}
	}
	if _, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: raw}); err == nil {
		t.Fatal("Resolve(wrong scheme) succeeded")
	}
}

func TestOpenStaticURLWithOffset(t *testing.T) {
	content := []byte("static-model-data")
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/model.gguf" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Range") == "bytes=7-" {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(content[7:])
			return
		}
		_, _ = w.Write(content)
	}))
	defer server.Close()
	source := New(Config{Client: server.Client()})
	raw := server.URL + "/model.gguf#sha256=" + digest + "&size=" + "17"
	locator, err := source.Parse(raw)
	if err != nil {
		t.Fatalf("Parse() = %v", err)
	}
	resolved, err := source.Resolve(context.Background(), locator)
	if err != nil {
		t.Fatalf("Resolve() = %v", err)
	}
	reader, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{Offset: 7})
	if err != nil {
		t.Fatalf("Open(offset) = %v", err)
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(data) != string(content[7:]) {
		t.Fatalf("Open(offset) = %q, %v", data, err)
	}
	if _, err := source.Open(context.Background(), resolved, registry.File{Path: "other.gguf"}, registry.OpenOptions{}); err == nil {
		t.Fatal("Open(wrong file) succeeded")
	}
	if _, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{Offset: -1}); err == nil {
		t.Fatal("Open(negative offset) succeeded")
	}
	if _, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{}); err != nil {
		t.Fatalf("Open(full) = %v", err)
	}
}

func TestStaticURLStatusErrors(t *testing.T) {
	if statusError(http.StatusOK) != nil || statusError(http.StatusUnauthorized) == nil || statusError(http.StatusForbidden) == nil || statusError(http.StatusNotFound) == nil || statusError(http.StatusServiceUnavailable) == nil || statusError(http.StatusRequestedRangeNotSatisfiable) == nil || statusError(http.StatusBadRequest) == nil {
		t.Fatal("statusError mapping unexpected")
	}
}
