// Copyright 2026 Dipjyoti Metia.
// Portions copyright 2025 Redpanda Data, Inc. (adapter shape adapted from
// redpanda-data/protoc-gen-go-mcp, Apache-2.0).
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

// Package gosdk adapts the official modelcontextprotocol/go-sdk to the
// MCP-library-agnostic runtime.MCPServer interface.
package gosdk

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dipjyotimetia/openapi-go-mcp/pkg/runtime"
)

type adapter struct {
	s *mcp.Server
}

// Wrap exposes an existing *mcp.Server as a runtime.MCPServer.
func Wrap(s *mcp.Server) runtime.MCPServer { return &adapter{s: s} }

// NewServer creates a new go-sdk Server and returns it alongside the
// runtime.MCPServer adapter. Use the raw *mcp.Server for transport setup
// (e.g. s.Run with mcp.StdioTransport) and the adapter for tool registration.
func NewServer(name, version string) (*mcp.Server, runtime.MCPServer) {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    name,
		Version: version,
	}, nil)
	return s, Wrap(s)
}

func (a *adapter) AddTool(tool runtime.Tool, handler runtime.ToolHandler) {
	validator := runtime.CompileInputValidator(tool.RawInputSchema)
	mt := &mcp.Tool{
		Name:        tool.Name,
		Description: tool.Description,
		// The advertised schema is the raw one unless it is unusable, in
		// which case {"type":"object"} stands in: go-sdk panics on a root
		// without type object, while the validator still turns every call
		// into an invalid_input_schema IsError result (mark3labs parity).
		InputSchema: validator.AdvertisedSchema(),
	}
	if out := runtime.AdvertisedOutputSchema(tool.RawOutputSchema); out != nil {
		mt.OutputSchema = out
	}
	if ann := tool.Annotations; ann != nil {
		mt.Annotations = &mcp.ToolAnnotations{
			Title:           ann.Title,
			ReadOnlyHint:    ann.ReadOnlyHint,
			IdempotentHint:  ann.IdempotentHint,
			DestructiveHint: ann.DestructiveHint,
			OpenWorldHint:   ann.OpenWorldHint,
		}
	}

	a.s.AddTool(mt, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return callTool(ctx, validator, handler, req.Params.Arguments)
	})
}

func callTool(ctx context.Context, validator *runtime.InputValidator, handler runtime.ToolHandler, rawArguments []byte) (*mcp.CallToolResult, error) {
	args, err := runtime.DecodeArguments(rawArguments)
	if err != nil {
		// Mirror the mark3labs path: malformed input becomes an
		// IsError tool result so the LLM can self-correct instead of
		// the transport surfacing a protocol error the client may not
		// surface back.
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
		// Same as the mark3labs adapter: a handler that reports neither a
		// result nor an error produced an empty success.
		result = &runtime.CallToolResult{}
	}
	return toMCPResult(result), nil
}

func toMCPResult(result *runtime.CallToolResult) *mcp.CallToolResult {
	if result == nil {
		return nil
	}
	// A set MediaKind wins over Text for the content block: media results
	// carry the payload natively so clients can render it, and the runtime
	// never populates both.
	var content []mcp.Content
	switch result.MediaKind {
	case runtime.MediaImage:
		content = []mcp.Content{&mcp.ImageContent{Data: result.Binary, MIMEType: result.MIMEType}}
	case runtime.MediaAudio:
		content = []mcp.Content{&mcp.AudioContent{Data: result.Binary, MIMEType: result.MIMEType}}
	case runtime.MediaResource:
		content = []mcp.Content{&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: result.ResourceURI, MIMEType: result.MIMEType, Blob: result.Binary}}}
	default:
		content = []mcp.Content{&mcp.TextContent{Text: result.Text}}
	}
	out := &mcp.CallToolResult{
		Content:           content,
		StructuredContent: result.StructuredContent,
		IsError:           result.IsError,
	}
	if meta := runtime.BuildHTTPMeta(result); meta != nil {
		out.Meta = mcp.Meta{
			runtime.HTTPMetaKey: meta,
		}
	}
	return out
}
