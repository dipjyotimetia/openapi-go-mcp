// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package gosdk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dipjyotimetia/openapi-go-mcp/pkg/runtime"
)

// connect registers tool on a fresh go-sdk server and returns a client
// session talking to it over in-memory transports.
func connect(t *testing.T, tool runtime.Tool, handler runtime.ToolHandler) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	s, adapter := NewServer("test", "0")
	adapter.AddTool(tool, handler)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := s.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("content = %v, want one block", res.Content)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content = %T, want text", res.Content[0])
	}
	return text.Text
}

func TestWire_LargeIntegerArgumentsKeepPrecision(t *testing.T) {
	var got int64
	session := connect(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, req *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			if err := runtime.DecodePathParam(req.Arguments, "id", &got); err != nil {
				return runtime.HandleError(err)
			}
			return runtime.NewToolResultText("ok"), nil
		})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "t",
		Arguments: json.RawMessage(`{"path":{"id":9007199254740993}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || got != 9007199254740993 {
		t.Fatalf("handler saw id %d (result %q), want 9007199254740993", got, resultText(t, res))
	}
}

func TestWire_InvalidInputSchemaRegistersAndErrors(t *testing.T) {
	for _, schema := range []string{``, `{"properties":`, `{"type":"array"}`, `{"type":7}`} {
		var session *mcp.ClientSession
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("schema %q: AddTool panicked: %v", schema, r)
				}
			}()
			session = connect(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(schema)},
				func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
					return runtime.NewToolResultText("handler should not run"), nil
				})
		}()
		list, err := session.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatalf("schema %q: list: %v", schema, err)
		}
		if len(list.Tools) != 1 {
			t.Fatalf("schema %q: tools = %v", schema, list.Tools)
		}
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "t", Arguments: map[string]any{}})
		if err != nil {
			t.Fatalf("schema %q: call: %v", schema, err)
		}
		if !res.IsError || !strings.Contains(resultText(t, res), "input schema") {
			t.Errorf("schema %q: result %q, want an input-schema error", schema, resultText(t, res))
		}
	}
}

func TestWire_MissingRootTypeIsAddedNotReplaced(t *testing.T) {
	session := connect(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(`{"properties":{"a":{"type":"string"}},"required":["a"]}`)},
		func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			return runtime.NewToolResultText("ok"), nil
		})
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	buf, _ := json.Marshal(list.Tools[0].InputSchema)
	if !strings.Contains(string(buf), `"required":["a"]`) || !strings.Contains(string(buf), `"type":"object"`) {
		t.Errorf("advertised schema %s lost its constraints or root type", buf)
	}
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "t", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Error("missing required argument must still fail validation")
	}
}

func TestWire_NilHandlerResultIsEmptySuccess(t *testing.T) {
	session := connect(t, runtime.Tool{Name: "t", RawInputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
			return nil, nil
		})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "t", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("nil handler result produced a protocol error: %v", err)
	}
	if res.IsError || resultText(t, res) != "" {
		t.Errorf("nil handler result = %+v, want empty success", res)
	}
}

func TestWire_InvalidOutputSchemaIsDropped(t *testing.T) {
	session := connect(t, runtime.Tool{
		Name:            "t",
		RawInputSchema:  json.RawMessage(`{"type":"object"}`),
		RawOutputSchema: json.RawMessage(`{"type":`),
	}, func(context.Context, *runtime.CallToolRequest) (*runtime.CallToolResult, error) {
		return runtime.NewToolResultText("ok"), nil
	})
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if list.Tools[0].OutputSchema != nil {
		t.Errorf("malformed output schema advertised: %v", list.Tools[0].OutputSchema)
	}
}
