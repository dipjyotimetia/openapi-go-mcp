// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package loader

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// refReader is the access policy for external $refs. kin-openapi's default
// reader fetches any http(s) URL with http.DefaultClient (no size cap, no
// timeout) and reads any file: URI, which lets a spec fetched from a URL
// pull local files such as file:///etc/passwd into generated code. Every
// loader this package builds installs refReader.read instead.
type refReader struct {
	ctx         context.Context
	client      *http.Client
	maxBodySize int64

	// origin, when non-nil, restricts refs to http(s) URLs with the same
	// scheme and host (including port) as the root spec. file: refs are
	// refused. Set for specs loaded from a URL.
	origin *url.URL
}

// newRefReader returns a reader policy for a root spec loaded from a local
// file (origin == nil) or from a URL (origin != nil).
func newRefReader(ctx context.Context, client *http.Client, maxBodySize int64, origin *url.URL) *refReader {
	if client == nil {
		client = http.DefaultClient
	}
	if maxBodySize <= 0 {
		maxBodySize = DefaultMaxSpecSize
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return &refReader{ctx: ctx, client: client, maxBodySize: maxBodySize, origin: origin}
}

// install wires the policy into l. IsExternalRefsAllowed is still set
// because kin-openapi checks it in a few code paths; with a custom
// ReadFromURIFunc the reader owns the access decision.
func (r *refReader) install(l *openapi3.Loader) {
	l.IsExternalRefsAllowed = true
	l.Context = r.ctx
	l.ReadFromURIFunc = openapi3.URIMapCache(r.read)
	l.JoinFunc = joinRef
}

// joinRef resolves a relative $ref location against its base document.
// kin-openapi decides whether a file: ref is absolute with filepath.IsAbs on
// the URL path, which is false on Windows for "/C:/x/api.yaml"; it would
// then join an absolute file:///C:/... ref onto the base (turning it into
// http://host/C:/... for URL-loaded specs, or a nonsense path for local
// ones). An explicit file: URL with an absolute path is kept as is on every
// OS so refReader.read sees, and applies its policy to, the real target.
func joinRef(base, rel *url.URL) *url.URL {
	if strings.EqualFold(rel.Scheme, "file") && strings.HasPrefix(rel.Path, "/") {
		return rel
	}
	if base == nil {
		return rel
	}
	joined := *base
	joined.Path = path.Join(path.Dir(base.Path), rel.Path)
	return &joined
}

func (r *refReader) read(_ *openapi3.Loader, location *url.URL) ([]byte, error) {
	if location == nil {
		return nil, fmt.Errorf("external $ref: nil location")
	}
	switch strings.ToLower(location.Scheme) {
	case "http", "https":
		if r.origin != nil && !sameOrigin(r.origin, location) {
			return nil, fmt.Errorf("external $ref %q refused: a spec loaded from %s may only reference documents on the same origin", location.Redacted(), originString(r.origin))
		}
		return r.readHTTP(location)
	case "", "file":
		if r.origin != nil {
			return nil, fmt.Errorf("external $ref %q refused: a spec loaded from a URL may not reference local files", location.Redacted())
		}
		return r.readFile(location)
	default:
		return nil, fmt.Errorf("external $ref %q refused: unsupported scheme %q", location.Redacted(), location.Scheme)
	}
}

func (r *refReader) readHTTP(location *url.URL) ([]byte, error) {
	ctx := r.ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultURLLoadTimeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("external $ref %q: %w", location.Redacted(), err)
	}
	req.Header.Set("Accept", "application/json, application/yaml;q=0.9, */*;q=0.5")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch external $ref: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch external $ref %q: HTTP %d", location.Redacted(), resp.StatusCode)
	}
	return readCapped(resp.Body, r.maxBodySize, location.Redacted())
}

func (r *refReader) readFile(location *url.URL) ([]byte, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	p := filePathFromURL(location)
	if p == "" {
		return nil, fmt.Errorf("external $ref %q: empty file path", location.String())
	}
	// The root spec is a local file the user chose; refs it makes to other
	// local files are part of that trusted input.
	f, err := os.Open(p) // #nosec G304 G703
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readCapped(f, r.maxBodySize, p)
}

func readCapped(rd io.Reader, limit int64, name string) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(rd, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", name, limit)
	}
	return raw, nil
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}

func originString(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + u.Host
}

// fileURL converts an absolute filesystem path into a file: URL that
// kin-openapi can resolve relative $refs against. It is portable across
// operating systems: Windows paths are converted to forward slashes and a
// drive-letter path gains a leading slash ("C:\x\api.yaml" becomes
// file:///C:/x/api.yaml). UNC paths ("\\host\share\x") become
// file://host/share/x.
func fileURL(abs string) *url.URL {
	return fileURLFromSlash(filepath.ToSlash(abs))
}

// fileURLFromSlash is the OS-independent part of fileURL, split out so the
// Windows shapes can be unit-tested on any platform.
func fileURLFromSlash(p string) *url.URL {
	if strings.HasPrefix(p, "//") {
		rest := strings.TrimPrefix(p, "//")
		host, tail, _ := strings.Cut(rest, "/")
		return &url.URL{Scheme: "file", Host: host, Path: "/" + tail}
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return &url.URL{Scheme: "file", Path: p}
}

// filePathFromURL is the inverse of fileURL.
func filePathFromURL(u *url.URL) string {
	return filepath.FromSlash(slashPathFromFileURL(u.Host, u.Path, runtime.GOOS == "windows"))
}

// slashPathFromFileURL returns the forward-slash filesystem path for a
// file: URL's host and path components. The drive-letter rewrite only
// applies when windows is true: on POSIX "/C:/x" is a legal path.
func slashPathFromFileURL(host, p string, windows bool) string {
	if host != "" && !strings.EqualFold(host, "localhost") {
		return "//" + host + p
	}
	// "/C:/x" → "C:/x": strip the slash that fileURL added before a drive
	// letter.
	if windows && len(p) >= 3 && p[0] == '/' && p[2] == ':' && isASCIILetter(p[1]) {
		return p[1:]
	}
	return p
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
