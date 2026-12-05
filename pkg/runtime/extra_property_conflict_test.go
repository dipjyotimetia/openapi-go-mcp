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
	"reflect"
	"strings"
	"testing"
)

type ctxKey string

func TestAddExtraPropertiesToTool_SkipsConflicts(t *testing.T) {
	tool := Tool{Name: "t", RawInputSchema: json.RawMessage(`{"type":"object","properties":{"body":{"type":"object"},"tenant":{"type":"integer","maximum":9007199254740993}},"required":["tenant"]}`)}
	got := AddExtraPropertiesToTool(tool, []ExtraProperty{
		{Name: "tenant", Type: "string", Required: true},
		{Name: "body", Type: "string"},
		{Name: "query", Type: "string", Required: true},
		{Name: "token", Type: "string", Required: true},
		{Name: "token", Type: "boolean", Required: true},
	})
	var schema struct {
		Properties map[string]map[string]any `json:"properties"`
		Required   []string                  `json:"required"`
	}
	if err := json.Unmarshal(got.RawInputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties["tenant"]["type"] != "integer" {
		t.Errorf("existing property overwritten: %v", schema.Properties["tenant"])
	}
	if schema.Properties["body"]["type"] != "object" {
		t.Errorf("body group overwritten: %v", schema.Properties["body"])
	}
	if _, ok := schema.Properties["query"]; ok {
		t.Error("reserved group name added as extra property")
	}
	if schema.Properties["token"]["type"] != "string" {
		t.Errorf("first duplicate should win: %v", schema.Properties["token"])
	}
	if want := []string{"tenant", "token"}; !reflect.DeepEqual(schema.Required, want) {
		t.Errorf("required = %v, want %v", schema.Required, want)
	}
	if !strings.Contains(string(got.RawInputSchema), "9007199254740993") {
		t.Errorf("numeric keyword lost precision: %s", got.RawInputSchema)
	}
}

func TestSplitExtraProperties_LeavesArgumentsUntouched(t *testing.T) {
	args := map[string]any{"tenant": "acme", "body": map[string]any{"a": 1}, "query": map[string]any{"q": "x"}}
	props := []ExtraProperty{
		{Name: "tenant", ContextKey: ctxKey("tenant")},
		{Name: "body", ContextKey: ctxKey("body")},
	}
	ctx, rest := SplitExtraProperties(context.Background(), args, props)
	if ctx.Value(ctxKey("tenant")) != "acme" {
		t.Errorf("tenant not on context")
	}
	if ctx.Value(ctxKey("body")) != nil {
		t.Error("reserved body group was extracted onto the context")
	}
	if _, ok := rest["tenant"]; ok {
		t.Error("extra property left in returned arguments")
	}
	if _, ok := rest["body"]; !ok {
		t.Error("body group removed from returned arguments")
	}
	if _, ok := args["tenant"]; !ok {
		t.Error("SplitExtraProperties mutated the caller's map")
	}
}

func TestApplyExtraPropertiesToContext_NumbersStayFloat64(t *testing.T) {
	args := map[string]any{"limit": json.Number("5")}
	ctx := ApplyExtraPropertiesToContext(context.Background(), args, []ExtraProperty{{Name: "limit", Type: "integer", ContextKey: ctxKey("limit")}})
	if v, ok := ctx.Value(ctxKey("limit")).(float64); !ok || v != 5 {
		t.Errorf("limit on context = %#v, want float64(5)", ctx.Value(ctxKey("limit")))
	}
}
