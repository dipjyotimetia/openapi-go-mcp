// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package generator

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/dipjyotimetia/openapi-go-mcp/pkg/loader"
)

// collectOps runs CollectOperations over an inline spec and indexes the
// result by tool name.
func collectOps(t *testing.T, doc *openapi3.T, openAI bool) map[string]Operation {
	t.Helper()
	ops, _, err := CollectOperations(doc, Options{OpenAICompat: openAI, Warnings: io.Discard})
	if err != nil {
		t.Fatalf("CollectOperations: %v", err)
	}
	out := make(map[string]Operation, len(ops))
	for _, op := range ops {
		out[op.ToolName] = op
	}
	return out
}

// compileJSONSchema compiles a generated schema with a 2020-12 validator.
func compileJSONSchema(t *testing.T, raw string) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("unmarshal schema: %v\n%s", err, raw)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("mem://schema.json", doc); err != nil {
		t.Fatalf("add schema: %v", err)
	}
	sch, err := c.Compile("mem://schema.json")
	if err != nil {
		t.Fatalf("compile schema: %v\n%s", err, raw)
	}
	return sch
}

func schemaAccepts(t *testing.T, sch *jsonschema.Schema, instance string) bool {
	t.Helper()
	v, err := jsonschema.UnmarshalJSON(strings.NewReader(instance))
	if err != nil {
		t.Fatalf("unmarshal instance %s: %v", instance, err)
	}
	return sch.Validate(v) == nil
}

func decodeSchema(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("decode schema: %v\n%s", err, raw)
	}
	return m
}

const nullableSpec = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    post:
      operationId: createPet
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Pet'}
      responses:
        "204": {description: ok}
components:
  schemas:
    Owner:
      type: object
      required: [name]
      properties:
        name: {type: string}
    Pet:
      type: object
      properties:
        owner:
          nullable: true
          allOf: [{$ref: '#/components/schemas/Owner'}]
        status:
          nullable: true
          enum: [a, b]
        typedOwner:
          type: object
          nullable: true
          allOf: [{$ref: '#/components/schemas/Owner'}]
`

// Regression: `nullable: true` without `type` used to become
// {"type":"null", ...}, which accepts only null.
func TestNullableWithoutType_AcceptsValueAndNull(t *testing.T) {
	doc := parseSchemas(t, nullableSpec)
	for _, openAI := range []bool{false, true} {
		op := collectOps(t, doc, openAI)["createPet"]
		sch := compileJSONSchema(t, op.InputSchemaJSON)
		for _, body := range []string{
			`{"owner": null, "status": null, "typedOwner": null}`,
			`{"owner": {"name": "x"}, "status": "a", "typedOwner": {"name": "y"}}`,
		} {
			if !schemaAccepts(t, sch, `{"body": `+body+`}`) {
				t.Errorf("openai=%v: body %s rejected by\n%s", openAI, body, op.InputSchemaJSON)
			}
		}
		for _, body := range []string{
			`{"owner": {}, "status": null, "typedOwner": null}`,
			`{"owner": null, "status": "c", "typedOwner": null}`,
		} {
			if openAI {
				// The strict dialect pads optional fields; only the enum
				// check is meaningful there.
				if !strings.Contains(body, `"c"`) {
					continue
				}
			}
			if schemaAccepts(t, sch, `{"body": `+body+`}`) {
				t.Errorf("openai=%v: invalid body %s accepted by\n%s", openAI, body, op.InputSchemaJSON)
			}
		}
		if strings.Contains(op.InputSchemaJSON, `"type": "null",`) {
			t.Errorf("openai=%v: schema still carries a bare type null:\n%s", openAI, op.InputSchemaJSON)
		}
	}
}

// Regression: strict mode marked type-less optional fields required without
// making them nullable.
func TestMakeSchemaNullable_Untyped(t *testing.T) {
	cases := []struct {
		in, want map[string]any
	}{
		{map[string]any{"enum": []any{"a"}}, map[string]any{"enum": []any{"a", nil}}},
		{map[string]any{"const": "x"}, map[string]any{"enum": []any{"x", nil}}},
		{map[string]any{"type": "string"}, map[string]any{"type": []any{"string", "null"}}},
		{map[string]any{"description": "d"}, map[string]any{"description": "d"}},
		{
			map[string]any{"minLength": 3, "description": "d"},
			map[string]any{"description": "d", "anyOf": []any{map[string]any{"minLength": 3}, map[string]any{"type": "null"}}},
		},
	}
	for _, tc := range cases {
		if got := makeSchemaNullable(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("makeSchemaNullable(%v) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

func writeSpecFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Regression: $defs were keyed by the last $ref segment, so a local and an
// external "Error" collided (and which one won depended on map order), and
// sub-path refs produced keys containing "/".
func TestDefs_DistinctSchemasWithSameNameAndSubPathRefs(t *testing.T) {
	dir := writeSpecFiles(t, map[string]string{
		"common.yaml": `components:
  schemas:
    Error:
      type: object
      properties:
        detail: {type: string}
