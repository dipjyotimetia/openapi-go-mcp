// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package runtime

import (
	"encoding/base64"
	"errors"
	"reflect"
	"testing"
)

func TestDecodeParamsCombined_RejectsQueryHeaderCollision(t *testing.T) {
	var out struct {
		ID    string `json:"id"`
		Limit int    `json:"limit"`
		Trace string `json:"X-Trace"`
	}
	args := map[string]any{
		"query":  map[string]any{"id": "from-query", "limit": 5},
		"header": map[string]any{"id": "from-header", "X-Trace": "t"},
	}
	err := DecodeParamsCombined(args, &out)
	var te *ToolError
	if !errors.As(err, &te) || te.Code != "invalid_argument" {
		t.Fatalf("err = %v, want invalid_argument collision error", err)
	}

	// A null on one side is not a collision and never erases the other.
	args["header"] = map[string]any{"id": nil, "X-Trace": "t"}
	if err := DecodeParamsCombined(args, &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "from-query" || out.Limit != 5 || out.Trace != "t" {
		t.Errorf("decoded %+v", out)
	}
}

func TestBuildMultipartBody_DoesNotMutateArguments(t *testing.T) {
	avatar := base64.StdEncoding.EncodeToString([]byte("png"))
	args := map[string]any{"body": map[string]any{
		"user": map[string]any{
			"name":    "ann",
			"profile": map[string]any{"avatar": avatar},
		},
	}}
	before := map[string]any{"body": map[string]any{
		"user": map[string]any{
			"name":    "ann",
			"profile": map[string]any{"avatar": avatar},
		},
	}}
	if _, _, err := BuildMultipartBody(args, []RequestFilePart{{Path: "/user/profile/avatar"}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(args, before) {
		t.Fatalf("BuildMultipartBody mutated arguments: %#v", args)
	}
}
