// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileInputValidator_ValidatesDraft7SchemaWithDefs(t *testing.T) {
	validator := CompileInputValidator(json.RawMessage(`{
		"type": "object",
		"properties": {"name": {"$ref": "#/$defs/name"}},
		"required": ["name"],
		"additionalProperties": false,
		"$defs": {"name": {"type": "string"}}
	}`))

	if err := validator.Validate(map[string]any{"name": "ok"}); err != nil {
		t.Fatalf("valid arguments: %v", err)
	}
	for _, args := range []map[string]any{
		{},
		{"name": 7},
		{"name": "ok", "extra": true},
	} {
		if err := validator.Validate(args); err == nil {
			t.Errorf("Validate(%v) succeeded, want schema validation error", args)
		}
	}
}

func TestCompileInputValidator_InvalidSchemaReportsErr(t *testing.T) {
	validator := CompileInputValidator(json.RawMessage(`{"type": 7}`))
	if validator.Err() == nil {
		t.Fatal("Err() = nil, want compile error")
	}
	var toolErr *ToolError
	if err := validator.Validate(map[string]any{}); !errors.As(err, &toolErr) || toolErr.Code != "invalid_input_schema" || toolErr.Status != 500 {
		t.Fatalf("Validate error = %v, want invalid_input_schema with status 500", err)
	}
	if CompileInputValidator(json.RawMessage(`{"type": "object"}`)).Err() != nil {
		t.Error("Err() non-nil for a valid schema")
	}
}

func TestCompileInputValidator_ErrorsDoNotLeakWorkingDirectory(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	validator := CompileInputValidator(json.RawMessage(`{"type":"object","required":["a"]}`))
	verr := validator.Validate(map[string]any{})
	if verr == nil {
		t.Fatal("expected validation error")
	}
	if strings.Contains(verr.Error(), cwd) || strings.Contains(verr.Error(), "file://") {
		t.Errorf("validation error leaks the working directory: %v", verr)
	}
}

func TestCompileInputValidator_RefusesExternalRefs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ext.json")
	if err := os.WriteFile(path, []byte(`{"type":"string"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"file://" + filepath.ToSlash(path), "https://example.invalid/ext.json"} {
		schema := `{"type":"object","properties":{"a":{"$ref":"` + ref + `"}}}`
		if CompileInputValidator(json.RawMessage(schema)).Err() == nil {
			t.Errorf("$ref %q compiled; external references must be refused", ref)
		}
	}
}

func TestInputValidator_AdvertisedSchema(t *testing.T) {
	cases := map[string]string{
		`{"type":"object","properties":{}}`: `{"type":"object","properties":{}}`,
		`{"properties":{"a":{}}}`:           `{"properties":{"a":{}},"type":"object"}`,
		``:                                  `{"type":"object"}`,
		`{"type":`:                          `{"type":"object"}`,
		`{"type":"array"}`:                  `{"type":"object"}`,
		`{"type":7}`:                        `{"type":"object"}`,
	}
	for in, want := range cases {
		if got := string(CompileInputValidator(json.RawMessage(in)).AdvertisedSchema()); got != want {
			t.Errorf("AdvertisedSchema(%q) = %s, want %s", in, got, want)
		}
	}
	if AdvertisedOutputSchema(json.RawMessage(`{"type":`)) != nil {
		t.Error("malformed output schema must be dropped")
	}
	if AdvertisedOutputSchema(nil) != nil {
		t.Error("empty output schema must stay nil")
	}
	if got := string(AdvertisedOutputSchema(json.RawMessage(`{"type":"object"}`))); got != `{"type":"object"}` {
		t.Errorf("valid output schema altered: %s", got)
	}
}
