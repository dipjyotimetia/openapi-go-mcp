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
	"io"
)

// DecodeArguments normalises an SDK-supplied arguments value into the
// map[string]any shape the generated handlers consume. It accepts:
//
//   - nil / empty / JSON null           → empty map
//   - json.RawMessage / []byte          → JSON-decoded (go-sdk, and mark3labs
//     via CallToolRequest.GetRawArguments)
//   - string                            → JSON-decoded (defensive)
//   - map[string]any                    → deep-copied through JSON
//
// Numbers are always decoded as json.Number (json.Decoder.UseNumber), so an
// integer such as 9007199254740993 or 10^21 reaches the typed decoders with
// its exact literal instead of being rounded through float64. Every runtime
// consumer (DecodeField and friends, input validation, proxy serialisation,
// multipart and form builders) accepts json.Number as well as float64.
//
// A map[string]any is re-encoded so its numbers are normalised to
// json.Number too and so handlers can never mutate the SDK's own request
// value. Precision lost before the map reached us (an SDK that decoded the
// wire bytes into float64) cannot be recovered; adapters therefore pass the
// raw JSON bytes whenever the SDK exposes them.
//
// Any other shape, or a JSON parse failure, returns a *ToolError so adapters
// can surface a consistent IsError tool result regardless of which SDK
// delivered the request. Centralising this guarantees parity between
// pkg/runtime/gosdk and pkg/runtime/mark3labs (and any future adapter).
func DecodeArguments(raw any) (map[string]any, error) {
	switch v := raw.(type) {
	case nil:
		return map[string]any{}, nil
	case json.RawMessage:
		return unmarshalArgs(v)
	case []byte:
		return unmarshalArgs(v)
	case string:
		return unmarshalArgs([]byte(v))
	default:
		// map[string]any and exotic shapes (e.g. map[string]json.RawMessage):
		// JSON-marshal, then decode with UseNumber.
		buf, err := json.Marshal(v)
		if err != nil {
			return nil, &ToolError{
				Status:  400,
				Code:    "invalid_arguments",
				Message: fmt.Sprintf("unsupported arguments type %T", raw),
				Cause:   err,
			}
		}
		return unmarshalArgs(buf)
	}
}

func unmarshalArgs(buf []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(buf)) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(buf))
	dec.UseNumber()
	var out map[string]any
	err := dec.Decode(&out)
	if err == nil {
		// Reject trailing content the way json.Unmarshal would.
		if _, tokErr := dec.Token(); tokErr != io.EOF {
			err = fmt.Errorf("invalid character after top-level value")
		}
	}
	if err != nil {
		return nil, &ToolError{
			Status:  400,
			Code:    "invalid_arguments",
			Message: "decode arguments: " + err.Error(),
			Cause:   err,
		}
	}
	if out == nil {
		// `"arguments": null` decodes to a nil map; handlers expect a
		// writable, non-nil map.
		out = map[string]any{}
	}
	return out, nil
}

// HTTPMetaKey is the stable JSON-pointer-style key adapters use under the
// underlying SDK's `_meta` channel to carry HTTP status + selected response
// headers. Clients that consume `_meta` can read both without depending on
// the runtime package.
const HTTPMetaKey = "openapi-go-mcp/http"

// HTTPMeta is the shape written under HTTPMetaKey. Adapter packages convert
// this into the SDK's native metadata representation.
type HTTPMeta struct {
	StatusCode int               `json:"status,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
}

// BuildHTTPMeta produces an HTTPMeta value from a CallToolResult, or nil if
// the result carries no HTTP metadata (zero status and no headers). Adapter
// packages call this when projecting a runtime result onto the SDK type.
func BuildHTTPMeta(result *CallToolResult) *HTTPMeta {
	if result == nil {
		return nil
	}
	if result.StatusCode == 0 && len(result.Headers) == 0 {
		return nil
	}
	return &HTTPMeta{
		StatusCode: result.StatusCode,
		Headers:    result.Headers,
	}
}
