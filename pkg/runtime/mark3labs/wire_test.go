// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package mark3labs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dipjyotimetia/openapi-go-mcp/pkg/runtime"
)

// rpc sends one JSON-RPC message through the real mark3labs dispatcher and
// returns the marshalled response.
func rpc(t *testing.T, s interface {
	HandleMessage(context.Context, json.RawMessage) any
}, msg string) map[string]any {
	t.Helper()
	out := s.HandleMessage(context.Background(), json.RawMessage(msg))
	buf, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(buf, &decoded); err != nil {
		t.Fatalf("decode response %s: %v", buf, err)
	}
	return decoded
}

type handleMessageFunc func(context.Context, json.RawMessage) any

func (f handleMessageFunc) HandleMessage(ctx context.Context, msg json.RawMessage) any {
	return f(ctx, msg)
}

func newWireServer(t *testing.T, tool runtime.Tool, handler runtime.ToolHandler) handleMessageFunc {
	t.Helper()
	s, adapter := NewServer("test", "0")
	adapter.AddTool(tool, handler)
	h := handleMessageFunc(func(ctx context.Context, msg json.RawMessage) any { return s.HandleMessage(ctx, msg) })
	rpc(t, h, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	return h
}

func TestWire_LargeIntegerArgumentsKeepPrecision(t *testing.T) {
	var got any
	h := newWireServer(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, req *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			var id int64
			if err := runtime.DecodePathParam(req.Arguments, "id", &id); err != nil {
				return runtime.HandleError(err)
			}
			got = id
			return runtime.NewToolResultText("ok"), nil
		})
	resp := rpc(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t","arguments":{"path":{"id":9007199254740993}}}}`)
	if got != int64(9007199254740993) {
		t.Fatalf("handler saw id %v (response %v), want 9007199254740993", got, resp)
	}
}

func TestWire_NullArgumentsBecomeEmptyMap(t *testing.T) {
	var isNil = true
	h := newWireServer(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, req *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			isNil = req.Arguments == nil
			return runtime.NewToolResultText("ok"), nil
		})
	rpc(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t","arguments":null}}`)
	if isNil {
		t.Fatal("handler received nil arguments map for arguments:null")
	}
}

func TestWire_InvalidInputSchemaListsAndErrors(t *testing.T) {
	for _, schema := range []string{``, `{"properties":`, `{"type":"array"}`} {
		h := newWireServer(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(schema)},
			func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
				return runtime.NewToolResultText("handler should not run"), nil
			})
		list := rpc(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		tools, _ := list["result"].(map[string]any)["tools"].([]any)
		if len(tools) != 1 {
			t.Fatalf("schema %q: tools/list = %v", schema, list)
		}
		input := tools[0].(map[string]any)["inputSchema"].(map[string]any)
		if input["type"] != "object" {
			t.Errorf("schema %q: advertised input schema %v, want type object", schema, input)
		}
		call := rpc(t, h, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t","arguments":{}}}`)
		result, _ := call["result"].(map[string]any)
		if result["isError"] != true {
			t.Errorf("schema %q: call result %v, want isError", schema, call)
		}
		buf, _ := json.Marshal(result)
		if !strings.Contains(string(buf), "input schema") {
			t.Errorf("schema %q: result %s lacks an input-schema error", schema, buf)
		}
	}
}

func TestWire_NilHandlerResultIsEmptySuccess(t *testing.T) {
	h := newWireServer(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			return nil, nil
		})
	call := rpc(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t","arguments":{}}}`)
	result, ok := call["result"].(map[string]any)
	if !ok {
		t.Fatalf("nil handler result produced %v, want a result", call)
	}
	if result["isError"] == true {
		t.Errorf("nil handler result became an error: %v", result)
	}
	content, _ := result["content"].([]any)
	if len(content) != 1 {
		t.Errorf("content = %v, want one empty text block", result["content"])
	}
}
