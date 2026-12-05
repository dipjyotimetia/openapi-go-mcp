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
	"io"
	"testing"
)

func TestStringifyParam_NumbersAvoidExponentNotation(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{float64(10000000), "10000000"},
		{float64(123456789), "123456789"},
		{float64(25000000), "25000000"},
		{float64(-9007199254740992), "-9007199254740992"},
		{float64(3.14), "3.14"},
		{float64(0.000001), "0.000001"},
		{float64(1e21), "1e+21"},
		{float32(2.5), "2.5"},
		{float32(16777216), "16777216"},
		{int64(9007199254740993), "9007199254740993"},
		{uint64(18446744073709551615), "18446744073709551615"},
		{json.Number("9007199254740993"), "9007199254740993"},
		{json.Number("12345678901234567890123"), "12345678901234567890123"},
	}
	for _, tc := range cases {
		got, err := stringifyParam(tc.in)
		if err != nil {
			t.Fatalf("stringifyParam(%#v): %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("stringifyParam(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSerializeProxyParam_LargeWholeNumberQuery(t *testing.T) {
	for _, v := range []any{float64(123456789), json.Number("123456789")} {
		args := map[string]any{"query": map[string]any{"limit": v}}
		param, _, err := SerializeProxyParam(args, ProxyParamSpec{Name: "limit", In: "query", Style: "form", Explode: true}, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := param.Query.Encode(); got != "limit=123456789" {
			t.Errorf("%T: query = %q, want limit=123456789", v, got)
		}
	}
	args := map[string]any{"path": map[string]any{"id": float64(10000000)}}
	param, _, err := SerializeProxyParam(args, ProxyParamSpec{Name: "id", In: "path", Style: "simple"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if param.Value != "10000000" {
		t.Errorf("path = %q, want 10000000", param.Value)
	}
}

func TestEncodeFormBody_LargeWholeNumber(t *testing.T) {
	r, _, err := EncodeFormBody(map[string]any{"body": map[string]any{"amount": float64(25000000)}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	if string(b) != "amount=25000000" {
		t.Errorf("form = %q, want amount=25000000", b)
	}
}
