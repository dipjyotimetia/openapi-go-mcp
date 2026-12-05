// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// InputValidator validates MCP tool arguments against a generated input
// schema. It compiles the schema once during tool registration so individual
// tool calls only perform validation.
type InputValidator struct {
	schema     *jsonschema.Schema
	err        error
	advertised json.RawMessage
}

// inputSchemaURL is the base URL the input schema is registered under. It is
// an opaque absolute URN so validation errors never embed the server's
// working directory (a relative name would be resolved against the cwd as a
// file:// URL) and relative references cannot address the filesystem.
const inputSchemaURL = "urn:openapi-go-mcp:input-schema"

// fallbackInputSchema is advertised in place of an input schema that cannot
// be compiled or whose root is not an object: MCP requires an object root,
// and the go-sdk panics at registration without one.
var fallbackInputSchema = json.RawMessage(`{"type":"object"}`)

// noExternalLoader refuses every external $ref. Generated input schemas are
// self-contained ($defs only), so a reference that escapes the document is
// a schema error, never a reason to read local files or the network.
type noExternalLoader struct{}

func (noExternalLoader) Load(string) (any, error) {
	return nil, fmt.Errorf("external schema references are not supported")
}

// CompileInputValidator prepares a validator for a generated raw input
// schema. Generated schemas use draft-07 keywords and $defs; the compiler
// resolves local refs into $defs even though the generated dialect otherwise
// follows draft-07 semantics.
// Invalid schemas are retained as validation failures so adapters can return a
// normal IsError tool result instead of failing registration or the transport.
func CompileInputValidator(raw json.RawMessage) *InputValidator {
	v := compileInputValidator(raw)
	v.advertised = advertisedInputSchema(raw, v.err == nil)
	return v
}

func compileInputValidator(raw json.RawMessage) *InputValidator {
	if len(bytes.TrimSpace(raw)) == 0 {
		return &InputValidator{err: fmt.Errorf("input schema is empty")}
	}

	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return &InputValidator{err: fmt.Errorf("parse input schema: %w", err)}
	}

	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft7)
	compiler.UseLoader(noExternalLoader{})
	if err := compiler.AddResource(inputSchemaURL, doc); err != nil {
		return &InputValidator{err: fmt.Errorf("add input schema: %w", err)}
	}
	schema, err := compiler.Compile(inputSchemaURL)
	if err != nil {
		return &InputValidator{err: fmt.Errorf("compile input schema: %w", err)}
	}
	return &InputValidator{schema: schema}
}

// advertisedInputSchema picks the schema an adapter publishes in tools/list.
// A compilable schema with an object root is published verbatim; one that
// omits the root type gets "type":"object" added; anything else (empty,
// malformed, uncompilable, or a non-object root) is replaced by
// {"type":"object"} so every adapter registers the tool and tools/list
// stays serialisable. Calls to such a tool still fail with the validator's
// invalid_input_schema error.
func advertisedInputSchema(raw json.RawMessage, compiled bool) json.RawMessage {
	if !compiled {
		return fallbackInputSchema
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil || root == nil {
		return fallbackInputSchema
	}
	typ, hasType := root["type"]
	switch {
	case typ == "object":
		return raw
	case !hasType:
		root["type"] = "object"
		buf, err := json.Marshal(root)
		if err != nil {
			return fallbackInputSchema
		}
		return buf
	default:
		return fallbackInputSchema
	}
}

// AdvertisedSchema returns the input schema adapters should publish for the
// tool: the original schema when it is usable, otherwise a permissive
// {"type":"object"} placeholder (see CompileInputValidator). A nil validator
// yields the placeholder.
func (v *InputValidator) AdvertisedSchema() json.RawMessage {
	if v == nil || len(v.advertised) == 0 {
		return fallbackInputSchema
	}
	return v.advertised
}

// AdvertisedOutputSchema returns raw when it is a well-formed JSON document
// and nil otherwise. Malformed output schemas would make the go-sdk panic at
// registration and make mark3labs fail to serialise tools/list, so adapters
// drop them consistently instead.
func AdvertisedOutputSchema(raw json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 || !json.Valid(raw) {
		return nil
	}
	return raw
}

// Err reports why the schema could not be compiled, or nil when the
// validator is usable. Callers that register tools at startup can use it to
// fail fast instead of registering a tool whose every call errors.
func (v *InputValidator) Err() error {
	if v == nil {
		return fmt.Errorf("input validator is nil")
	}
	return v.err
}

// Validate reports a ToolError suitable for HandleError when arguments do not
// conform to the generated input schema.
func (v *InputValidator) Validate(arguments map[string]any) error {
	if v == nil || v.err != nil {
		var cause error
		if v != nil {
			cause = v.err
		}
		if cause == nil {
			cause = fmt.Errorf("input validator is nil")
		}
		return &ToolError{
			Status:  500,
			Code:    "invalid_input_schema",
			Message: fmt.Sprintf("unable to validate tool arguments: %v", cause),
			Cause:   cause,
		}
	}
	if err := v.schema.Validate(arguments); err != nil {
		return &ToolError{
			Code:    "invalid_arguments",
			Message: fmt.Sprintf("tool arguments do not match input schema: %v", err),
			Cause:   err,
		}
	}
	return nil
}
