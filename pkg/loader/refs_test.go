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
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func specWithSchemaRef(ref string) string {
	return `openapi: 3.0.3
info: {title: T, version: "1"}
paths:
  /x:
    get:
      operationId: getX
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '` + ref + `'
`
}

const fragmentDoc = `components:
  schemas:
    Thing:
      type: object
      properties:
        id: {type: string}
`

func TestLoadFromURL_RefusesFileRefs(t *testing.T) {
	// A secret-looking local file that a malicious remote spec tries to
	// inline. It must never be read.
	secret := filepath.Join(t.TempDir(), "secret.yaml")
	if err := os.WriteFile(secret, []byte(fragmentDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	ref := fileURL(secret).String() + "#/components/schemas/Thing"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(specWithSchemaRef(ref)))
	}))
	defer srv.Close()

	_, err := LoadFromURL(context.Background(), srv.URL+"/spec.yaml")
	if err == nil {
		t.Fatal("expected file: $ref from a URL-loaded spec to be refused")
	}
	if !strings.Contains(err.Error(), "may not reference local files") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestLoadFromURL_RefusesCrossOriginRefs(t *testing.T) {
	var otherHits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		otherHits.Add(1)
		_, _ = w.Write([]byte(fragmentDoc))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(specWithSchemaRef(other.URL + "/frag.yaml#/components/schemas/Thing")))
	}))
	defer srv.Close()

	_, err := LoadFromURL(context.Background(), srv.URL+"/spec.yaml")
	if err == nil || !strings.Contains(err.Error(), "same origin") {
		t.Fatalf("expected cross-origin $ref to be refused, got %v", err)
	}
	if otherHits.Load() != 0 {
		t.Errorf("cross-origin host was contacted %d time(s)", otherHits.Load())
	}
}

func TestLoadFromURL_SameOriginRefsUseConfiguredClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Token") != "shibboleth" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/spec.yaml":
			_, _ = w.Write([]byte(specWithSchemaRef("./frag.yaml#/components/schemas/Thing")))
		case "/api/frag.yaml":
			_, _ = w.Write([]byte(fragmentDoc))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		req.Header.Set("X-Test-Token", "shibboleth")
		return http.DefaultTransport.RoundTrip(req)
	})}

	doc, err := LoadFromURL(context.Background(), srv.URL+"/api/spec.yaml", WithHTTPClient(client))
	if err != nil {
		t.Fatalf("LoadFromURL: %v", err)
	}
	schema := doc.Paths.Find("/x").Get.Responses.Status(200).Value.Content["application/json"].Schema
	if schema.Value == nil || schema.Value.Properties["id"] == nil {
		t.Fatal("same-origin $ref was not resolved")
	}
}

func TestLoadFromURL_RefsHonourSizeCap(t *testing.T) {
	spec := specWithSchemaRef("./frag.yaml#/components/schemas/Thing")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/frag.yaml" {
			_, _ = w.Write([]byte(fragmentDoc + "# " + strings.Repeat("x", 4096) + "\n"))
			return
		}
		_, _ = w.Write([]byte(spec))
	}))
	defer srv.Close()

	_, err := LoadFromURL(context.Background(), srv.URL+"/spec.yaml", WithMaxBodySize(int64(len(spec)+10)))
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected the size cap to apply to $ref fetches, got %v", err)
	}
}

func TestLoad_FileSpecResolvesRelativeFileRefs(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "common"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "common", "frag.yaml"), []byte(fragmentDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(dir, "api.yaml")
	if err := os.WriteFile(specPath, []byte(specWithSchemaRef("./common/frag.yaml#/components/schemas/Thing")), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(context.Background(), specPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	schema := doc.Paths.Find("/x").Get.Responses.Status(200).Value.Content["application/json"].Schema
	if schema.Value == nil || schema.Value.Properties["id"] == nil {
		t.Fatal("relative file $ref was not resolved")
	}
}

func TestLoad_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Load(ctx, filepath.Join("..", "..", "testdata", "petstore-v3.yaml")); err == nil {
		t.Fatal("expected Load to fail on a cancelled context")
	}
}

func TestFileURLFromSlash(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"/home/u/api.yaml", "file:///home/u/api.yaml"},
		{"C:/x/api.yaml", "file:///C:/x/api.yaml"},
		{"//server/share/api.yaml", "file://server/share/api.yaml"},
		{"/dir with space/api.yaml", "file:///dir%20with%20space/api.yaml"},
	}
	for _, c := range cases {
		if got := fileURLFromSlash(c.in).String(); got != c.want {
			t.Errorf("fileURLFromSlash(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSlashPathFromFileURL(t *testing.T) {
	cases := []struct {
		host, path string
		windows    bool
		want       string
	}{
		{"", "/home/u/api.yaml", false, "/home/u/api.yaml"},
		{"", "/C:/x/api.yaml", true, "C:/x/api.yaml"},
		{"", "/C:/x/api.yaml", false, "/C:/x/api.yaml"},
		{"server", "/share/api.yaml", true, "//server/share/api.yaml"},
		{"localhost", "/tmp/api.yaml", false, "/tmp/api.yaml"},
	}
	for _, c := range cases {
		if got := slashPathFromFileURL(c.host, c.path, c.windows); got != c.want {
			t.Errorf("slashPathFromFileURL(%q, %q, %v) = %q, want %q", c.host, c.path, c.windows, got, c.want)
		}
	}
	// Round trip through the URL form for a drive-letter path.
	u := fileURLFromSlash("D:/specs/api.yaml")
	if got := slashPathFromFileURL(u.Host, u.Path, true); got != "D:/specs/api.yaml" {
		t.Errorf("round trip = %q", got)
	}
}

func TestIsHTTPURL_CaseInsensitive(t *testing.T) {
	for _, s := range []string{"http://x", "https://x", "HTTPS://x", "Http://x"} {
		if !isHTTPURL(s) {
			t.Errorf("isHTTPURL(%q) = false", s)
		}
	}
	for _, s := range []string{"ftp://x", "file:///x", "httpx://x", "http:/x", ""} {
		if isHTTPURL(s) {
			t.Errorf("isHTTPURL(%q) = true", s)
		}
	}
}

func TestIsJSONContentType(t *testing.T) {
	cases := map[string]bool{
		"application/json":                true,
		"application/json; charset=utf-8": true,
		"Application/JSON":                true,
		"application/problem+json":        true,
		"application/vnd.api+json; v=2":   true,
		"application/json;":               true,
		"application/xml":                 false,
		"text/plain":                      false,
		"application/jsonp":               false,
		"":                                false,
	}
	for ct, want := range cases {
		if got := IsJSONContentType(ct); got != want {
			t.Errorf("IsJSONContentType(%q) = %v, want %v", ct, got, want)
		}
	}
}

func TestJoinRef_KeepsAbsoluteFileURLsOnEveryOS(t *testing.T) {
	base, _ := url.Parse("http://example.com/specs/api.yaml")
	for _, ref := range []string{"file:///C:/Users/x/secret.yaml", "file:///etc/passwd"} {
		rel, _ := url.Parse(ref)
		if got := joinRef(base, rel); got.String() != ref {
			t.Errorf("joinRef(%q) = %q, want the ref unchanged", ref, got)
		}
	}
	rel, _ := url.Parse("common/schemas.yaml")
	if got, want := joinRef(base, rel).String(), "http://example.com/specs/common/schemas.yaml"; got != want {
		t.Errorf("relative join = %q, want %q", got, want)
	}
}
