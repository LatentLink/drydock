// Package hf implements the Hugging Face (and HF-compatible Hub) source
// adapter for Drydock's registry port. It is the only Hugging Face-aware
// package; core packages never import it. It imports only the standard library
// and the registry port.
package hf

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/LatentLink/drydock/registry"
)

const (
	defaultEndpoint              = "https://huggingface.co"
	defaultResponseHeaderTimeout = 2 * time.Minute
	defaultIdleReadTimeout       = 2 * time.Minute
)

// Config configures the Hugging Face source adapter.
type Config struct {
	Endpoint              string
	TokenRef              string
	Secrets               registry.SecretResolver
	Client                *http.Client
	AllowInsecureHTTP     bool
	ResponseHeaderTimeout time.Duration
	IdleReadTimeout       time.Duration
}

// Source implements registry.Source for hf:// locators.
type Source struct {
	endpoint string
	tokenRef string
	secrets  registry.SecretResolver
	client   *http.Client
}

// New constructs a Hugging Face source adapter. HTTPS endpoints are required
// unless AllowInsecureHTTP is explicitly set (for local testing only).
func New(cfg Config) (*Source, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "hf.configure", "endpoint must be an https URL (or explicit http opt-in)")
	}
	if parsed.Scheme == "http" && !cfg.AllowInsecureHTTP {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "hf.configure", "insecure http endpoint requires explicit opt-in")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "hf.configure", "endpoint must not contain userinfo/query/fragment")
	}
	client := cfg.Client
	if client == nil {
		headerTimeout := cfg.ResponseHeaderTimeout
		if headerTimeout <= 0 {
			headerTimeout = defaultResponseHeaderTimeout
		}
		idleTimeout := cfg.IdleReadTimeout
		if idleTimeout <= 0 {
			idleTimeout = defaultIdleReadTimeout
		}
		client = newHTTPClient(headerTimeout, idleTimeout)
	}
	return &Source{
		endpoint: endpoint,
		tokenRef: cfg.TokenRef,
		secrets:  cfg.Secrets,
		client:   client,
	}, nil
}

// Scheme returns the source scheme.
func (*Source) Scheme() string { return "hf" }

// Parse validates and normalizes an hf://org/repo@revision locator.
func (*Source) Parse(raw string) (registry.Locator, error) {
	trimmed := strings.TrimSpace(raw)
	const prefix = "hf://"
	if !strings.HasPrefix(strings.ToLower(trimmed), prefix) {
		return registry.Locator{}, registry.NewError(registry.ErrorInvalidLocator, "hf.parse", "locator must start with hf://")
	}
	reference := trimmed[len(prefix):]
	var org, repo, revision string
	if err := parseReference(reference, &org, &repo, &revision); err != nil {
		return registry.Locator{}, err
	}
	return registry.Locator{Scheme: "hf", Reference: org + "/" + repo + "@" + revision}, nil
}

