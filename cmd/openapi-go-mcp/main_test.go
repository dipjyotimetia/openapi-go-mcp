// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const petstoreV3 = "../../testdata/petstore-v3.yaml"

const tinySpec = `openapi: 3.0.3
info: {title: Tiny, version: "1"}
paths:
  /thing:
    get:
      operationId: getThing
      responses:
        '200':
          description: ok
`

func runArgs(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runArgsCtx(t, context.Background(), args...)
}

func runArgsCtx(t *testing.T, ctx context.Context, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code = run(ctx, args, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRun_HelpExitsZero(t *testing.T) {
	for _, arg := range []string{"-h", "-help", "--help"} {
		code, _, stderr := runArgs(t, arg)
		if code != exitOK {
			t.Errorf("%s: exit %d, want %d", arg, code, exitOK)
		}
		if !strings.Contains(stderr, "-spec") {
			t.Errorf("%s: usage not printed; stderr=%s", arg, stderr)
		}
	}
}

func TestRun_FlagErrorsExitUsage(t *testing.T) {
	cases := [][]string{
		{"-no-such-flag"},
		{"-force=maybe", "-spec", petstoreV3},
		{"-spec"}, // missing value
	}
	for _, args := range cases {
		code, _, stderr := runArgs(t, args...)
		if code != exitUsage {
			t.Errorf("%v: exit %d, want %d (exitUsage); stderr=%s", args, code, exitUsage, stderr)
		}
	}
}

func TestRun_MissingSpecExitUsage(t *testing.T) {
	code, _, stderr := runArgs(t, "-list")
	if code != exitUsage || !strings.Contains(stderr, "-spec flag is required") {
		t.Errorf("exit %d, stderr=%s", code, stderr)
	}
}

func TestRun_PositionalArgsRejected(t *testing.T) {
	// What an unquoted `-spec apis/*.yaml` turns into after shell expansion.
	code, _, stderr := runArgs(t, "-spec", "apis/a.yaml", "apis/b.yaml", "-list")
	if code != exitUsage {
		t.Fatalf("exit %d, want %d; stderr=%s", code, exitUsage, stderr)
	}
	for _, want := range []string{"apis/b.yaml", "Quote glob patterns", "comma-separated"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
}

func TestRun_Version(t *testing.T) {
	code, stdout, _ := runArgs(t, "-version")
	if code != exitOK || !strings.HasPrefix(stdout, "openapi-go-mcp ") {
		t.Errorf("exit %d, stdout=%q", code, stdout)
	}
}

func TestRun_InvalidModeExitUsage(t *testing.T) {
	code, _, _ := runArgs(t, "-spec", petstoreV3, "-mode", "bogus")
	if code != exitUsage {
		t.Errorf("exit %d, want %d", code, exitUsage)
	}
}

func TestRun_MissingSpecFileExitBadInput(t *testing.T) {
	code, _, _ := runArgs(t, "-spec", filepath.Join(t.TempDir(), "nope.yaml"), "-list")
	if code != exitBadInput {
		t.Errorf("exit %d, want %d", code, exitBadInput)
	}
}

func TestRun_ListSingleSpec(t *testing.T) {
	code, stdout, stderr := runArgs(t, "-spec", petstoreV3, "-list")
	if code != exitOK {
		t.Fatalf("exit %d; stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "findPets") || strings.Contains(stdout, "===") {
		t.Errorf("unexpected -list output:\n%s", stdout)
	}
}

func TestRun_DigitLeadingFilenameSingleSpec(t *testing.T) {
	spec := filepath.Join(t.TempDir(), "123-api.yaml")
	writeFile(t, spec, tinySpec)
	out := t.TempDir()
	code, _, stderr := runArgs(t, "-spec", spec, "-out", out, "-package", "apimcp", "-client-import", "example.com/api")
	if code != exitOK {
		t.Fatalf("exit %d; stderr=%s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "apimcp.mcp.go")); err != nil {
		t.Errorf("expected single-spec output: %v", err)
	}
}

func TestRun_DirectoryWithOneSpecUsesBatchLayout(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "billing.yaml"), tinySpec)
	// A sibling oapi-codegen config must be ignored by the walk.
	writeFile(t, filepath.Join(dir, "oapi.yaml"), "package: billing\noutput: billing.gen.go\n")
	out := t.TempDir()
	code, _, stderr := runArgs(t, "-spec", dir, "-out", out, "-client-import", "example.com/gen")
	if code != exitOK {
		t.Fatalf("exit %d; stderr=%s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "billingmcp", "billingmcp.mcp.go")); err != nil {
		t.Errorf("a directory input must use the batch layout even with one spec: %v", err)
	}
}

func TestRun_DirectoryRejectsPackageEvenWithOneSpec(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "billing.yaml"), tinySpec)
	code, _, _ := runArgs(t, "-spec", dir, "-package", "x", "-client-import", "example.com/gen")
	if code != exitUsage {
		t.Errorf("exit %d, want %d", code, exitUsage)
	}
}

func TestRun_EmitV3HonoursForce(t *testing.T) {
	out := filepath.Join(t.TempDir(), "nested", "dir", "petstore-v3.yaml")

	code, _, stderr := runArgs(t, "-spec", petstoreV3, "-emit-v3", out)
	if code != exitOK {
		t.Fatalf("first emit: exit %d; stderr=%s", code, stderr)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("emit-v3 must create parent directories: %v", err)
	}

	if err := os.WriteFile(out, []byte("sentinel"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runArgs(t, "-spec", petstoreV3, "-emit-v3", out)
	if code != exitGenerate || !strings.Contains(stderr, "-force") {
		t.Fatalf("second emit without -force: exit %d; stderr=%s", code, stderr)
	}
	if got, _ := os.ReadFile(out); string(got) != "sentinel" {
		t.Fatal("existing file was overwritten without -force")
	}

	code, _, stderr = runArgs(t, "-force", "-spec", petstoreV3, "-emit-v3", out)
	if code != exitOK {
		t.Fatalf("emit with -force: exit %d; stderr=%s", code, stderr)
	}
	if got, _ := os.ReadFile(out); string(got) == "sentinel" {
		t.Fatal("-force did not overwrite the file")
	}
}

func TestRun_CancelledContextStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, _, stderr := runArgsCtx(t, ctx, "-spec", petstoreV3, "-list")
	if code != exitGenerate || !strings.Contains(stderr, "interrupted") {
		t.Errorf("exit %d, stderr=%s", code, stderr)
	}
}

func TestDisplayPath(t *testing.T) {
	cwd := filepath.FromSlash("/work/repo")
	cases := map[string]string{
		filepath.FromSlash("/work/repo/apis/a.yaml"): filepath.FromSlash("apis/a.yaml"),
		filepath.FromSlash("/elsewhere/a.yaml"):      filepath.FromSlash("/elsewhere/a.yaml"),
		"https://example.com/spec.yaml":              "https://example.com/spec.yaml",
	}
	for in, want := range cases {
		if !filepath.IsAbs(in) && !strings.HasPrefix(in, "https://") {
			continue // drive-letter-less absolute paths are not absolute on Windows
		}
		if got := displayPath(in, cwd); got != want {
			t.Errorf("displayPath(%q) = %q, want %q", in, got, want)
		}
	}
}
