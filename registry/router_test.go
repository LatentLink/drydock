package registry

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type fakeSource struct{ scheme string }

func (f fakeSource) Scheme() string { return f.scheme }
func (f fakeSource) Parse(raw string) (Locator, error) {
	if !strings.HasPrefix(raw, "custom://") || strings.TrimPrefix(raw, "custom://") == "" {
		return Locator{}, NewError(ErrorInvalidLocator, "fake.parse", "bad locator")
	}
	return Locator{Scheme: "custom", Reference: strings.TrimPrefix(raw, "custom://")}, nil
}
func (f fakeSource) Resolve(context.Context, Locator) (Resolved, error) {
	return Resolved{Locator: Locator{Scheme: "custom", Reference: "item"}, ImmutableID: "commit-1", Files: []File{{Path: "file.bin", Size: 3, Digest: "sha256:" + strings.Repeat("a", 64)}}}, nil
}
func (f fakeSource) Open(context.Context, Resolved, File, OpenOptions) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("abc")), nil
}

func TestRouterCustomAdapterExtension(t *testing.T) {
	router, err := NewRouter(fakeSource{scheme: "custom"})
	if err != nil {
		t.Fatalf("NewRouter() = %v", err)
	}
	source, locator, err := router.Parse("custom://artifact")
	if err != nil {
		t.Fatalf("Parse() = %v", err)
	}
	if source.Scheme() != "custom" || locator.Reference != "artifact" {
		t.Fatalf("parsed = %+v via %v", locator, source)
	}
	_, resolved, err := router.Resolve(context.Background(), "custom://artifact")
	if err != nil {
		t.Fatalf("Resolve() = %v", err)
	}
	if resolved.ImmutableID != "commit-1" || len(resolved.Files) != 1 {
		t.Fatalf("resolved = %+v", resolved)
	}
	reader, err := source.Open(context.Background(), resolved, resolved.Files[0], OpenOptions{})
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(data) != "abc" {
		t.Fatalf("Open data = %q, %v", data, err)
	}
}

func TestRouterRejectsUnknownAndInvalid(t *testing.T) {
	if _, err := NewRouter(nil); err == nil {
		t.Fatal("NewRouter(nil) succeeded")
	}
	if _, err := NewRouter(fakeSource{scheme: ""}); err == nil {
		t.Fatal("NewRouter(empty scheme) succeeded")
	}
	if _, err := NewRouter(fakeSource{scheme: "custom"}, fakeSource{scheme: "CUSTOM"}); err == nil {
		t.Fatal("NewRouter(duplicate scheme) succeeded")
	}
	var nilRouter *Router
	if _, _, err := nilRouter.Parse("custom://x"); err == nil {
		t.Fatal("nil Router.Parse succeeded")
	}
	router, err := NewRouter(fakeSource{scheme: "custom"})
	if err != nil {
		t.Fatalf("NewRouter() = %v", err)
	}
	for _, raw := range []string{"no-scheme", "unknown://x", "custom://"} {
		if _, _, err := router.Parse(raw); err == nil {
			t.Fatalf("Parse(%q) succeeded, want error", raw)
		}
	}
	if _, _, err := router.Parse("unknown://x"); !hasCode(err, ErrorUnknownScheme) {
		t.Fatalf("Parse(unknown) error = %v, want unknown_scheme", err)
	}
}

func TestResolvedValidateAndErrors(t *testing.T) {
	good := Resolved{Locator: Locator{Scheme: "custom", Reference: "x"}, ImmutableID: "id", Files: []File{{Path: "a", Size: 1, Digest: "sha256:" + strings.Repeat("a", 64)}}}
	if err := good.Validate(); err != nil {
		t.Fatalf("Validate(good) = %v", err)
	}
	bad := []struct {
		name string
		edit func(*Resolved)
	}{
		{"empty id", func(r *Resolved) { r.ImmutableID = "" }},
		{"empty files", func(r *Resolved) { r.Files = nil }},
		{"empty path", func(r *Resolved) { r.Files[0].Path = "" }},
		{"negative size", func(r *Resolved) { r.Files[0].Size = -1 }},
		{"duplicate path", func(r *Resolved) { r.Files = append(r.Files, r.Files[0]) }},
	}
	for _, test := range bad {
		t.Run(test.name, func(t *testing.T) {
			candidate := good
			candidate.Files = append([]File(nil), good.Files...)
			test.edit(&candidate)
			if err := candidate.Validate(); err == nil {
				t.Fatal("Validate() succeeded, want error")
			}
		})
	}
	err := Errorf(ErrorUnauthorized, "op", "denied")
	if !strings.Contains(err.Error(), "unauthorized") || err.Unwrap() != nil {
		t.Fatalf("Error = %v", err)
	}
	wrapped := &Error{Code: ErrorUnavailable, Err: errors.New("cause")}
	if !strings.Contains(wrapped.Error(), "cause") || wrapped.Unwrap() == nil {
		t.Fatalf("wrapped error = %v", wrapped)
	}
	if (&Error{}).Error() == "" || (*Error)(nil).Error() != "" {
		t.Fatal("empty/nil error string unexpected")
	}
}

func hasCode(err error, code ErrorCode) bool {
	var sourceErr *Error
	return errors.As(err, &sourceErr) && sourceErr.Code == code
}