`,
		"spec.yaml": `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /errs:
    post:
      operationId: errs
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                a: {$ref: '#/components/schemas/Error'}
                b: {$ref: './common.yaml#/components/schemas/Error'}
                c: {$ref: '#/components/schemas/Pet/properties/owner'}
      responses:
        "204": {description: ok}
components:
  schemas:
    Error:
      type: object
      properties:
        code: {type: integer}
    Pet:
      type: object
      properties:
        owner: {type: object, properties: {name: {type: string}}}
`,
	})
	doc, err := loader.Load(context.Background(), filepath.Join(dir, "spec.yaml"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	first := collectOps(t, doc, false)["errs"].InputSchemaJSON
	for i := 0; i < 20; i++ {
		if got := collectOps(t, doc, false)["errs"].InputSchemaJSON; got != first {
			t.Fatalf("non-deterministic input schema on run %d:\n%s\nvs\n%s", i, got, first)
		}
	}
	schema := decodeSchema(t, first)
	defs := schema["$defs"].(map[string]any)
	props := schema["properties"].(map[string]any)["body"].(map[string]any)["properties"].(map[string]any)
	refOf := func(name string) string { return props[name].(map[string]any)["$ref"].(string) }
	if refOf("a") != "#/$defs/Error" || refOf("b") != "#/$defs/Error_2" {
		t.Fatalf("refs a=%s b=%s, want Error / Error_2", refOf("a"), refOf("b"))
	}
	if _, ok := defs["Error"].(map[string]any)["properties"].(map[string]any)["code"]; !ok {
		t.Errorf("Error def is not the local schema: %v", defs["Error"])
	}
	if _, ok := defs["Error_2"].(map[string]any)["properties"].(map[string]any)["detail"]; !ok {
		t.Errorf("Error_2 def is not the external schema: %v", defs["Error_2"])
	}
	if refOf("c") != "#/$defs/Pet_properties_owner" {
		t.Errorf("sub-path ref = %s", refOf("c"))
	}
	for name := range defs {
		if strings.ContainsAny(name, "/~") {
			t.Errorf("unsafe $defs key %q", name)
		}
	}
	compileJSONSchema(t, first)
}

func TestDefRef_EscapesJSONPointer(t *testing.T) {
	ref := defRef("a/b~c")["$ref"]
	if ref != "#/$defs/a~1b~0c" {
		t.Fatalf("defRef = %v", ref)
	}
	if name, ok := defRefTarget(ref); !ok || name != "a/b~c" {
		t.Fatalf("defRefTarget = %q, %v", name, ok)
	}
	if got := refName("node.yaml"); got != "node" {
		t.Errorf("refName(node.yaml) = %q", got)
	}
}

// Regression: anonymous recursive schemas (no $ref name, no component
// name) overflowed the stack in the default dialect.
func TestConvert_AnonymousRecursiveSchema(t *testing.T) {
	node := &openapi3.Schema{Type: &openapi3.Types{"object"}, Title: "Node", Properties: openapi3.Schemas{}}
	node.Properties["children"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:  &openapi3.Types{"array"},
		Items: &openapi3.SchemaRef{Value: node},
	}}
	for _, openAI := range []bool{false, true} {
		c := NewSchemaConverter(openAI)
		got := c.Convert(&openapi3.SchemaRef{Value: node})
		if openAI {
			continue // truncation behaviour is covered elsewhere; no panic is the point
		}
		if got["$ref"] != "#/$defs/Node" {
			t.Fatalf("root = %v, want $ref to Node", got)
		}
		def := c.Defs()["Node"].(map[string]any)
		items := def["properties"].(map[string]any)["children"].(map[string]any)["items"].(map[string]any)
		if items["$ref"] != "#/$defs/Node" {
			t.Errorf("recursive items = %v", items)
		}
		raw, _ := json.Marshal(map[string]any{"$ref": got["$ref"], "$defs": c.Defs()})
		sch := compileJSONSchema(t, string(raw))
		if !schemaAccepts(t, sch, `{"children": [{"children": []}]}`) || schemaAccepts(t, sch, `{"children": [1]}`) {
			t.Errorf("recursive schema validates incorrectly: %s", raw)
		}
	}
}

// Regression: the strict-mode walk treated a property named "properties"
// as the keyword, and descended into default/enum values.
func TestEnforceOpenAIStrictObjects_PropertyNamedProperties(t *testing.T) {
	doc := parseSchemas(t, `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /features:
    post:
      operationId: createFeature
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                type: {type: string}
                properties:
                  type: object
                  properties:
                    name: {type: string}
                  default: {properties: {a: 1}}
      responses:
        "204": {description: ok}
