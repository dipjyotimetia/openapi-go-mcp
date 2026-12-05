// Copyright 2026 Dipjyoti Metia.
// Portions copyright 2025 Redpanda Data, Inc. (Option/ExtraProperty pattern
// adapted from redpanda-data/protoc-gen-go-mcp, Apache-2.0).
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"
)

// Option configures tool registration.
type Option func(*Config)

// Config is the resolved set of registration options. Generated code creates
// one with NewConfig, applies user Options to it, then passes it to
// ApplyConfig for each tool.
type Config struct {
	ExtraProperties []ExtraProperty
	NamePrefix      string
	// HTTPClient is an optional shared *http.Client. When non-nil, generated
	// handlers may use it to honour user-supplied timeouts, transports, and
	// connection pools. Wiring is the caller's responsibility — the runtime
	// only stores the value so user code can read it.
	HTTPClient *http.Client
	// RequestTimeout, when non-zero, is the per-request deadline generated
	// handlers should apply via context.WithTimeout before delegating to the
	// upstream oapi-codegen client. Zero means "no per-request timeout".
	RequestTimeout time.Duration
	// MaxResponseBytes bounds an upstream response before it is transformed
	// into an MCP result. Zero uses DefaultMaxResponseBytes.
	MaxResponseBytes int64
	// MTLSConfigured is true only when HTTPClient was intentionally configured
	// for client-certificate authentication. It keeps OpenAPI mutualTLS schemes
	// fail-closed instead of treating any custom HTTP client as proof of mTLS.
	MTLSConfigured bool
	// AllowInsecureAuth permits credentials on an HTTP upstream. It is intended
	// only for isolated local development; production defaults to HTTPS-only.
	AllowInsecureAuth bool
	// ServerVariables holds substitutions for OpenAPI `servers[*].variables`
	// templated URLs (e.g. {scheme}, {host}). Generated code may read this
	// when constructing the upstream client base URL. Empty == use whatever
	// default the spec declared.
	ServerVariables map[string]string
	// RequestAuthProvider signs requests for security schemes whose credential
	// acquisition is deployment-specific (for example OIDC workload identity
	// or AWS SigV4). Generated proxy handlers invoke it only when the OpenAPI
	// operation selects such a scheme, and fail closed when it is absent.
	RequestAuthProvider RequestAuthProvider
}

// ExtraProperty defines an additional schema property to add to every tool's
// input schema. The decoded value is placed on the request context via
// ContextKey so handlers can read it.
//
// Type controls the JSON Schema "type" emitted for the property. Supported
// values: "string" (default), "number", "integer", "boolean". An empty Type
// is treated as "string" for backwards compatibility.
type ExtraProperty struct {
	Name        string
	Description string
	Required    bool
	ContextKey  any
	Type        string
}

// NewConfig returns a Config with default values.
func NewConfig() *Config { return &Config{} }

// WithNamePrefix prepends "<prefix>_" to every tool name at registration time.
// Useful when the same service is registered multiple times under different
// names (e.g. two instances of the same API behind different base URLs).
func WithNamePrefix(prefix string) Option {
	return func(c *Config) {
		c.NamePrefix = prefix
	}
}

// WithExtraProperties adds extra properties to every tool schema. At call
// time the values are extracted from request arguments and placed on the
// handler's context. Each property may declare its JSON Schema type via
// ExtraProperty.Type; an empty Type means "string".
func WithExtraProperties(properties ...ExtraProperty) Option {
	return func(c *Config) {
		c.ExtraProperties = append(c.ExtraProperties, properties...)
	}
}

// WithHTTPClient stores a shared *http.Client on the Config. Generated code
// may consult cfg.HTTPClient when constructing the upstream oapi-codegen
// client so user-supplied transports, timeouts, and connection pools apply.
func WithHTTPClient(c *http.Client) Option {
	return func(cfg *Config) {
		cfg.HTTPClient = c
	}
}

// WithMTLSHTTPClient configures an HTTP client that already enforces mTLS.
// Callers can construct it with HTTPClientWithMTLS. Generated mTLS scaffolds
// use this option so an OpenAPI mutualTLS requirement cannot silently fall
// back to an ordinary custom HTTP client.
func WithMTLSHTTPClient(c *http.Client) Option {
	return func(cfg *Config) {
		cfg.HTTPClient = c
		cfg.MTLSConfigured = c != nil
	}
}

