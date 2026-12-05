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
	"net/http"
	"strings"
	"testing"
)

func TestNewToolResultJSON_MalformedObjectIsTextOnly(t *testing.T) {
	for _, body := range []string{`{bad json`, `{"a":1}trailing`, `{"a":`} {
		res := NewToolResultJSON([]byte(body))
		if res.StructuredContent != nil {
			t.Errorf("%q: StructuredContent = %v, want nil for malformed JSON", body, res.StructuredContent)
		}
		if res.Text != body {
			t.Errorf("%q: Text = %q", body, res.Text)
		}
		// The whole result must stay marshalable (what the SDKs do on the wire).
		if _, err := json.Marshal(res); err != nil {
			t.Errorf("%q: result does not marshal: %v", body, err)
		}
	}
	if res := NewToolResultJSON([]byte(` {"ok":true} `)); res.StructuredContent == nil {
		t.Error("valid object lost its StructuredContent")
	}
}

func TestNewToolResultFromHTTP_MalformedJSONBody(t *testing.T) {
	header := http.Header{"Content-Type": {"application/json"}}
	res := NewToolResultFromHTTP(200, header, []byte(`{bad json`), "")
	if res.IsError || res.StructuredContent != nil || res.Text != `{bad json` {
		t.Fatalf("got %+v, want text-only success", res)
	}
}

func TestNewToolResultFromHTTP_304IsNotAnError(t *testing.T) {
	header := http.Header{"Etag": {`"v1"`}, "Cache-Control": {"max-age=60"}}
	res := NewToolResultFromHTTP(http.StatusNotModified, header, nil, "application/json")
	if res.IsError {
		t.Fatal("304 Not Modified must not be an error")
	}
	if res.StructuredContent != nil {
		t.Errorf("304 StructuredContent = %v, want none", res.StructuredContent)
	}
	if res.StatusCode != 304 || res.Headers["Etag"] != `"v1"` {
		t.Errorf("304 lost status/headers: %+v", res)
	}
	// Other 3xx (redirects are not followed) remain errors.
	if res := NewToolResultFromHTTP(302, http.Header{"Location": {"/x"}}, nil, ""); !res.IsError {
		t.Error("302 should remain an error result")
	}
}

func TestNewToolResultFromHTTP_NonJSONBodyDoesNotClaimJSONOutputSchema(t *testing.T) {
	text := NewToolResultFromHTTP(200, http.Header{"Content-Type": {"text/plain"}}, []byte("hello"), "application/json")
	if text.StructuredContent != nil {
		t.Errorf("text body under a declared JSON response got StructuredContent %v", text.StructuredContent)
	}
	if text.Text != "hello" {
		t.Errorf("text = %q", text.Text)
	}

	sse := NewToolResultFromHTTP(200, http.Header{"Content-Type": {"text/event-stream"}}, []byte("data: x\n\n"), "application/json")
	if sse.StructuredContent != nil {
		t.Errorf("SSE body under a declared JSON response got StructuredContent %v", sse.StructuredContent)
	}
	if !strings.Contains(sse.Text, `"events"`) || !strings.Contains(sse.Text, `"data":"x"`) {
		t.Errorf("SSE events lost from text: %q", sse.Text)
	}

	// Without a declared JSON response the envelopes are kept.
	if res := NewToolResultFromHTTP(200, http.Header{"Content-Type": {"text/plain"}}, []byte("hello"), "text/plain"); res.StructuredContent == nil {
		t.Error("text envelope dropped for a declared text response")
	}
	if res := NewToolResultFromHTTP(200, http.Header{"Content-Type": {"text/event-stream"}}, []byte("data: x\n\n"), ""); res.StructuredContent == nil {
		t.Error("SSE envelope dropped without a declared JSON response")
	}
}
