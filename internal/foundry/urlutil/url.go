// Package urlutil provides service-independent HTTP URL construction.
package urlutil

import (
	"errors"
	"net/url"
	"strings"
)

const (
	HTTP  = "http"
	HTTPS = "https"
)

// ParseBase accepts an absolute HTTP(S) base without credentials, query, or fragment.
// It normalizes scheme and host case and removes trailing path separators.
func ParseBase(raw string) (url.URL, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return url.URL{}, errors.New("invalid server URL")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if (u.Scheme != HTTP && u.Scheme != HTTPS) || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return url.URL{}, errors.New("server URL must be HTTP(S) without credentials, query, or fragment")
	}
	u.RawPath = strings.TrimRight(u.EscapedPath(), "/")
	u.Path, _ = url.PathUnescape(u.RawPath)
	return *u, nil
}

// Join appends unescaped path segments, keeping each identifier in one segment.
// The returned URL is independent of base; an empty base produces an absolute path.
func Join(base url.URL, segments ...string) *url.URL {
	escaped := make([]string, len(segments))
	for i, segment := range segments {
		switch segment {
		case ".":
			escaped[i] = "%2E"
		case "..":
			escaped[i] = "%2E%2E"
		default:
			escaped[i] = url.PathEscape(segment)
		}
	}
	if base.Path == "" {
		base.Path = "/"
	}
	return base.JoinPath(escaped...)
}

// WithQuery returns a copy with its query replaced by encoded values.
func WithQuery(target *url.URL, query url.Values) *url.URL {
	result := *target
	result.RawQuery = query.Encode()
	result.ForceQuery = false
	return &result
}

// PathPrefix returns an escaped path ending in a separator for prefix matching.
func PathPrefix(target *url.URL) string { return target.JoinPath("./").EscapedPath() }

// Origin constructs an HTTP(S) origin from a scheme and host, including any port.
func Origin(scheme, host string) *url.URL { return &url.URL{Scheme: scheme, Host: host} }

// AppendPath appends an escaped route and its query without replacing a base prefix.
// The route must have no scheme, authority, or fragment.
func AppendPath(base url.URL, path string) (*url.URL, error) {
	route, err := url.Parse(path)
	if err != nil {
		return nil, err
	}
	if strings.Contains(path, "#") {
		return nil, errors.New("route must be a path without an origin or fragment")
	}
	return AppendRoute(base, route)
}

// AppendRoute appends a route and its query while retaining the base path prefix.
// Neither URL is modified; the route must have no origin or fragment.
func AppendRoute(base url.URL, route *url.URL) (*url.URL, error) {
	if route.IsAbs() || route.Host != "" || route.User != nil || route.Opaque != "" || route.Fragment != "" || route.RawFragment != "" {
		return nil, errors.New("route must be a path without an origin or fragment")
	}
	target := base.JoinPath(route.EscapedPath())
	target.RawQuery = route.RawQuery
	target.ForceQuery = route.ForceQuery
	return target, nil
}
