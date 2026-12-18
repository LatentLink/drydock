// Package registry defines Drydock's source-agnostic model source port,
// canonical locator/result types, typed errors, and explicit scheme routing.
package registry

import (
	"context"
	"fmt"
	"io"
)

// ErrorCode classifies source-layer failures without exposing vendor details.
type ErrorCode string

const (
	ErrorInvalidLocator ErrorCode = "invalid_locator"
	ErrorUnknownScheme  ErrorCode = "unknown_scheme"
	ErrorUnsupported    ErrorCode = "unsupported"
	ErrorUnauthorized   ErrorCode = "unauthorized"
	ErrorNotFound       ErrorCode = "not_found"
	ErrorUnavailable    ErrorCode = "unavailable"
	ErrorIntegrity      ErrorCode = "integrity"
	ErrorRefused        ErrorCode = "refused"
)

// Error is a typed source-port error. Messages must not contain secrets.
type Error struct {
	Code    ErrorCode
	Op      string
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return "source: " + string(e.Code) + ": " + e.Message
	}
	if e.Err != nil {
		return "source: " + string(e.Code) + ": " + e.Err.Error()
	}
	return "source: " + string(e.Code)
}

func (e *Error) Unwrap() error { return e.Err }

// NewError constructs a typed source error.
func NewError(code ErrorCode, op, message string) *Error {
	return &Error{Code: code, Op: op, Message: message}
}

// Errorf constructs a typed source error with a formatted message.
func Errorf(code ErrorCode, op, format string, args ...any) *Error {
	return &Error{Code: code, Op: op, Message: fmt.Sprintf(format, args...)}
}

// Locator is an adapter-normalized source locator.
type Locator struct {
	Scheme    string `json:"scheme"`
	Reference string `json:"reference"`
}

// String returns the canonical locator form.
func (l Locator) String() string {
	if l.Scheme == "" {
		return l.Reference
	}
	return l.Scheme + "://" + l.Reference
}

// File is one file entry in a resolved source manifest.
type File struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Digest    string `json:"digest,omitempty"`
	MediaType string `json:"media_type,omitempty"`
}

// Resolved is an immutable source pin plus its file manifest.
type Resolved struct {
	Locator           Locator `json:"locator"`
	RequestedRevision string  `json:"requested_revision,omitempty"`
	ImmutableID       string  `json:"immutable_id"`
	Files             []File  `json:"files"`
}

// Validate checks basic resolved-manifest invariants.
func (r Resolved) Validate() error {
	if r.ImmutableID == "" {
		return Errorf(ErrorIntegrity, "resolve", "immutable id must not be empty")
	}
	if len(r.Files) == 0 {
		return Errorf(ErrorIntegrity, "resolve", "file manifest must not be empty")
	}
	seen := make(map[string]struct{}, len(r.Files))
	for i, file := range r.Files {
		if file.Path == "" {
			return Errorf(ErrorIntegrity, "resolve", "files[%d].path must not be empty", i)
		}
		if file.Size < 0 {
			return Errorf(ErrorIntegrity, "resolve", "files[%d].size must be non-negative", i)
		}
		if _, ok := seen[file.Path]; ok {
			return Errorf(ErrorIntegrity, "resolve", "duplicate file path %q", file.Path)
		}
		seen[file.Path] = struct{}{}
	}
	return nil
}

// OpenOptions controls an Open/download operation.
type OpenOptions struct {
	Offset int64
}

// SecretResolver resolves a credential reference to a secret value. The
// returned secret must never be logged or included in errors.
type SecretResolver interface {
	Resolve(ctx context.Context, ref string) (string, error)
}

// Source is the driven port implemented by source adapters.
type Source interface {
	Scheme() string
	Parse(raw string) (Locator, error)
	Resolve(ctx context.Context, locator Locator) (Resolved, error)
	Open(ctx context.Context, resolved Resolved, file File, opts OpenOptions) (io.ReadCloser, error)
}