// WithAllowInsecureAuth permits authenticated requests to an HTTP upstream.
// Use only for local development; the default rejects credential-bearing
// requests unless their final URL uses HTTPS.
func WithAllowInsecureAuth() Option {
	return func(cfg *Config) {
		cfg.AllowInsecureAuth = true
	}
}

// WithRequestTimeout sets a per-tool-call request deadline. Generated
// handlers may wrap the inbound context with context.WithTimeout(d) before
// delegating to the upstream client.
func WithRequestTimeout(d time.Duration) Option {
	return func(cfg *Config) {
		cfg.RequestTimeout = d
	}
}

// WithMaxResponseBytes bounds the upstream response size accepted by generated
// and dynamic proxy handlers. Values less than one use DefaultMaxResponseBytes.
func WithMaxResponseBytes(n int64) Option {
	return func(cfg *Config) {
		cfg.MaxResponseBytes = n
	}
}

// WithServerVariables records substitutions for OpenAPI server URL templates.
// Generated code reads cfg.ServerVariables when computing the upstream base
// URL — e.g. for `https://{host}/{basePath}` the caller might pass
// {"host":"api.example.com","basePath":"v1"}.
func WithServerVariables(vars map[string]string) Option {
	return func(cfg *Config) {
		if cfg.ServerVariables == nil {
			cfg.ServerVariables = map[string]string{}
		}
		maps.Copy(cfg.ServerVariables, vars)
	}
}

// WithRequestAuthProvider configures a custom request signer for generated
// proxy operations that declare an OpenID Connect or custom HTTP auth scheme.
func WithRequestAuthProvider(provider RequestAuthProvider) Option {
	return func(cfg *Config) {
		cfg.RequestAuthProvider = provider
	}
}

// ApplyConfig applies prefix and extra-property transformations to a tool and
// returns the modified copy.
func ApplyConfig(tool Tool, cfg *Config) Tool {
	if cfg == nil {
		return tool
	}
	if cfg.NamePrefix != "" {
		tool.Name = portableToolName(cfg.NamePrefix + "_" + tool.Name)
	}
	if len(cfg.ExtraProperties) > 0 {
		tool = AddExtraPropertiesToTool(tool, cfg.ExtraProperties)
	}
	return tool
}

// portableToolName keeps runtime-composed names within the strictest common
// provider limit without changing ordinary names. The hash protects distinct
// long names while the tail keeps the operation recognizable.
func portableToolName(name string) string {
	var clean strings.Builder
	for _, r := range name {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			clean.WriteRune(r)
		} else {
			clean.WriteByte('_')
		}
	}
	name = clean.String()
	if name == "" || !isASCIILetter(name[0]) {
		name = "t_" + name
	}
	if len(name) <= 64 {
		return name
	}
	digest := sha256.Sum256([]byte(name))
	prefix := "t" + fmt.Sprintf("%x", digest[:])[:9]
	return prefix + "_" + name[len(name)-(64-len(prefix)-1):]
}

