package hf

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	if _, err := New(Config{Endpoint: "http://example.invalid"}); err == nil {
		t.Fatal("New(http endpoint without opt-in) succeeded")
	}
	if _, err := New(Config{Endpoint: "http://example.invalid", AllowInsecureHTTP: true}); err != nil {
		t.Fatalf("New(http endpoint with explicit opt-in) = %v", err)
	}
}

func TestResolveAndOpenWithOffsetAndAuth(t *testing.T) {
	const secret = "super-secret-token"
	hash := strings.Repeat("a", 64)
	commit := strings.Repeat("1", 40)
	var sawAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/models/org/model/revision/tag-v1":
			_, _ = io.WriteString(w, `{"sha":"`+commit+`","siblings":[{"rfilename":"config.json","size":2,"lfs":{"oid":"`+hash+`","size":2}},{"rfilename":"model.gguf","size":4}]}`)
		case "/org/model/resolve/" + commit + "/config.json":
			if r.Header.Get("Range") == "bytes=1-" {
				w.WriteHeader(http.StatusPartialContent)
				_, _ = io.WriteString(w, "b")
				return
			}
			_, _ = io.WriteString(w, "ab")
		case "/org/model/resolve/" + commit + "/model.gguf":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, "def")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	source, err := New(Config{Endpoint: server.URL, AllowInsecureHTTP: true, TokenRef: "keyring://hf", Secrets: staticSecrets(secret)})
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
	if resolved.ImmutableID != commit || resolved.RequestedRevision != "tag-v1" || len(resolved.Files) != 2 {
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
}

func TestResolveRejectsNonImmutableCommit(t *testing.T) {
	for _, sha := range []string{"", "commitsha", strings.Repeat("a", 39), strings.Repeat("a", 41), strings.Repeat("g", 40), "../" + strings.Repeat("a", 37)} {
		t.Run(sha, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"sha":"`+sha+`","siblings":[{"rfilename":"config.json","size":2}]}`)
			}))
			defer server.Close()
			source, err := New(Config{Endpoint: server.URL, AllowInsecureHTTP: true})
			if err != nil {
				t.Fatalf("New() = %v", err)
			}
			if _, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "org/model@tag"}); err == nil {
				t.Fatal("Resolve(non-immutable commit) succeeded")
			}
		})
	}
	// Open also rejects non-40-hex resolved immutable ids.
	source, _ := New(Config{Endpoint: "https://example.invalid"})
	_, err := source.Open(context.Background(), registry.Resolved{
		Locator: registry.Locator{Scheme: "hf", Reference: "org/model@tag"}, ImmutableID: "commitsha",
		Files: []registry.File{{Path: "config.json"}},
	}, registry.File{Path: "config.json"}, registry.OpenOptions{})
	if err == nil {
		t.Fatal("Open(non-immutable resolved) succeeded")
	}
}

func TestErrorsDoNotLeakSecrets(t *testing.T) {
	const secret = "very-secret-value"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	source, err := New(Config{Endpoint: server.URL, AllowInsecureHTTP: true, TokenRef: "keyring://hf", Secrets: staticSecrets(secret)})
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
	if !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("error = %v, want unauthorized", err)
	}
	source, _ = New(Config{Endpoint: server.URL, AllowInsecureHTTP: true, TokenRef: "keyring://hf"})
	if _, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "org/model@abc"}); err == nil {
		t.Fatal("Resolve(missing resolver) succeeded")
	}
}

func TestHTTPHeaderAndIdleReadTimeouts(t *testing.T) {
	commit := strings.Repeat("2", 40)
	hash := strings.Repeat("b", 64)
	t.Run("response header timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(150 * time.Millisecond)
			_, _ = io.WriteString(w, `{"sha":"`+commit+`","siblings":[{"rfilename":"a.bin","size":1}]}`)
		}))
		defer server.Close()
		source, err := New(Config{Endpoint: server.URL, AllowInsecureHTTP: true, ResponseHeaderTimeout: 30 * time.Millisecond, IdleReadTimeout: time.Second})
		if err != nil {
			t.Fatalf("New() = %v", err)
		}
		if _, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "org/model@tag"}); err == nil {
			t.Fatal("Resolve(header timeout) succeeded")
		}
	})
	t.Run("idle read timeout is not a whole-response timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/models/org/model/revision/tag":
				_, _ = io.WriteString(w, `{"sha":"`+commit+`","siblings":[{"rfilename":"a.bin","size":5,"lfs":{"oid":"`+hash+`","size":5}}]}`)
			case "/org/model/resolve/" + commit + "/a.bin":
				flusher, _ := w.(http.Flusher)
				for _, chunk := range []string{"a", "b", "c", "d", "e"} {
					_, _ = io.WriteString(w, chunk)
					if flusher != nil {
						flusher.Flush()
					}
					time.Sleep(20 * time.Millisecond)
				}
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()
		// Each gap (20ms) is below the 80ms idle timeout even though total
		// streaming time exceeds it; streaming must not be truncated.
		source, err := New(Config{Endpoint: server.URL, AllowInsecureHTTP: true, ResponseHeaderTimeout: time.Second, IdleReadTimeout: 80 * time.Millisecond})
		if err != nil {
			t.Fatalf("New() = %v", err)
		}
		resolved, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "org/model@tag"})
		if err != nil {
			t.Fatalf("Resolve() = %v", err)
		}
		reader, err := source.Open(context.Background(), resolved, resolved.Files[0], registry.OpenOptions{})
		if err != nil {
			t.Fatalf("Open() = %v", err)
		}
		data, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil || string(data) != "abcde" {
			t.Fatalf("Open(body) = %q, %v", data, err)
		}
	})
	t.Run("stalled body fails idle timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/models/org/model/revision/tag":
				_, _ = io.WriteString(w, `{"sha":"`+commit+`","siblings":[{"rfilename":"a.bin","size":5,"lfs":{"oid":"`+hash+`","size":5}}]}`)
			case "/org/model/resolve/" + commit + "/a.bin":
				_, _ = io.WriteString(w, "a")
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				time.Sleep(150 * time.Millisecond)
				_, _ = io.WriteString(w, "bcde")
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()
		source, err := New(Config{Endpoint: server.URL, AllowInsecureHTTP: true, ResponseHeaderTimeout: time.Second, IdleReadTimeout: 30 * time.Millisecond})
		if err != nil {
			t.Fatalf("New() = %v", err)
		}
		resolved, err := source.Resolve(context.Background(), registry.Locator{Scheme: "hf", Reference: "org/model@tag"})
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
	if !isCommitSHA(strings.Repeat("a", 40)) || isCommitSHA("short") || isCommitSHA(strings.Repeat("A", 40)) {
		t.Fatal("isCommitSHA() unexpected")
	}
	if statusError(http.StatusOK, "op") != nil || statusError(http.StatusForbidden, "op") == nil || statusError(http.StatusNotFound, "op") == nil || statusError(http.StatusServiceUnavailable, "op") == nil || statusError(http.StatusRequestedRangeNotSatisfiable, "op") == nil || statusError(http.StatusBadRequest, "op") == nil {
		t.Fatal("statusError mapping unexpected")
	}
}