`)
	op := collectOps(t, doc, true)["createFeature"]
	schema := decodeSchema(t, op.InputSchemaJSON)
	body := schema["properties"].(map[string]any)["body"].(map[string]any)
	props := body["properties"].(map[string]any)
	if len(props) != 2 || props["type"] == nil || props["properties"] == nil {
		t.Fatalf("body properties = %v", props)
	}
	inner := props["properties"].(map[string]any)
	innerProps := inner["properties"].(map[string]any)
	if len(innerProps) != 1 || innerProps["name"] == nil {
		t.Errorf("GeoJSON-style properties map polluted: %v", innerProps)
	}
	if !reflect.DeepEqual(inner["default"], map[string]any{"properties": map[string]any{"a": float64(1)}}) {
		t.Errorf("default value rewritten: %v", inner["default"])
	}
	compileJSONSchema(t, op.InputSchemaJSON)
}

// The OpenAI dialect closes free-form maps (additionalProperties true or a
// schema) and says so in the description.
func TestOpenAICompat_ClosesFreeFormMaps(t *testing.T) {
	doc := parseSchemas(t, `openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Tags:
      type: object
      additionalProperties: {type: string}
    Open:
      type: object
      additionalProperties: true
`)
	for _, name := range []string{"Tags", "Open"} {
		got := NewSchemaConverter(true).Convert(doc.Components.Schemas[name])
		if got["additionalProperties"] != false {
			t.Errorf("%s: additionalProperties = %v, want false", name, got["additionalProperties"])
		}
		if desc, _ := got["description"].(string); !strings.Contains(desc, "Free-form map") {
			t.Errorf("%s: description = %q", name, desc)
		}
	}
}

const openAPI31Spec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /things:
    post:
      operationId: createThing
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                kind: {const: cat, examples: [cat, dog]}
                tuple:
                  type: array
                  prefixItems: [{type: string}, {type: integer}]
                labels:
                  type: object
                  patternProperties:
                    "^x-": {type: string}
                shape:
                  type: object
                  properties: {k: {type: string}}
                  if: {properties: {k: {const: a}}}
                  then: {required: [k]}
                data: {type: string, contentEncoding: base64, contentMediaType: image/png}
      responses:
        "204": {description: ok}
`

