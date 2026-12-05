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

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"

	"github.com/dipjyotimetia/openapi-go-mcp/internal/fsutil"
)

// WriteV3YAMLJSONOnly serialises doc as OpenAPI 3.x YAML, with non-JSON
// content types pruned from response bodies. Request bodies are preserved
// verbatim so downstream oapi-codegen can emit the matching Formdata /
// Multipart / WithBody helpers. Useful for piping a Swagger-2.0-converted
// spec into tools (like oapi-codegen) that only accept OpenAPI 3 and can
// mis-handle responses exposed under multiple content types.
//
// The output is self-contained: external $refs (to sibling files or URLs)
// are internalized into components first, so the file can be moved to any
// directory. The input doc is not modified — internalizing and pruning
// happen on an internal deep copy.
//
// The file is written atomically (temporary file + rename in the target
// directory) and missing parent directories are created. An existing file
// is replaced; callers that want overwrite protection check first.
func WriteV3YAMLJSONOnly(doc *openapi3.T, path string) error {
	yamlBytes, err := marshalV3YAMLJSONOnly(doc)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, yamlBytes, 0o644)
}

// marshalV3YAMLJSONOnly is WriteV3YAMLJSONOnly without the file write.
func marshalV3YAMLJSONOnly(doc *openapi3.T) (out []byte, err error) {
	if doc == nil {
		return nil, fmt.Errorf("nil document")
	}
	cloned := cloneDoc(doc)
	if err := internalizeRefs(cloned); err != nil {
		return nil, err
	}
	pruneNonJSONContent(cloned)

	yamlBytes, err := yaml.Marshal(cloned)
	if err != nil {
		return nil, fmt.Errorf("marshal yaml: %w", err)
	}
	return yamlBytes, nil
}

// internalizeRefs wraps doc.InternalizeRefs, converting the panic kin-openapi
// raises for refs it cannot name into an error.
func internalizeRefs(doc *openapi3.T) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internalize external $refs: %v", r)
		}
	}()
	doc.InternalizeRefs(context.Background(), nil)
	return nil
}

// pruneNonJSONContent removes every non-JSON content type from response
// bodies: inline operation responses, components.responses (which $ref'd
// responses point at), and responses of operations nested in callbacks and
// webhooks. Request bodies are left intact — the generator lowers
// form/multipart/octet/text/raw request bodies into MCP tool arguments and
// needs the original content map to pick a content type. JSON is recognised
// by IsJSONContentType.
func pruneNonJSONContent(doc *openapi3.T) {
	p := &responsePruner{
		seenItems: map[*openapi3.PathItem]bool{},
		seenResp:  map[*openapi3.Response]bool{},
	}
	if doc.Paths != nil {
		for _, item := range doc.Paths.Map() {
			p.pathItem(item)
		}
	}
	for _, item := range doc.Webhooks {
		p.pathItem(item)
	}
	if c := doc.Components; c != nil {
		for _, r := range c.Responses {
			p.responseRef(r)
		}
		for _, cb := range c.Callbacks {
			p.callbackRef(cb)
		}
	}
}

type responsePruner struct {
	seenItems map[*openapi3.PathItem]bool
	seenResp  map[*openapi3.Response]bool
}

func (p *responsePruner) pathItem(item *openapi3.PathItem) {
	if item == nil || p.seenItems[item] {
		return
	}
	p.seenItems[item] = true
	for _, op := range item.Operations() {
		if op == nil {
			continue
		}
		if op.Responses != nil {
			for _, r := range op.Responses.Map() {
				p.responseRef(r)
			}
		}
		for _, cb := range op.Callbacks {
			p.callbackRef(cb)
		}
	}
}

func (p *responsePruner) callbackRef(cb *openapi3.CallbackRef) {
	if cb == nil || cb.Value == nil {
		return
	}
	for _, item := range cb.Value.Map() {
		p.pathItem(item)
	}
}

func (p *responsePruner) responseRef(r *openapi3.ResponseRef) {
	if r == nil || r.Value == nil || p.seenResp[r.Value] {
		return
	}
	p.seenResp[r.Value] = true
	keepJSONOnly(r.Value.Content)
}

func keepJSONOnly(c openapi3.Content) {
	for ct := range c {
		if !IsJSONContentType(ct) {
			delete(c, ct)
		}
	}
}
