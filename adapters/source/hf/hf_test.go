package hf

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LatentLink/drydock/registry"
)

type staticSecrets string

func (s staticSecrets) Resolve(context.Context, string) (string, error) { return string(s), nil }

func TestParseAndFloatingRefusal(t *testing.T) {
	source, err := New(Config{Endpoint: "https://example.invalid"})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	locator, err := source.Parse("hf://org/model@abc123")
	if err != nil {
		t.Fatalf("Parse() = %v", err)
	}
	if locator.Scheme != "hf" || locator.Reference != "org/model@abc123" {
		t.Fatalf("locator = %+v", locator)
	}
	for _, raw := range []string{
		"https://org/model@rev", "hf://model@rev", "hf://org/model",
		"hf://org/model@", "hf://org/../model@rev", "hf://org/model@main",
		"hf://org/model@master", "hf://org/model@HEAD", "hf://org/model@rev/with/slash",
	} {
		if _, err := source.Parse(raw); err == nil {
			t.Fatalf("Parse(%q) succeeded, want error", raw)
		}
	}
	if _, err := New(Config{Endpoint: "://bad"}); err == nil {
		t.Fatal("New(bad endpoint) succeeded")
	}
	if _, err := New(Config{Endpoint: "https://example.invalid?q=1"}); err == nil {
		t.Fatal("New(endpoint with query) succeeded")
	}
}

func TestResolveAndOpenWithOffsetAndAuth(t *testing.T) {
	const secret = "super-secret-token"
	hash := strings.Repeat("a", 64)
	var sawAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/models/org/model/revision/tag-v1":
			_, _ = io.WriteString(w, `{"sha":"commitsha","siblings":[{"rfilename":"config.json","size":2,"lfs":{"oid":"`+hash+`","size":2}},{"rfilename":"model.gguf","size":4}]}`)
		case "/org/model/resolve/commitsha/config.json":
			if r.Header.Get("Range") == "bytes=1-" {
				w.WriteHeader(http.StatusPartialContent)
				_, _ = io.WriteString(w, "b")
				return
			}
			_, _ = io.WriteString(w, "ab")
		case "/org/model/resolve/commitsha/model.gguf":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, "def")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	source, err := New(Config{Endpoint: server.URL, TokenRef: "keyring://hf", Secrets: staticSecrets(secret)})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	locator, err := source.Parse("hf://org/model@tag-v1")
	if err != nil {
		t.Fatalf("Parse() = %v", err)
	}
	resolved, err := source.Resolve(context.Background(), locator)
	if err != nil {
		t.Fatalf("Resolve() = %v", err)
	}
	if sawAuth != "Bearer "+secret {
		t.Fatalf("Authorization = %q", sawAuth)
	}
	if resolved.ImmutableID != "commitsha" || resolved.RequestedRevision != "tag-v1" || len(resolved.Files) != 2 {
		t.Fatalf("resolved = %+v", resolved)
	}
	var configFile registry.File
	for _, file := range resolved.Files {
		if file.Path == "config.json" {
			configFile = file
		}
	}
	if configFile.Digest != "sha256:"+hash || configFile.Size != 2 {
		t.Fatalf("config file = %+v", configFile)
	}
	reader, err := source.Open(context.Background(), resolved, configFile, registry.OpenOptions{Offset: 1})
	if err != nil {
		t.Fatalf("Open(offset) = %v", err)
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(data) != "b" {
		t.Fatalf("Open(offset) data = %q, %v", data, err)
	}
	if _, err := source.Open(context.Background(), resolved, registry.File{Path: "missing"}, registry.OpenOptions{}); err == nil {
		t.Fatal("Open(missing) succeeded")
	}
	if _, err := source.Open(context.Background(), resolved, configFile, registry.OpenOptions{Offset: -1}); err == nil {
		t.Fatal("Open(negative offset) succeeded")
	}
	// Offset with 200 response discards bytes; server returns 404 for model.gguf? handler gives 206; use another path not needed.
}

func TestErrorsDoNotLeakSecrets(t *testing.T) {
	const secret = "very-secret-value"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	source, err := New(Config{Endpoint: server.URL, TokenRef: "keyring://hf", Secrets: staticSecrets(secret)})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	_, err = source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "org/model@abc"})
	if err == nil {
		t.Fatal("Resolve(unauthorized) succeeded")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked secret: %v", err)
	}
	var sourceErr *registry.Error
	if !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("error = %v, want unauthorized", err)
	}
	_ = sourceErr
	// Missing credential resolver also fails closed without secret.
	source, _ = New(Config{Endpoint: server.URL, TokenRef: "keyring://hf"})
	if _, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "org/model@abc"}); err == nil {
		t.Fatal("Resolve(missing resolver) succeeded")
	}
}

func TestNormalizeDigestAndHelpers(t *testing.T) {
	valid := strings.Repeat("A", 64)
	normalized, err := normalizeDigest(valid)
	if err != nil || normalized != "sha256:"+strings.Repeat("a", 64) {
		t.Fatalf("normalizeDigest() = %q, %v", normalized, err)
	}
	if _, err := normalizeDigest("short"); err == nil {
		t.Fatal("normalizeDigest(short) succeeded")
	}
	if got := escapePath("/a b/c"); got != "a%20b/c" {
		t.Fatalf("escapePath() = %q", got)
	}
	if statusError(http.StatusOK, "op") != nil || statusError(http.StatusForbidden, "op") == nil || statusError(http.StatusNotFound, "op") == nil || statusError(http.StatusServiceUnavailable, "op") == nil || statusError(http.StatusRequestedRangeNotSatisfiable, "op") == nil || statusError(http.StatusBadRequest, "op") == nil {
		t.Fatal("statusError mapping unexpected")
	}
}