// Regression: OpenAPI 3.1 keywords (const, examples, prefixItems,
// patternProperties, if/then/else, contentEncoding/contentMediaType) were
// silently dropped.
func TestOpenAPI31Keywords(t *testing.T) {
	doc := parseSchemas(t, openAPI31Spec)
	op := collectOps(t, doc, false)["createThing"]
	props := decodeSchema(t, op.InputSchemaJSON)["properties"].(map[string]any)["body"].(map[string]any)["properties"].(map[string]any)
	kind := props["kind"].(map[string]any)
	if kind["const"] != "cat" || !reflect.DeepEqual(kind["examples"], []any{"cat", "dog"}) {
		t.Errorf("kind = %v", kind)
	}
	if props["tuple"].(map[string]any)["prefixItems"] == nil {
		t.Errorf("prefixItems dropped: %v", props["tuple"])
	}
	if props["labels"].(map[string]any)["patternProperties"] == nil {
		t.Errorf("patternProperties dropped: %v", props["labels"])
	}
	shape := props["shape"].(map[string]any)
	if shape["if"] == nil || shape["then"] == nil {
		t.Errorf("if/then dropped: %v", shape)
	}
	data := props["data"].(map[string]any)
	if data["contentEncoding"] != "base64" || data["contentMediaType"] != "image/png" {
		t.Errorf("content keywords dropped: %v", data)
	}
	sch := compileJSONSchema(t, op.InputSchemaJSON)
	if schemaAccepts(t, sch, `{"body": {"kind": "dog"}}`) || !schemaAccepts(t, sch, `{"body": {"kind": "cat"}}`) {
		t.Errorf("const not enforced:\n%s", op.InputSchemaJSON)
	}

	// The OpenAI dialect converts const to a one-value enum and drops the
	// applicators strict mode does not support.
	strict := collectOps(t, doc, true)["createThing"]
	strictProps := decodeSchema(t, strict.InputSchemaJSON)["properties"].(map[string]any)["body"].(map[string]any)["properties"].(map[string]any)
	if got := strictProps["kind"].(map[string]any)["enum"]; !reflect.DeepEqual(got, []any{"cat", nil}) {
		t.Errorf("strict kind enum = %v", got)
	}
	for _, key := range []string{"prefixItems", "patternProperties", "if", "then", "const"} {
		if strings.Contains(strict.InputSchemaJSON, `"`+key+`"`) {
			t.Errorf("strict schema still contains %q:\n%s", key, strict.InputSchemaJSON)
		}
	}
}

const multipartRefSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /upload:
    post:
      operationId: upload
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: '#/components/schemas/Upload'}
      responses:
        "204": {description: ok}
  /files:
    post:
      operationId: uploadFiles
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                meta: {$ref: '#/components/schemas/Meta'}
                doc: {$ref: '#/components/schemas/Doc'}
                pic: {type: string, contentMediaType: image/png}
                b64: {type: string, contentEncoding: base64}
                txt: {type: string, contentMediaType: text/plain}
                many:
                  type: array
                  items: {$ref: '#/components/schemas/Blob'}
      responses:
        "204": {description: ok}
components:
  schemas:
    Blob: {type: string, format: binary}
    Meta:
      type: object
      properties: {title: {type: string}}
    Doc:
      type: object
      properties:
        file: {$ref: '#/components/schemas/Blob'}
        name: {type: string}
    Upload:
      type: object
      properties:
        file: {type: string, format: binary}
        note: {type: string}
