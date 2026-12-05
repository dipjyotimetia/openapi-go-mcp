// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// ToolError represents an MCP tool error that should be surfaced as a tool
// result (IsError=true) rather than a protocol-level error. Generated code
// returns this via HandleError when a typed validation or HTTP error occurs.
type ToolError struct {
	// Status is an optional HTTP-style status code, included in the JSON
	// payload when non-zero so callers can branch on it.
	Status int
	// Code is an optional short machine-readable label (e.g. "invalid_body").
	Code string
	// Message is the human-readable failure description.
	Message string
	// Cause is the original error, preserved so callers can use errors.Is /
	// errors.As to inspect underlying causes (e.g. json.SyntaxError). Nil for
	// errors that originate inside the runtime helpers themselves.
	Cause error
}

func (e *ToolError) Error() string { return e.Message }

// Unwrap exposes the wrapped cause to errors.Is / errors.As.
func (e *ToolError) Unwrap() error { return e.Cause }

// HandleError converts any error to a tool result. The error itself is never
// propagated as a protocol error — instead it is JSON-encoded into the result
// with IsError=true so the LLM can read and react to it.
//
// Returning (nil, nil) for a nil error matches the generated-handler pattern:
//
//	if err != nil { return runtime.HandleError(err) }
func HandleError(err error) (*CallToolResult, error) {
	if err == nil {
		return nil, nil
	}

	payload := map[string]any{"error": err.Error()}
	var te *ToolError
	if errors.As(err, &te) {
		if te.Status != 0 {
			payload["status"] = te.Status
		}
		if te.Code != "" {
			payload["code"] = te.Code
		}
	}

	body, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		// The payload is built from primitive Go types (string / int) above, so
		// json.Marshal failing here is extraordinary (e.g. a *ToolError whose
		// Message contained a value the encoder reflected into and rejected).
		// Synthesise a stable fixed-shape string without re-invoking the
		// encoder so we never recurse through HandleError.
		fallback := fmt.Sprintf(`{"error":%q,"marshal_error":%q}`, err.Error(), marshalErr.Error())
		return NewToolResultError(fallback), nil
	}
	return NewToolResultError(string(body)), nil
}

// SanitizeUpstreamError converts a transport failure into a stable MCP error
// without exposing the request URL. net/http errors often include the full
// URL, whose query string can contain API keys added by OpenAPI security.
//
// Timeouts and cancellations are distinguished so callers can decide whether
// to retry: context.DeadlineExceeded (including a configured
// WithRequestTimeout or http.Client.Timeout) maps to 504 "upstream_timeout",
// context.Canceled maps to 499 "request_canceled", and every other failure to
// 502 "upstream_request_failed". The messages are fixed strings; the cause
// (which may contain the URL) is kept only for errors.Is / errors.As.
func SanitizeUpstreamError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return &ToolError{Status: http.StatusGatewayTimeout, Code: "upstream_timeout", Message: "upstream request timed out", Cause: err}
	case errors.Is(err, context.Canceled):
		return &ToolError{Status: StatusClientClosedRequest, Code: "request_canceled", Message: "upstream request canceled", Cause: err}
	}
	return &ToolError{Status: http.StatusBadGateway, Code: "upstream_request_failed", Message: "upstream request failed", Cause: err}
}

// StatusClientClosedRequest is the de-facto (nginx) status for a request the
// caller abandoned before the upstream answered. net/http has no constant.
const StatusClientClosedRequest = 499

// isTimeout reports whether err (or anything it wraps) is a net.Error-style
// timeout, as returned by http.Client.Timeout and dial/read deadlines.
func isTimeout(err error) bool {
	var te interface{ Timeout() bool }
	return errors.As(err, &te) && te.Timeout()
}