func isASCIILetter(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

// AddExtraPropertiesToTool modifies a tool's schema to include the given
// extra properties. Each extra property is added under "properties" with the
// type declared on ExtraProperty.Type (defaulting to "string").
//
// Conflicts are skipped rather than overwritten: an extra property whose name
// the schema already declares, a later duplicate within properties, or a
// reserved argument-group name (see IsReservedArgumentName) leaves the
// schema's existing definition and "required" list untouched.
//
// Schemas that are malformed (not valid JSON, root not an object, or where
// "properties" / "required" carry unexpected types) are returned unchanged.
// This keeps tool registration resilient: a bad extra-property declaration
// disables the augmentation rather than panicking at server start.
func AddExtraPropertiesToTool(tool Tool, properties []ExtraProperty) Tool {
	if len(properties) == 0 {
		return tool
	}

	// UseNumber keeps numeric keywords (maximum, enum values, defaults)
	// byte-exact through the decode/re-encode round trip.
	dec := json.NewDecoder(bytes.NewReader(tool.RawInputSchema))
	dec.UseNumber()
	var schema map[string]any
	if err := dec.Decode(&schema); err != nil {
		return tool
	}
	if schema == nil {
		return tool
	}

	props, ok := schema["properties"].(map[string]any)
	if !ok {
		// If "properties" exists but isn't an object we refuse to overwrite
		// it — that would silently discard whatever schema the user authored.
		if _, exists := schema["properties"]; exists {
			return tool
		}
		props = make(map[string]any)
		schema["properties"] = props
	}

	var required []any
	switch r := schema["required"].(type) {
	case nil:
	case []any:
		required = r
	default:
		return tool
	}

	inRequired := make(map[string]bool, len(required))
	for _, r := range required {
		if name, isString := r.(string); isString {
			inRequired[name] = true
		}
	}
	for _, p := range properties {
		// Never shadow what the operation already declares (or an earlier
		// extra property of the same name), and never claim a reserved
		// argument group: the first declaration wins, deterministically.
		if _, exists := props[p.Name]; exists || p.Name == "" || IsReservedArgumentName(p.Name) {
			continue
		}
		t := p.Type
		switch t {
		case "string", "number", "integer", "boolean":
		default:
			t = "string"
		}
		var entry map[string]any
		if tool.StrictInputSchema && !p.Required {
			entry = map[string]any{"type": []any{t, "null"}}
		} else {
			entry = map[string]any{"type": t}
		}
		if p.Description != "" {
			entry["description"] = p.Description
		}
		props[p.Name] = entry
		if (p.Required || tool.StrictInputSchema) && !inRequired[p.Name] {
			required = append(required, p.Name)
			inRequired[p.Name] = true
		}
	}
	if len(required) > 0 {
		schema["required"] = required
	}

	modified, err := json.Marshal(schema)
	if err != nil {
		return tool
	}
	out := tool
	out.RawInputSchema = modified
	return out
}

// ExtractExtraProperty pulls the value of an extra property out of args
// (removing it so generated body/path decoders don't see it). Returns the
// string value and a bool indicating whether the property was present.
func ExtractExtraProperty(args map[string]any, name string) (string, bool) {
	v, ok := ExtractExtraPropertyValue(args, name)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	return s, true
}

// ExtractExtraPropertyValue pulls the raw value of an extra property out of
// args, removing it so generated body/path decoders don't see it.
func ExtractExtraPropertyValue(args map[string]any, name string) (any, bool) {
	v, ok := args[name]
	if !ok {
		return nil, false
	}
	delete(args, name)
	return v, true
}

// reservedArgumentNames are the top-level argument groups generated input
// schemas use. Extra properties with these names are ignored so they can
// never displace (or steal at call time) an operation's real parameters.
var reservedArgumentNames = map[string]struct{}{
	"path": {}, "query": {}, "header": {}, "cookie": {}, "body": {},
}

// IsReservedArgumentName reports whether name is one of the top-level
// argument groups (path, query, header, cookie, body) that generated tools
// reserve. Extra properties with such names are ignored.
func IsReservedArgumentName(name string) bool {
	_, reserved := reservedArgumentNames[name]
	return reserved
}

// ApplyExtraPropertiesToContext removes configured extra properties from args
// and stores present values on ctx under their ContextKey. Properties without
// a ContextKey are still removed so they don't leak into generated decoders.
// Reserved argument-group names are never extracted.
//
// args is modified in place. The adapters hand every handler a freshly
// decoded map, so this never reaches the SDK's request value; callers that
// need to keep their map intact should use SplitExtraProperties.
func ApplyExtraPropertiesToContext(ctx context.Context, args map[string]any, properties []ExtraProperty) context.Context {
	for _, p := range properties {
		if IsReservedArgumentName(p.Name) {
			continue
		}
		v, ok := ExtractExtraPropertyValue(args, p.Name)
		if !ok || p.ContextKey == nil {
			continue
		}
		// Adapters decode numbers as json.Number to keep integer precision.
		// Extra properties have always reached the context as float64, so
		// keep that contract for "number" / "integer" properties.
		if n, isNumber := v.(json.Number); isNumber {
			if f, err := n.Float64(); err == nil {
				v = f
			}
		}
		ctx = context.WithValue(ctx, p.ContextKey, v)
	}
	return ctx
}

// SplitExtraProperties is the non-mutating form of
// ApplyExtraPropertiesToContext: it returns the derived context and a shallow
// copy of args without the extra properties, leaving args itself untouched.
func SplitExtraProperties(ctx context.Context, args map[string]any, properties []ExtraProperty) (context.Context, map[string]any) {
	rest := maps.Clone(args)
	if rest == nil {
		rest = map[string]any{}
	}
	return ApplyExtraPropertiesToContext(ctx, rest, properties), rest
}