`

// Regression: a multipart body that $refs a component lost file handling in
// the default dialect (bare $ref root, no file parts, format: binary kept).
func TestMultipart_RefBodiesAndOpenAPI31BinaryFields(t *testing.T) {
	doc := parseSchemas(t, multipartRefSpec)
	want := map[string][]RequestFilePart{
		"upload": {{Path: "/file"}},
		"uploadFiles": {
			{Path: "/b64"},
			{Path: "/doc/file"},
			{Path: "/many", Repeated: true},
			{Path: "/pic", ContentType: "image/png"},
		},
	}
	for _, openAI := range []bool{false, true} {
		ops := collectOps(t, doc, openAI)
		for name, parts := range want {
			op := ops[name]
			if !reflect.DeepEqual(op.RequestFileFields, parts) {
				t.Errorf("openai=%v %s: parts = %+v, want %+v", openAI, name, op.RequestFileFields, parts)
			}
			for _, raw := range []string{op.InputSchemaJSON, op.InputSchemaOpenAIJSON} {
				if strings.Contains(raw, `"binary"`) {
					t.Errorf("openai=%v %s: format binary survived:\n%s", openAI, name, raw)
				}
				if raw != "" {
					compileJSONSchema(t, raw)
				}
			}
		}
		if !openAI {
			schema := decodeSchema(t, ops["upload"].InputSchemaJSON)
			if _, leftover := schema["$defs"]; leftover {
				t.Errorf("orphaned $defs left behind: %v", schema["$defs"])
			}
			// Untouched references stay shared.
			if !strings.Contains(ops["uploadFiles"].InputSchemaJSON, `"$ref": "#/$defs/Meta"`) {
				t.Errorf("non-binary ref was inlined:\n%s", ops["uploadFiles"].InputSchemaJSON)
			}
		}
	}
}

func TestRewriteMultipartBinaryFields_DoesNotMutateSharedDefs(t *testing.T) {
	defs := map[string]any{"Upload": map[string]any{
		"type":       "object",
		"properties": map[string]any{"file": map[string]any{"type": "string", "format": "binary"}},
	}}
	root := map[string]any{"type": "object", "properties": map[string]any{
		"a": map[string]any{"$ref": "#/$defs/Upload"},
		"b": map[string]any{"$ref": "#/$defs/Upload"},
	}}
	_, parts := rewriteMultipartBinaryFields(root, nil, defs)
	if len(parts) != 2 || parts[0].Path != "/a/file" || parts[1].Path != "/b/file" {
		t.Fatalf("parts = %+v", parts)
	}
	file := defs["Upload"].(map[string]any)["properties"].(map[string]any)["file"].(map[string]any)
	if file["format"] != "binary" || file["contentEncoding"] != nil {
		t.Errorf("shared definition mutated: %v", file)
	}
}

const readWriteOnlySpec = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    post:
      operationId: createPet
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Pet'}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Pet'}
components:
  schemas:
    Pet:
      type: object
      required: [id, name, password]
      properties:
        id: {type: integer, readOnly: true}
        name: {type: string}
        password: {type: string, writeOnly: true}
`

// Regression: readOnly properties stayed (required) in input schemas, and
// writeOnly ones in output schemas, even though the $defs are shared by name.
func TestReadOnlyWriteOnlyProperties(t *testing.T) {
	doc := parseSchemas(t, readWriteOnlySpec)
	for _, openAI := range []bool{false, true} {
		op := collectOps(t, doc, openAI)["createPet"]
		for _, raw := range []string{op.InputSchemaJSON, op.InputSchemaOpenAIJSON} {
			if raw == "" {
				continue
			}
			if strings.Contains(raw, `"id"`) {
				t.Errorf("openai=%v: readOnly id present in input schema:\n%s", openAI, raw)
			}
			sch := compileJSONSchema(t, raw)
			if !schemaAccepts(t, sch, `{"body": {"name": "rex", "password": "pw"}}`) {
				t.Errorf("openai=%v: input without readOnly id rejected:\n%s", openAI, raw)
			}
		}
		if strings.Contains(op.OutputSchemaJSON, `"password"`) {
			t.Errorf("openai=%v: writeOnly password present in output schema:\n%s", openAI, op.OutputSchemaJSON)
		}
		sch := compileJSONSchema(t, op.OutputSchemaJSON)
		if !schemaAccepts(t, sch, `{"id": 1, "name": "rex"}`) {
			t.Errorf("openai=%v: output without writeOnly password rejected:\n%s", openAI, op.OutputSchemaJSON)
		}
	}
}
