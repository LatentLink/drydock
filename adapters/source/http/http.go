// Package httpsource implements Drydock's optional static HTTPS URL source
// adapter. A locator must carry an explicit expected digest and size in its
// fragment: https://host/path#sha256=<64-hex>&size=<bytes>. It imports only
// the standard library and the registry source-port contract.
package httpsource

import (
	"context"
	"fmt"
	"io"
	"net"
	nethttp "net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/LatentLink/drydock/registry"
)

const (
	defaultResponseHeaderTimeout = 5 * time.Minute
	defaultIdleReadTimeout       = 5 * time.Minute
)

// Config configures the static HTTPS source adapter.
type Config struct {
	Client                *nethttp.Client
	ResponseHeaderTimeout time.Duration
	IdleReadTimeout       time.Duration
}

// Source implements registry.Source for static https:// URLs with explicit
// digest and size.
type Source struct {
	client *nethttp.Client
}

// New constructs the static HTTPS source adapter.
func New(cfg Config) *Source {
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
	return &Source{client: client}
}

// Scheme returns the source scheme.
func (*Source) Scheme() string { return "https" }

type locatorParts struct {
	url      string
	filename string
	digest   string
	size     int64
}

// Parse validates and canonicalizes an https:// URL with #sha256=...&size=...
func (*Source) Parse(raw string) (registry.Locator, error) {
	parsed, err := parseLocator(raw)
	if err != nil {
		return registry.Locator{}, err
	}
	canonical := parsed.url + "#sha256=" + strings.TrimPrefix(parsed.digest, "sha256:") + "&size=" + strconv.FormatInt(parsed.size, 10)
	return registry.Locator{Scheme: "https", Reference: canonical}, nil
}

// Resolve returns the pinned single-file manifest without network access.
func (*Source) Resolve(_ context.Context, locator registry.Locator) (registry.Resolved, error) {
	if locator.Scheme != "https" {
		return registry.Resolved{}, registry.Errorf(registry.ErrorInvalidLocator, "https.resolve", "unexpected scheme %q", locator.Scheme)
	}
	parsed, err := parseLocator(locator.Reference)
	if err != nil {
		return registry.Resolved{}, err
	}
	resolved := registry.Resolved{
		Locator:           registry.Locator{Scheme: "https", Reference: locator.Reference},
		RequestedRevision: "",
		ImmutableID:       parsed.digest,
		Files: []registry.File{{
			Path:   parsed.filename,
			Size:   parsed.size,
			Digest: parsed.digest,
		}},
	}
	if err := resolved.Validate(); err != nil {
		return registry.Resolved{}, err
	}
	return resolved, nil
}

// Open streams the static URL, optionally from an offset using HTTP Range.
func (s *Source) Open(ctx context.Context, resolved registry.Resolved, file registry.File, opts registry.OpenOptions) (io.ReadCloser, error) {
	if opts.Offset < 0 {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "https.open", "offset must be non-negative")
	}
	if resolved.Locator.Scheme != "https" {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "https.open", "invalid resolved source")
	}
	parsed, err := parseLocator(resolved.Locator.Reference)
	if err != nil {
		return nil, err
	}
	if file.Path == "" || file.Path != parsed.filename {
		return nil, registry.NewError(registry.ErrorNotFound, "https.open", "file is not in resolved manifest")
	}
	req, err := nethttp.NewRequestWithContext(ctx, nethttp.MethodGet, parsed.url, nil)
	if err != nil {
		return nil, registry.NewError(registry.ErrorInvalidLocator, "https.open", "invalid URL")
	}
	if opts.Offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", opts.Offset))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, registry.NewError(registry.ErrorUnavailable, "https.open", "file request failed")
	}
	if resp.StatusCode != nethttp.StatusOK && resp.StatusCode != nethttp.StatusPartialContent {
		_ = resp.Body.Close()
		return nil, statusError(resp.StatusCode)
	}
	if opts.Offset > 0 && resp.StatusCode == nethttp.StatusOK {
		if _, err := io.CopyN(io.Discard, resp.Body, opts.Offset); err != nil {
			_ = resp.Body.Close()
			return nil, registry.NewError(registry.ErrorIntegrity, "https.open", "could not skip to requested offset")
		}
	}
	return resp.Body, nil
}