// Resolve resolves a pinned HF revision/tag/short SHA to an immutable commit
// and returns the repository file manifest.
func (s *Source) Resolve(ctx context.Context, locator registry.Locator) (registry.Resolved, error) {
	if locator.Scheme != "hf" {
		return registry.Resolved{}, registry.Errorf(registry.ErrorInvalidLocator, "hf.resolve", "unexpected scheme %q", locator.Scheme)
	}
	var org, repo, revision string
	if err := parseReference(locator.Reference, &org, &repo, &revision); err != nil {
		return registry.Resolved{}, err
	}
	token, err := s.credential(ctx)
	if err != nil {
		return registry.Resolved{}, err
	}
	apiURL := s.endpoint + "/api/models/" + url.PathEscape(org) + "/" + url.PathEscape(repo) + "/revision/" + url.PathEscape(revision)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return registry.Resolved{}, registry.NewError(registry.ErrorInvalidLocator, "hf.resolve", "invalid revision URL")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return registry.Resolved{}, registry.NewError(registry.ErrorUnavailable, "hf.resolve", "hub request failed")
	}
	defer resp.Body.Close()
	if err := statusError(resp.StatusCode, "hf.resolve"); err != nil {
		return registry.Resolved{}, err
	}
	var payload revisionResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&payload); err != nil {
		return registry.Resolved{}, registry.NewError(registry.ErrorIntegrity, "hf.resolve", "invalid hub revision response")
	}
	commit := strings.ToLower(strings.TrimSpace(payload.SHA))
	if !isCommitSHA(commit) {
		return registry.Resolved{}, registry.NewError(registry.ErrorIntegrity, "hf.resolve", "hub response did not include an immutable 40-hex commit")
	}
	files := make([]registry.File, 0, len(payload.Siblings))
	seen := make(map[string]struct{}, len(payload.Siblings))
	for _, sibling := range payload.Siblings {
		path := strings.TrimSpace(sibling.RFilename)
		if path == "" {
			return registry.Resolved{}, registry.NewError(registry.ErrorIntegrity, "hf.resolve", "hub response contains an empty file path")
		}
		if _, exists := seen[path]; exists {
			return registry.Resolved{}, registry.Errorf(registry.ErrorIntegrity, "hf.resolve", "hub response contains duplicate file path %q", path)
		}
		seen[path] = struct{}{}
		file := registry.File{Path: path, Size: sibling.Size}
		if sibling.LFS != nil {
			file.Size = sibling.LFS.Size
			digest, digestErr := normalizeDigest(sibling.LFS.OID)
			if digestErr != nil {
				return registry.Resolved{}, digestErr
			}
			file.Digest = digest
		}
		if file.Size < 0 {
			file.Size = 0
		}
		files = append(files, file)
	}
	slices.SortFunc(files, func(a, b registry.File) int { return cmp.Compare(a.Path, b.Path) })
	resolved := registry.Resolved{
		Locator:           registry.Locator{Scheme: "hf", Reference: org + "/" + repo + "@" + commit},
		RequestedRevision: revision,
		ImmutableID:       commit,
		Files:             files,
	}
	if err := resolved.Validate(); err != nil {
		return registry.Resolved{}, err
	}
	return resolved, nil
}

// Open opens a file at the pinned resolved commit, optionally starting at an
// offset for resumable downloads.
func (s *Source) Open(ctx context.Context, resolved registry.Resolved, file registry.File, opts registry.OpenOptions) (io.ReadCloser, error) {
	if opts.Offset < 0 {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "hf.open", "offset must be non-negative")
	}
	if resolved.Locator.Scheme != "hf" || !isCommitSHA(resolved.ImmutableID) {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "hf.open", "invalid resolved source")
	}
	var org, repo, _ string
	if err := parseReference(resolved.Locator.Reference, &org, &repo, new(string)); err != nil {
		return nil, err
	}
	known := false
	for _, candidate := range resolved.Files {
		if candidate.Path == file.Path {
			known = true
			break
		}
	}
	if !known || strings.TrimSpace(file.Path) == "" {
		return nil, registry.NewError(registry.ErrorNotFound, "hf.open", "file is not in resolved manifest")
	}
	token, err := s.credential(ctx)
	if err != nil {
		return nil, err
	}
	fileURL := s.endpoint + "/" + url.PathEscape(org) + "/" + url.PathEscape(repo) + "/resolve/" + url.PathEscape(resolved.ImmutableID) + "/" + escapePath(file.Path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "hf.open", "invalid file URL")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if opts.Offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", opts.Offset))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, registry.NewError(registry.ErrorUnavailable, "hf.open", "file request failed")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		_ = resp.Body.Close()
		return nil, statusError(resp.StatusCode, "hf.open")
	}
	if opts.Offset > 0 && resp.StatusCode == http.StatusOK {
		if _, err := io.CopyN(io.Discard, resp.Body, opts.Offset); err != nil {
			_ = resp.Body.Close()
			return nil, registry.NewError(registry.ErrorIntegrity, "hf.open", "could not skip to requested offset")
		}
	}
	return resp.Body, nil
}

