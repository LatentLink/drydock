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
	"time"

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

func TestStaticURLTimeoutHandling(t *testing.T) {
	content := []byte("abcde")
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	newSource := func(t *testing.T, server *httptest.Server, headerTimeout, idleTimeout time.Duration) *Source {
		t.Helper()
		source := New(Config{ResponseHeaderTimeout: headerTimeout, IdleReadTimeout: idleTimeout})
		transport := source.client.Transport.(*http.Transport).Clone()
		transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		source.client = &http.Client{Transport: transport}
		return source
	}
	t.Run("header timeout", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write(content)
		}))
		defer server.Close()
		source := newSource(t, server, 30*time.Millisecond, time.Second)
		locator, err := source.Parse(server.URL + "/model.gguf#sha256=" + digest + "&size=5")
		if err != nil {
			t.Fatalf("Parse() = %v", err)
		}
		resolved, err := source.Resolve(context.Background(), locator)
		if err != nil {
			t.Fatalf("Resolve() = %v", err)
		}
		if _, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{}); err == nil {
			t.Fatal("Open(header timeout) succeeded")
		}
	})
	t.Run("idle timeout allows slow progress", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/model.gguf" {
				http.NotFound(w, r)
				return
			}
			flusher, _ := w.(http.Flusher)
			for _, chunk := range []string{"a", "b", "c", "d", "e"} {
				_, _ = io.WriteString(w, chunk)
				if flusher != nil {
					flusher.Flush()
				}
				time.Sleep(20 * time.Millisecond)
			}
		}))
		defer server.Close()
		source := newSource(t, server, time.Second, 80*time.Millisecond)
		locator, err := source.Parse(server.URL + "/model.gguf#sha256=" + digest + "&size=5")
		if err != nil {
			t.Fatalf("Parse() = %v", err)
		}
		resolved, err := source.Resolve(context.Background(), locator)
		if err != nil {
			t.Fatalf("Resolve() = %v", err)
		}
		reader, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{})
		if err != nil {
			t.Fatalf("Open() = %v", err)
		}
		data, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil || string(data) != string(content) {
			t.Fatalf("Open(body) = %q, %v", data, err)
		}
	})
	t.Run("stalled body fails idle timeout", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/model.gguf" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, "a")
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			time.Sleep(150 * time.Millisecond)
			_, _ = io.WriteString(w, "bcde")
		}))
		defer server.Close()
		source := newSource(t, server, time.Second, 30*time.Millisecond)
		locator, err := source.Parse(server.URL + "/model.gguf#sha256=" + digest + "&size=5")
		if err != nil {
			t.Fatalf("Parse() = %v", err)
		}
		resolved, err := source.Resolve(context.Background(), locator)
		if err != nil {
			t.Fatalf("Resolve() = %v", err)
		}
		reader, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{})
		if err != nil {
			t.Fatalf("Open() = %v", err)
		}
		if _, err := io.ReadAll(reader); err == nil {
			t.Fatal("stalled body did not time out")
		}
		_ = reader.Close()
	})
}