func parseLocator(raw string) (locatorParts, error) {
	parsedURL, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsedURL.Scheme != "https" || parsedURL.Host == "" {
		return locatorParts{}, registry.NewError(registry.ErrorInvalidLocator, "https.parse", "locator must be https://host/path#sha256=<64-hex>&size=<bytes>")
	}
	if parsedURL.User != nil || parsedURL.RawQuery != "" {
		return locatorParts{}, registry.NewError(registry.ErrorInvalidLocator, "https.parse", "static URL must not contain userinfo or query")
	}
	if parsedURL.Fragment == "" {
		return locatorParts{}, registry.NewError(registry.ErrorIntegrity, "https.parse", "static URL requires explicit #sha256=<64-hex>&size=<bytes>")
	}
	values, err := url.ParseQuery(parsedURL.Fragment)
	if err != nil {
		return locatorParts{}, registry.NewError(registry.ErrorInvalidLocator, "https.parse", "invalid URL fragment")
	}
	for key := range values {
		if key != "sha256" && key != "size" {
			return locatorParts{}, registry.Errorf(registry.ErrorInvalidLocator, "https.parse", "unsupported URL fragment key %q", key)
		}
	}
	digestHex := strings.ToLower(strings.TrimSpace(values.Get("sha256")))
	if len(digestHex) != 64 || strings.Trim(digestHex, "0123456789abcdef") != "" || strings.TrimSpace(values.Get("sha256")) != digestHex {
		return locatorParts{}, registry.NewError(registry.ErrorIntegrity, "https.parse", "sha256 fragment must be 64 lowercase hex characters")
	}
	sizeText := strings.TrimSpace(values.Get("size"))
	if sizeText == "" {
		return locatorParts{}, registry.NewError(registry.ErrorIntegrity, "https.parse", "size fragment is required")
	}
	size, err := strconv.ParseInt(sizeText, 10, 64)
	if err != nil || size < 0 {
		return locatorParts{}, registry.NewError(registry.ErrorInvalidLocator, "https.parse", "size fragment must be a non-negative integer")
	}
	cleanPath := path.Clean(parsedURL.Path)
	if cleanPath == "/" || cleanPath == "." || strings.HasSuffix(cleanPath, "/") {
		return locatorParts{}, registry.NewError(registry.ErrorInvalidLocator, "https.parse", "static URL must name a file path")
	}
	parsedURL.Path = cleanPath
	parsedURL.Fragment = ""
	parsedURL.RawFragment = ""
	return locatorParts{
		url:      parsedURL.String(),
		filename: path.Base(cleanPath),
		digest:   "sha256:" + digestHex,
		size:     size,
	}, nil
}

func statusError(code int) error {
	switch code {
	case nethttp.StatusUnauthorized, nethttp.StatusForbidden:
		return registry.NewError(registry.ErrorUnauthorized, "https.open", "source authorization failed")
	case nethttp.StatusNotFound:
		return registry.NewError(registry.ErrorNotFound, "https.open", "source object was not found")
	case nethttp.StatusRequestedRangeNotSatisfiable:
		return registry.NewError(registry.ErrorInvalidLocator, "https.open", "requested offset is not satisfiable")
	}
	if code >= 500 {
		return registry.NewError(registry.ErrorUnavailable, "https.open", "source is unavailable")
	}
	if code < 200 || code >= 300 {
		return registry.Errorf(registry.ErrorUnavailable, "https.open", "source returned status %d", code)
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

func newHTTPClient(headerTimeout, idleTimeout time.Duration) *nethttp.Client {
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	transport := &nethttp.Transport{
		Proxy: nethttp.ProxyFromEnvironment,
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
	return &nethttp.Client{Transport: transport}
}
