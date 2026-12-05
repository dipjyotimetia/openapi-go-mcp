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
	"testing"
)

func TestEncodeFormBody_ExplodesArraysAsRepeatedKeys(t *testing.T) {
	r, _, err := EncodeFormBody(map[string]any{"body": map[string]any{
		"tags":  []any{"a", "b c", json.Number("3")},
		"name":  "x",
		"meta":  map[string]any{"k": "v"},
		"skip":  nil,
		"empty": []any{},
	}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	want := "meta=%7B%22k%22%3A%22v%22%7D&name=x&tags=a&tags=b+c&tags=3"
	if string(b) != want {
		t.Errorf("form = %q, want %q", b, want)
	}
}

func TestEncodeFormBody_RejectsNonObjectBody(t *testing.T) {
	for _, body := range []any{"a=b", []any{"x"}, json.Number("1"), true} {
		_, _, err := EncodeFormBody(map[string]any{"body": body})
		var te *ToolError
		if !errors.As(err, &te) || te.Code != "invalid_body" || te.Status != 400 {
			t.Errorf("body %#v: err = %v, want invalid_body ToolError", body, err)
		}
	}
	for _, args := range []map[string]any{{}, {"body": nil}} {
		r, _, err := EncodeFormBody(args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if b, _ := io.ReadAll(r); len(b) != 0 {
			t.Errorf("%v: form = %q, want empty", args, b)
		}
	}
}
