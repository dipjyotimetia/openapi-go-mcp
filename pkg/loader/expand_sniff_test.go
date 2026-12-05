// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package loader

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	sniffSpecV3      = "openapi: 3.0.3\ninfo: {title: A, version: '1'}\npaths: {}\n"
	sniffSpecV2      = `{"swagger": "2.0", "info": {"title": "B", "version": "1"}, "paths": {}}`
	sniffCodegenConf = "package: pet\ngenerate:\n  client: true\noutput: pet.gen.go\n"
	sniffFragment    = "components:\n  schemas:\n    Pet: {type: object}\n"
)

func baseNames(refs []SpecRef) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = filepath.Base(r.Path)
	}
	return out
}

func TestExpandSpec_DirectorySkipsNonSpecDocuments(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "api.yaml"), []byte(sniffSpecV3))
	mustWrite(t, filepath.Join(dir, "legacy.json"), []byte(sniffSpecV2))
	mustWrite(t, filepath.Join(dir, "oapi.yaml"), []byte(sniffCodegenConf))
	mustWrite(t, filepath.Join(dir, "common.yaml"), []byte(sniffFragment))
	mustWrite(t, filepath.Join(dir, "list.yaml"), []byte("- a\n- b\n"))
	// Unparseable YAML is kept so the loader reports it.
	mustWrite(t, filepath.Join(dir, "broken.yaml"), []byte("not: a: valid: openapi: spec\n"))

	e, err := ExpandSpec(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(baseNames(e.Refs), ",")
	if got != "api.yaml,broken.yaml,legacy.json" {
		t.Errorf("refs = %s", got)
	}
	if !e.Multi {
		t.Error("a directory input must report Multi")
	}
}

func TestExpandSpec_GlobSkipsNonSpecDocuments(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "api.yaml"), []byte(sniffSpecV3))
	mustWrite(t, filepath.Join(dir, "oapi.yaml"), []byte(sniffCodegenConf))
	e, err := ExpandSpec(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(baseNames(e.Refs), ","); got != "api.yaml" {
		t.Errorf("refs = %s", got)
	}
	if !e.Multi {
		t.Error("a glob input must report Multi even with one match")
	}
}

func TestExpandSpec_OnlyNonSpecDocumentsErrors(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "oapi.yaml"), []byte(sniffCodegenConf))
	_, err := ExpandSpec(dir)
	if err == nil || !strings.Contains(err.Error(), "no OpenAPI/Swagger documents") {
		t.Errorf("directory: unexpected error %v", err)
	}
	_, err = ExpandSpec(filepath.Join(dir, "*.yaml"))
	if err == nil || !strings.Contains(err.Error(), "no OpenAPI/Swagger documents") {
		t.Errorf("glob: unexpected error %v", err)
	}
}

func TestExpandSpec_ExplicitFileIsNotSniffed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "oapi.yaml")
	mustWrite(t, p, []byte(sniffCodegenConf))
	e, err := ExpandSpec(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Refs) != 1 || e.Multi {
		t.Errorf("explicit file: got %+v", e)
	}
}

func TestExpandSpec_LiteralBracketFilename(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "api[v2].yaml")
	mustWrite(t, p, []byte(sniffSpecV3))
	e, err := ExpandSpec(p)
	if err != nil {
		t.Fatalf("literal bracket path: %v", err)
	}
	if len(e.Refs) != 1 || filepath.Base(e.Refs[0].Path) != "api[v2].yaml" {
		t.Errorf("refs = %+v", e.Refs)
	}
	if e.Multi {
		t.Error("an existing literal file must not be treated as a glob")
	}
}

func TestExpandSpec_MultiFlag(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.yaml")
	b := filepath.Join(dir, "b.yaml")
	mustWrite(t, a, []byte(sniffSpecV3))
	mustWrite(t, b, []byte(sniffSpecV3))
	cases := []struct {
		spec  string
		multi bool
	}{
		{a, false},
		{a + ",", false},
		{a + "," + b, true},
		{a + "," + a, true},
		{dir, true},
		{filepath.Join(dir, "a.*"), true},
		{"https://example.com/openapi.yaml", false},
		{"HTTPS://example.com/openapi.yaml", false},
	}
	for _, c := range cases {
		e, err := ExpandSpec(c.spec)
		if err != nil {
			t.Errorf("%s: %v", c.spec, err)
			continue
		}
		if e.Multi != c.multi {
			t.Errorf("ExpandSpec(%q).Multi = %v, want %v", c.spec, e.Multi, c.multi)
		}
	}
}

func TestExpandSpec_UppercaseURLPassthrough(t *testing.T) {
	e, err := ExpandSpec("HTTPS://example.com/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Refs) != 1 || !e.Refs[0].IsURL {
		t.Errorf("refs = %+v", e.Refs)
	}
}
