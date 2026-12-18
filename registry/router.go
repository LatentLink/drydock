package registry

import (
	"context"
	"strings"
)

// Router explicitly dispatches source locators to registered adapters.
// There is no global adapter registry.
type Router struct {
	sources map[string]Source
}

// NewRouter constructs an explicit router from source adapters.
func NewRouter(sources ...Source) (*Router, error) {
	router := &Router{sources: make(map[string]Source, len(sources))}
	for _, source := range sources {
		if source == nil {
			return nil, NewError(ErrorInvalidLocator, "router", "source adapter must not be nil")
		}
		scheme := strings.ToLower(source.Scheme())
		if scheme == "" {
			return nil, NewError(ErrorInvalidLocator, "router", "source adapter scheme must not be empty")
		}
		if _, exists := router.sources[scheme]; exists {
			return nil, Errorf(ErrorInvalidLocator, "router", "duplicate source scheme %q", scheme)
		}
		router.sources[scheme] = source
	}
	return router, nil
}

// Parse selects the adapter for raw's scheme and delegates locator parsing.
func (r *Router) Parse(raw string) (Source, Locator, error) {
	if r == nil {
		return nil, Locator{}, NewError(ErrorInvalidLocator, "parse", "router is nil")
	}
	scheme, ok := splitScheme(raw)
	if !ok {
		return nil, Locator{}, Errorf(ErrorInvalidLocator, "parse", "source locator must include a scheme (for example hf://...)")
	}
	source, ok := r.sources[scheme]
	if !ok {
		return nil, Locator{}, Errorf(ErrorUnknownScheme, "parse", "unknown source scheme %q", scheme)
	}
	locator, err := source.Parse(raw)
	if err != nil {
		return nil, Locator{}, err
	}
	return source, locator, nil
}

// Resolve parses raw and resolves it through the selected adapter.
func (r *Router) Resolve(ctx context.Context, raw string) (Source, Resolved, error) {
	source, locator, err := r.Parse(raw)
	if err != nil {
		return nil, Resolved{}, err
	}
	resolved, err := source.Resolve(ctx, locator)
	if err != nil {
		return nil, Resolved{}, err
	}
	if err := resolved.Validate(); err != nil {
		return nil, Resolved{}, err
	}
	return source, resolved, nil
}

func splitScheme(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	index := strings.Index(trimmed, "://")
	if index <= 0 {
		return "", false
	}
	return strings.ToLower(trimmed[:index]), true
}