func (s *Source) credential(ctx context.Context) (string, error) {
	if s.tokenRef == "" {
		return "", nil
	}
	if s.secrets == nil {
		return "", registry.NewError(registry.ErrorUnauthorized, "hf.credential", "credential resolver is unavailable")
	}
	secret, err := s.secrets.Resolve(ctx, s.tokenRef)
	if err != nil {
		return "", registry.NewError(registry.ErrorUnauthorized, "hf.credential", "credential resolution failed")
	}
	return secret, nil
}

func parseReference(reference string, org, repo, revision *string) error {
	at := strings.LastIndex(reference, "@")
	if at <= 0 || at == len(reference)-1 {
		return registry.NewError(registry.ErrorInvalidLocator, "hf.parse", "locator must be hf://<org>/<repo>@<pinned-revision>")
	}
	repoPart := reference[:at]
	rev := reference[at+1:]
	parts := strings.Split(repoPart, "/")
	if len(parts) != 2 || invalidSegment(parts[0]) || invalidSegment(parts[1]) {
		return registry.NewError(registry.ErrorInvalidLocator, "hf.parse", "locator must be hf://<org>/<repo>@<pinned-revision>")
	}
	switch strings.ToLower(rev) {
	case "main", "master", "head", "latest", "default":
		return registry.NewError(registry.ErrorRefused, "hf.parse", "floating/unversioned revision is refused; pin a revision")
	}
	if strings.ContainsAny(rev, " \t\r\n/\\") {
		return registry.NewError(registry.ErrorInvalidLocator, "hf.parse", "revision contains invalid characters")
	}
	*org, *repo, *revision = parts[0], parts[1], rev
	return nil
}

func invalidSegment(segment string) bool {
	return segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, " \t\r\n\\")
}

func normalizeDigest(oid string) (string, error) {
	value := strings.TrimSpace(strings.ToLower(oid))
	if value == "" {
		return "", nil
	}
	value = strings.TrimPrefix(value, "sha256:")
	if len(value) != 64 || strings.Trim(value, "0123456789abcdef") != "" {
		return "", registry.NewError(registry.ErrorIntegrity, "hf.resolve", "invalid sha256 digest in hub response")
	}
	return "sha256:" + value, nil
}

func isCommitSHA(value string) bool {
	return len(value) == 40 && strings.Trim(value, "0123456789abcdef") == ""
}

func escapePath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func statusError(code int, op string) error {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return registry.NewError(registry.ErrorUnauthorized, op, "source authorization failed")
	case http.StatusNotFound:
		return registry.NewError(registry.ErrorNotFound, op, "source object was not found")
	case http.StatusRequestedRangeNotSatisfiable:
		return registry.NewError(registry.ErrorInvalidLocator, op, "requested offset is not satisfiable")
	}
	if code >= 500 {
		return registry.NewError(registry.ErrorUnavailable, op, "source is unavailable")
	}
	if code < 200 || code >= 300 {
		return registry.Errorf(registry.ErrorUnavailable, op, "source returned status %d", code)
	}
	return nil
}

type idleTimeoutConn struct {
	net.Conn
	timeout time.Duration
}

func (c *idleTimeoutConn) Read(data []byte) (int, error) {
	if c.timeout > 0 {
		if err := c.SetReadDeadline(time.Now().Add(c.timeout)); err != nil {
			return 0, err
		}
	}
	return c.Conn.Read(data)
}

func (c *idleTimeoutConn) Write(data []byte) (int, error) {
	if c.timeout > 0 {
		if err := c.SetWriteDeadline(time.Now().Add(c.timeout)); err != nil {
			return 0, err
		}
	}
	return c.Conn.Write(data)
}

func newHTTPClient(headerTimeout, idleTimeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if idleTimeout > 0 {
				return &idleTimeoutConn{Conn: conn, timeout: idleTimeout}, nil
			}
			return conn, nil
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: headerTimeout,
	}
	return &http.Client{Transport: transport}
}

type revisionResponse struct {
	SHA      string `json:"sha"`
	Siblings []struct {
		RFilename string `json:"rfilename"`
		Size      int64  `json:"size"`
		LFS       *struct {
			OID  string `json:"oid"`
			Size int64  `json:"size"`
		} `json:"lfs"`
	} `json:"siblings"`
}
