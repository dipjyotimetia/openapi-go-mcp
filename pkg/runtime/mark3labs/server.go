// Copyright 2026 Dipjyoti Metia.
// Portions copyright 2025 Redpanda Data, Inc. (adapter shape adapted from
// redpanda-data/protoc-gen-go-mcp, Apache-2.0).
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

// Package mark3labs adapts mark3labs/mcp-go to the MCP-library-agnostic
// runtime.MCPServer interface so generated code can target it interchangeably
// with the official go-sdk.
package mark3labs

import (
	"context"
	"encoding/base64"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/dipjyotimetia/openapi-go-mcp/pkg/runtime"
)

type adapter struct {
	s *mcpserver.MCPServer
}

// Wrap exposes an existing *mcpserver.MCPServer as a runtime.MCPServer.
func Wrap(s *mcpserver.MCPServer) runtime.MCPServer { return &adapter{s: s} }

// NewServer creates a new mark3labs MCPServer and returns it alongside the
// runtime.MCPServer adapter. Use the raw *mcpserver.MCPServer for transport
// setup (e.g. server.ServeStdio) and the adapter for tool registration.
func NewServer(name, version string, opts ...mcpserver.ServerOption) (*mcpserver.MCPServer, runtime.MCPServer) {
	s := mcpserver.NewMCPServer(name, version, opts...)
	return s, Wrap(s)
}

func (a *adapter) AddTool(tool runtime.Tool, handler runtime.ToolHandler) {
	validator := runtime.CompileInputValidator(tool.RawInputSchema)
	mcpTool := mcp.Tool{
		Name:        tool.Name,
		Description: tool.Description,
		// See runtime.InputValidator.AdvertisedSchema: unusable schemas are
		// published as {"type":"object"} (keeping tools/list serialisable)
		// and every call fails with invalid_input_schema, as with gosdk.
		RawInputSchema:  validator.AdvertisedSchema(),
		RawOutputSchema: runtime.AdvertisedOutputSchema(tool.RawOutputSchema),
	}
	if ann := tool.Annotations; ann != nil {
		converted := mcp.ToolAnnotation{
			Title:           ann.Title,
			DestructiveHint: ann.DestructiveHint,
			OpenWorldHint:   ann.OpenWorldHint,
		}
		// mark3labs models every hint as *bool; the protocol default for
		// these two is false, so only an explicit true needs a pointer.
		if ann.ReadOnlyHint {
			converted.ReadOnlyHint = runtime.BoolPtr(true)
		}
		if ann.IdempotentHint {
			converted.IdempotentHint = runtime.BoolPtr(true)
		}
		mcpTool.Annotations = converted
	}
	a.s.AddTool(mcpTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// GetRawArguments returns the original JSON bytes for JSON-RPC
		// requests. Decoding those (rather than the float64-based map
		// mark3labs builds) keeps large integers exact.
		return callTool(ctx, validator, handler, req.GetRawArguments())
	})
}

func callTool(ctx context.Context, validator *runtime.InputValidator, handler runtime.ToolHandler, rawArguments any) (*mcp.CallToolResult, error) {
	// rawArguments is json.RawMessage for JSON-RPC requests and falls back
	// to the decoded Arguments value (usually map[string]any) for in-process
	// callers. Route through runtime.DecodeArguments so malformed or exotic
	// inputs yield the same IsError result the gosdk adapter produces.
	args, err := runtime.DecodeArguments(rawArguments)
	if err != nil {
		toolResult, _ := runtime.HandleError(err)
		return toMCPResult(toolResult), nil
	}
	if err := validator.Validate(args); err != nil {
		toolResult, _ := runtime.HandleError(err)
		return toMCPResult(toolResult), nil
	}

	result, err := handler(ctx, &runtime.CallToolRequest{Arguments: args})
	if err != nil {
		return nil, err
	}
	if result == nil {
		// mark3labs turns a nil result into a JSON-RPC internal error; map
		// it to an empty success, matching the gosdk adapter.
		result = &runtime.CallToolResult{}
	}
	return toMCPResult(result), nil
}

func toMCPResult(result *runtime.CallToolResult) *mcp.CallToolResult {
	if result == nil {
		return nil
	}
	// A set MediaKind wins over Text for the content block. The content slice
	// is built directly instead of via mcp.NewToolResultImage/Audio, which
	// prepend an extra empty text block and would break wire parity with the
	// gosdk adapter. mark3labs wants base64 strings where gosdk wants raw
	// bytes, so encode here. IsError is set manually for the same reason.
	var res *mcp.CallToolResult
	switch result.MediaKind {
	case runtime.MediaImage, runtime.MediaAudio:
		data := base64.StdEncoding.EncodeToString(result.Binary)
		var block mcp.Content
		if result.MediaKind == runtime.MediaImage {
			block = mcp.ImageContent{Type: "image", Data: data, MIMEType: result.MIMEType}
		} else {
			block = mcp.AudioContent{Type: "audio", Data: data, MIMEType: result.MIMEType}
		}
		res = &mcp.CallToolResult{Content: []mcp.Content{block}, IsError: result.IsError}
	case runtime.MediaResource:
		block := mcp.EmbeddedResource{
			Type:     "resource",
			Resource: mcp.BlobResourceContents{URI: result.ResourceURI, MIMEType: result.MIMEType, Blob: base64.StdEncoding.EncodeToString(result.Binary)},
		}
		res = &mcp.CallToolResult{Content: []mcp.Content{block}, IsError: result.IsError}
	default:
		if result.IsError {
			res = mcp.NewToolResultError(result.Text)
		} else {
			res = mcp.NewToolResultText(result.Text)
		}
	}
	res.StructuredContent = result.StructuredContent
	if meta := runtime.BuildHTTPMeta(result); meta != nil {
		res.Meta = &mcp.Meta{
			AdditionalFields: map[string]any{
				runtime.HTTPMetaKey: meta,
			},
		}
	}
	return res
}
