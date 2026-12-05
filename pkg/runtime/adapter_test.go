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
	"io"
	"net/http"
	"reflect"
	"testing"
)

func TestDecodeArguments_Map(t *testing.T) {
	in := map[string]any{"a": float64(1), "nested": map[string]any{"b": "x"}}
	got, err := DecodeArguments(in)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	want := map[string]any{"a": json.Number("1"), "nested": map[string]any{"b": "x"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("map should round-trip with json.Number numbers, got %#v", got)
	}
	// The result must be a deep copy: handler mutations never reach the
	// SDK's own request value.
	got["nested"].(map[string]any)["b"] = "mutated"
	delete(got, "a")
	if in["nested"].(map[string]any)["b"] != "x" || in["a"] != float64(1) {
		t.Fatalf("DecodeArguments aliased the caller's map: %#v", in)
	}
}

func TestDecodeArguments_RawJSON(t *testing.T) {
	raw := json.RawMessage(`{"a":1,"b":"x"}`)
	got, err := DecodeArguments(raw)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got["a"] != json.Number("1") || got["b"].(string) != "x" {
		t.Fatalf("decoded: %v", got)
	}
}

func TestDecodeArguments_PreservesLargeIntegers(t *testing.T) {
	raw := json.RawMessage(`{"path":{"id":9007199254740993},"query":{"big":1000000000000000000000},"body":{"n":9223372036854775807}}`)
	args, err := DecodeArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := DecodePathParam(args, "id", &id); err != nil {
		t.Fatal(err)
	}
	if id != 9007199254740993 {
		t.Errorf("path id = %d, want 9007199254740993", id)
	}
	var body struct {
		N int64 `json:"n"`
	}
	if err := DecodeBody(args, &body); err != nil {
		t.Fatal(err)
	}
	if body.N != 9223372036854775807 {
		t.Errorf("body n = %d", body.N)
	}
	var params struct {
		Big json.Number `json:"big"`
	}
	if err := DecodeParamsCombined(args, &params); err != nil {
		t.Fatal(err)
	}
	if params.Big != "1000000000000000000000" {
		t.Errorf("query big = %q", params.Big)
	}
	param, _, err := SerializeProxyParam(args, ProxyParamSpec{Name: "id", In: "path", Style: "simple"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if param.Value != "9007199254740993" {
		t.Errorf("proxy path = %q", param.Value)
	}
	r, _, err := EncodeJSONBody(args["body"])
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := io.ReadAll(r)
	if string(encoded) != `{"n":9223372036854775807}` {
		t.Errorf("json body = %s", encoded)
	}

	v := CompileInputValidator(json.RawMessage(`{"type":"object","properties":{"path":{"type":"object","properties":{"id":{"type":"integer","maximum":9007199254740993}}}}}`))
	if err := v.Validate(args); err != nil {
		t.Errorf("json.Number arguments failed validation: %v", err)
	}
	tooBig := map[string]any{"path": map[string]any{"id": json.Number("9007199254740994")}}
	if err := v.Validate(tooBig); err == nil {
		t.Error("validator must compare json.Number exactly against maximum")
	}
}

func TestDecodeArguments_NullAndTrailing(t *testing.T) {
	for _, in := range []any{json.RawMessage(`null`), []byte(" null "), "null"} {
		got, err := DecodeArguments(in)
		if err != nil {
			t.Fatalf("%T null: %v", in, err)
		}
		if got == nil {
			t.Fatalf("%T null: got nil map, want empty map", in)
		}
		got["writable"] = true
	}
	for _, in := range []string{`{"a":1} {"b":2}`, `{"a":1}x`, `[1]`, `"s"`} {
		if _, err := DecodeArguments(json.RawMessage(in)); err == nil {
			t.Errorf("DecodeArguments(%s) succeeded, want error", in)
		}
	}
}

func TestDecodeArguments_Bytes(t *testing.T) {
	got, err := DecodeArguments([]byte(`{"k":"v"}`))
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got["k"] != "v" {
		t.Fatalf("got %v", got)
	}
}

func TestDecodeArguments_String(t *testing.T) {
	got, err := DecodeArguments(`{"k":"v"}`)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got["k"] != "v" {
		t.Fatalf("got %v", got)
	}
}

func TestDecodeArguments_NilAndEmpty(t *testing.T) {
	for _, in := range []any{nil, json.RawMessage{}, []byte{}, ""} {
		got, err := DecodeArguments(in)
		if err != nil {
			t.Fatalf("err for %T: %v", in, err)
		}
		if len(got) != 0 {
			t.Fatalf("expected empty map for %T, got %v", in, got)
		}
	}
}

func TestDecodeArguments_MalformedJSON(t *testing.T) {
	_, err := DecodeArguments(json.RawMessage(`{"a":}`))
	if err == nil {
		t.Fatal("expected error")
	}
	var te *ToolError
	if !errors.As(err, &te) || te.Code != "invalid_arguments" {
		t.Fatalf("expected invalid_arguments ToolError, got %#v", err)
	}
}

func TestBuildHTTPMeta(t *testing.T) {
	if m := BuildHTTPMeta(nil); m != nil {
		t.Errorf("nil result should produce nil meta, got %v", m)
	}
	if m := BuildHTTPMeta(&CallToolResult{}); m != nil {
		t.Errorf("zero result should produce nil meta, got %v", m)
	}
	res := &CallToolResult{
		StatusCode: 201,
		Headers:    map[string]string{"Location": "/x"},
	}
	m := BuildHTTPMeta(res)
	if m == nil {
		t.Fatal("expected non-nil meta")
	}
	if m.StatusCode != 201 || m.Headers["Location"] != "/x" {
		t.Errorf("meta: %+v", m)
	}
}

func TestNewToolResultFromHTTP_ProducesHTTPMeta(t *testing.T) {
	header := http.Header{}
	header.Set("Location", "/abc")
	res := NewToolResultFromHTTP(201, header, []byte(`{}`), "application/json")
	m := BuildHTTPMeta(res)
	if m == nil || m.StatusCode != 201 || m.Headers["Location"] != "/abc" {
		t.Fatalf("expected HTTPMeta carrying 201+Location, got %+v", m)
	}
}
