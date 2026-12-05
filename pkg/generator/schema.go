// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package generator

import (
	"maps"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// SchemaConverter converts kin-openapi schemas into JSON Schema (with $defs
// for named and recursive references). One converter should be instantiated
// per MCP tool schema; converted definitions accumulate in Defs() and must be
// mounted on the resulting root schema under the "$defs" key.
type SchemaConverter struct {
	// OpenAICompat narrows the output to the subset accepted by OpenAI tool
	// calls: $ref/oneOf/anyOf/allOf are flattened, additionalProperties=false
	// is forced on objects.
	OpenAICompat bool

	// usage selects which side of the HTTP exchange the schema describes so
	// readOnly (request) or writeOnly (response) properties can be dropped.
	usage schemaUsage

	defs map[string]any
	// defNames maps every schema hoisted into $defs (by pointer identity) to
	// its assigned $defs key. Two distinct schemas that share a base name
	// (e.g. a local and an external "Error") get distinct keys.
	defNames map[*openapi3.Schema]string
	// usedNames records every $defs key handed out, so name suffixes are
	// assigned deterministically in conversion order.
	usedNames map[string]bool
	// inFlight guards against unbounded recursion: the OpenAI dialect
	// truncates re-entrant conversions, the default dialect hoists anonymous
	// recursive schemas into $defs.
	inFlight map[*openapi3.Schema]string
	// nameByPtr maps component-schema pointers to their component name, so
	// any reference to a named component (direct or via $ref) is hoisted into
	// $defs even if kin-openapi has already inlined the SchemaRef.
	nameByPtr map[*openapi3.Schema]string
}

// schemaUsage records whether a converter lowers a request-side schema, a
// response-side schema, or neither (standalone use).
type schemaUsage int

const (
	usageAny schemaUsage = iota
	// usageInput drops readOnly properties: they are server-assigned and a
	// caller cannot (and must not be asked to) supply them.
	usageInput
	// usageOutput drops writeOnly properties: a server never returns them.
	usageOutput
)

// NewSchemaConverter returns a fresh converter.
func NewSchemaConverter(openAICompat bool) *SchemaConverter {
	return &SchemaConverter{
		OpenAICompat: openAICompat,
		defs:         map[string]any{},
		defNames:     map[*openapi3.Schema]string{},
		usedNames:    map[string]bool{},
		inFlight:     map[*openapi3.Schema]string{},
		nameByPtr:    map[*openapi3.Schema]string{},
	}
}

// Bind pre-registers the spec's component schemas by pointer so subsequent
// Convert calls promote them into $defs even when they are accessed inline
// (kin-openapi resolves $refs eagerly, so the same *openapi3.Schema may be
// reached either via Ref="..." or directly as the value of components.schemas).
//
// When several component entries resolve to the same schema (an alias such
// as `Alias: {$ref: '#/components/schemas/Pet'}`), the entry that defines the
// schema wins over aliases, and ties break by sorted name, so the chosen
// name never depends on map iteration order.
func (c *SchemaConverter) Bind(spec *openapi3.T) {
	if spec == nil || spec.Components == nil {
		return
	}
	names := slices.Sorted(maps.Keys(spec.Components.Schemas))
	for _, aliases := range []bool{false, true} {
		for _, name := range names {
			ref := spec.Components.Schemas[name]
			if ref == nil || ref.Value == nil || (ref.Ref != "") != aliases {
				continue
			}
			if _, taken := c.nameByPtr[ref.Value]; !taken {
				c.nameByPtr[ref.Value] = name
			}
		}
	}
}

// NameByPtr returns the converter's component-name lookup map. Callers must
// not mutate the returned map; pass it to Adopt on another converter to reuse
// the work of Bind.
func (c *SchemaConverter) NameByPtr() map[*openapi3.Schema]string {
	return c.nameByPtr
}

// Adopt installs a pre-built name map (typically from another converter's
// NameByPtr) as this converter's component lookup, skipping the O(N) Bind walk.
// Useful when generating many operations from the same spec.
func (c *SchemaConverter) Adopt(nameByPtr map[*openapi3.Schema]string) {
	if nameByPtr != nil {
		c.nameByPtr = nameByPtr
	}
}

// Defs returns the accumulated named definitions.
func (c *SchemaConverter) Defs() map[string]any { return c.defs }

// Convert returns the JSON Schema representation of ref.
func (c *SchemaConverter) Convert(ref *openapi3.SchemaRef) map[string]any {
	if ref == nil || ref.Value == nil {
		return map[string]any{}
	}
	s := ref.Value

	if c.OpenAICompat {
		// The strict dialect inlines every reference, so a recursive schema
		// would recurse forever. OpenAI-compatible schemas cannot express
		// recursion (no $ref); truncate re-entrant conversions to a
		// permissive object stub with an explanatory description.
		if name, busy := c.inFlight[s]; busy {
			desc := "Recursive schema truncated: the OpenAI-compatible dialect cannot express recursion."
			if name != "" {
				desc = "Recursive reference to " + name + " truncated: the OpenAI-compatible dialect cannot express recursion."
			}
			return map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"description":          desc,
			}
		}
		c.inFlight[s] = c.baseName(ref)
		defer delete(c.inFlight, s)
		return c.convertSchema(s)
	}

	// Every schema is keyed by pointer identity: a schema already hoisted
	// (or being hoisted, for recursive references) is referenced, never
	// re-converted.
	if name, ok := c.defNames[s]; ok {
		return defRef(name)
	}
	if base := c.baseName(ref); base != "" {
		name := c.reserveDefName(base)
		c.defNames[s] = name
		c.defs[name] = c.convertSchema(s)
		return defRef(name)
	}

	// Anonymous schema. It is inlined unless conversion re-enters it (an
	// anonymous recursive schema, e.g. a self-referencing external file
	// whose $ref carries no usable name); then it is hoisted under a
	// synthetic name so the recursion can be expressed with $ref.
	if _, busy := c.inFlight[s]; busy {
		name := c.reserveDefName(syntheticDefName(s))
		c.defNames[s] = name
		return defRef(name)
	}
	c.inFlight[s] = ""
	out := c.convertSchema(s)
	delete(c.inFlight, s)
	if name, ok := c.defNames[s]; ok {
		c.defs[name] = out
		return defRef(name)
	}
	return out
}

// baseName resolves the preferred $defs key for a schema: its component name
// when the pointer registry populated by Bind/Adopt knows it, otherwise a
// name derived from the $ref string. Empty for anonymous schemas. The result
// is sanitised to a JSON-pointer-safe identifier; uniqueness is enforced
// later by reserveDefName.
func (c *SchemaConverter) baseName(ref *openapi3.SchemaRef) string {
	if name := c.nameByPtr[ref.Value]; name != "" {
		return sanitizeDefName(name)
	}
	return sanitizeDefName(refName(ref.Ref))
}

// reserveDefName returns base, or base_2, base_3, … when base is already in
// use by a different schema. Suffixes follow conversion order, which is
// deterministic because every map the converter walks is iterated sorted.
func (c *SchemaConverter) reserveDefName(base string) string {
	name := base
	for i := 2; c.usedNames[name]; i++ {
		name = base + "_" + strconv.Itoa(i)
	}
	c.usedNames[name] = true
	return name
}

// syntheticDefName names an anonymous recursive schema: its sanitised title
// when it has one, otherwise a generic placeholder.
func syntheticDefName(s *openapi3.Schema) string {
	if name := sanitizeDefName(s.Title); name != "" {
		return name
	}
	return "Schema"
}

// defRef returns the {"$ref": "#/$defs/<name>"} pointer for a $defs key,
// escaping the name as a JSON-pointer reference token (RFC 6901).
func defRef(name string) map[string]any {
	return map[string]any{"$ref": defRefPrefix + escapeJSONPointer(name)}
}

const defRefPrefix = "#/$defs/"

// defRefTarget returns the $defs key a {"$ref": "#/$defs/<name>"} pointer
// addresses, or false when the value is not a local $defs reference.
func defRefTarget(ref any) (string, bool) {
	s, ok := ref.(string)
	if !ok || !strings.HasPrefix(s, defRefPrefix) {
		return "", false
	}
	return unescapeJSONPointer(s[len(defRefPrefix):]), true
}

func escapeJSONPointer(token string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(token)
}

func unescapeJSONPointer(token string) string {
	return strings.NewReplacer("~1", "/", "~0", "~").Replace(token)
}

// sanitizeDefName maps a candidate name onto the characters OpenAPI permits
// in component keys ([A-Za-z0-9._-]); everything else becomes "_". Valid
// component names pass through unchanged.
func sanitizeDefName(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		default:
			return '_'
		}
	}, name)
}

func (c *SchemaConverter) convertSchema(s *openapi3.Schema) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	if s.Always != nil {
		// OpenAPI 3.1 boolean schema: `true` accepts anything, `false`
		// accepts nothing.
		if *s.Always {
			return map[string]any{}
		}
		return map[string]any{"not": map[string]any{}}
	}
	out := map[string]any{}

	c.copyTypeAndFormat(s, out)
	c.copyStringConstraints(s, out)
	c.copyNumericConstraints(s, out)
	c.copyArrayConstraints(s, out)
	c.copyObjectConstraints(s, out)
	c.copyDocFields(s, out)
	c.copyConstAndContent(s, out)
	c.copyComposition(s, out)
	c.copyApplicators(s, out)

	if s.Items != nil {
		out["items"] = c.Convert(s.Items)
	}

	if len(s.Properties) > 0 {
		props, _ := out["properties"].(map[string]any)
		if props == nil {
			props = make(map[string]any, len(s.Properties))
		}
		// Sorted so $defs names (and their collision suffixes) are assigned
		// in a stable order.
		for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
			sub := s.Properties[name]
			if c.hidesProperty(sub) {
				continue
			}
			props[name] = c.Convert(sub)
		}
		if len(props) > 0 {
			out["properties"] = props
		} else {
			delete(out, "properties")
		}
	}

	if len(s.Required) > 0 {
		req, _ := out["required"].([]any)
		seen := make(map[string]struct{}, len(req)+len(s.Required))
		for _, value := range req {
			if name, ok := value.(string); ok {
				seen[name] = struct{}{}
			}
		}
		for _, r := range s.Required {
			if _, ok := seen[r]; ok || c.hidesRequired(s, r, map[*openapi3.Schema]bool{}) {
				continue
			}
			req = append(req, r)
			seen[r] = struct{}{}
		}
		if len(req) > 0 {
			out["required"] = req
		}
	}

	c.copyAdditionalProperties(s, out)
	return c.applyNullable(s, out)
}

// hidesProperty reports whether a property is dropped for the converter's
// usage: readOnly properties are not part of a request, writeOnly properties
// are not part of a response.
func (c *SchemaConverter) hidesProperty(ref *openapi3.SchemaRef) bool {
	if ref == nil || ref.Value == nil {
		return false
	}
	switch c.usage {
	case usageInput:
		return ref.Value.ReadOnly
	case usageOutput:
		return ref.Value.WriteOnly
	}
	return false
}

// hidesRequired reports whether a required name refers to a property hidden
// by hidesProperty, declared on s itself or on one of its allOf branches.
func (c *SchemaConverter) hidesRequired(s *openapi3.Schema, name string, seen map[*openapi3.Schema]bool) bool {
	if s == nil || seen[s] || c.usage == usageAny {
		return false
	}
	seen[s] = true
	if prop, ok := s.Properties[name]; ok {
		return c.hidesProperty(prop)
	}
	for _, branch := range s.AllOf {
		if branch != nil && c.hidesRequired(branch.Value, name, seen) {
			return true
		}
	}
	return false
}

// copyAdditionalProperties lowers additionalProperties. The OpenAI strict
// dialect requires additionalProperties=false on every object, so free-form
// maps (additionalProperties true or a schema) and patternProperties cannot
// be represented there: the object is closed and its description says so.
func (c *SchemaConverter) copyAdditionalProperties(s *openapi3.Schema, out map[string]any) {
	if !c.OpenAICompat {
		if s.AdditionalProperties.Has != nil {
			out["additionalProperties"] = *s.AdditionalProperties.Has
		} else if s.AdditionalProperties.Schema != nil {
			out["additionalProperties"] = c.Convert(s.AdditionalProperties.Schema)
		}
		return
	}
	openMap := (s.AdditionalProperties.Has != nil && *s.AdditionalProperties.Has) ||
		s.AdditionalProperties.Schema != nil || len(s.PatternProperties) > 0
	if typeIs(out, "object") || s.AdditionalProperties.Has != nil || s.AdditionalProperties.Schema != nil {
		out["additionalProperties"] = false
	}
	if openMap {
		appendDescription(out, "Free-form map: the OpenAI-compatible dialect requires additionalProperties=false, so keys beyond the declared properties cannot be supplied.")
	}
}

// applyNullable lowers OpenAPI 3.0 `nullable: true`. A schema with a type
// gains "null" in its type list (and enum/const admit null); a schema without
// a type, or one built from composition keywords whose branches would reject
// null, is wrapped as anyOf [schema, {type: null}] in the default dialect.
// The OpenAI dialect has already flattened composition, so it only extends
// type/enum.
func (c *SchemaConverter) applyNullable(s *openapi3.Schema, out map[string]any) map[string]any {
	if !s.Nullable {
		return out
	}
	composed := len(s.AllOf) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0
	_, hasType := out["type"]
	_, hasEnum := out["enum"]
	if c.OpenAICompat || (!composed && (hasType || hasEnum)) {
		addNullToSchema(out)
		return out
	}
	return wrapNullable(out)
}

// addNullToSchema widens a typed schema to also accept null: "null" joins the
// type list, enum gains a null member, and const becomes a two-value enum.
// A schema without type/enum/const is left alone (it already accepts null).
func addNullToSchema(schema map[string]any) {
	switch typ := schema["type"].(type) {
	case string:
		if typ != "null" {
			schema["type"] = []any{typ, "null"}
		}
	case []any:
		if !slices.Contains(typ, any("null")) {
			schema["type"] = append(typ, "null")
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		if !slices.Contains(enum, nil) {
			schema["enum"] = append(enum, nil)
		}
	} else if constant, ok := schema["const"]; ok && constant != nil {
		delete(schema, "const")
		schema["enum"] = []any{constant, nil}
	}
}

// annotationKeys are JSON Schema keywords that never constrain an instance.
// wrapNullable lifts them onto the wrapper so they stay visible.
var annotationKeys = []string{"title", "description", "default", "examples", "deprecated", "readOnly", "writeOnly", "$comment"}

// wrapNullable returns anyOf [schema, {type: null}], lifting annotations onto
// the wrapper. A schema with no constraining keywords already accepts null
// and is returned unchanged.
func wrapNullable(schema map[string]any) map[string]any {
	inner := make(map[string]any, len(schema))
	wrapper := map[string]any{}
	for k, v := range schema {
		if slices.Contains(annotationKeys, k) {
			wrapper[k] = v
			continue
		}
		inner[k] = v
	}
	if len(inner) == 0 {
		return schema
	}
	wrapper["anyOf"] = []any{inner, map[string]any{"type": "null"}}
	return wrapper
}

func (c *SchemaConverter) copyTypeAndFormat(s *openapi3.Schema, out map[string]any) {
	types := normaliseTypes(s.Type)
	if len(types) == 0 {
		// OpenAPI specs commonly omit `type: object` / `type: array` when other
		// keywords imply it. JSON Schema validators differ on whether they
		// infer — be explicit so the MCP client sees a complete schema.
		switch {
		case len(s.Properties) > 0 || s.AdditionalProperties.Has != nil || s.AdditionalProperties.Schema != nil || s.MinProps > 0 || s.MaxProps != nil:
			types = []string{"object"}
		case s.Items != nil || s.MinItems > 0 || s.MaxItems != nil || s.UniqueItems:
			types = []string{"array"}
		}
	}
	switch len(types) {
	case 0:
	case 1:
		out["type"] = types[0]
	default:
		ts := make([]any, len(types))
		for i, t := range types {
			ts[i] = t
		}
		out["type"] = ts
	}
	if s.Format != "" {
		out["format"] = s.Format
	}
}

func (c *SchemaConverter) copyStringConstraints(s *openapi3.Schema, out map[string]any) {
	if s.MinLength > 0 {
		out["minLength"] = s.MinLength
	}
	if s.MaxLength != nil {
		out["maxLength"] = *s.MaxLength
	}
	if s.Pattern != "" {
		out["pattern"] = s.Pattern
	}
	if len(s.Enum) > 0 {
		out["enum"] = append([]any(nil), s.Enum...)
	}
}

func (c *SchemaConverter) copyNumericConstraints(s *openapi3.Schema, out map[string]any) {
	if s.Min != nil {
		if s.ExclusiveMin.IsTrue() {
			out["exclusiveMinimum"] = *s.Min
		} else {
			out["minimum"] = *s.Min
			if s.ExclusiveMin.Value != nil {
				out["exclusiveMinimum"] = *s.ExclusiveMin.Value
			}
		}
	} else if s.ExclusiveMin.Value != nil {
		out["exclusiveMinimum"] = *s.ExclusiveMin.Value
	}
	if s.Max != nil {
		if s.ExclusiveMax.IsTrue() {
			out["exclusiveMaximum"] = *s.Max
		} else {
			out["maximum"] = *s.Max
			if s.ExclusiveMax.Value != nil {
				out["exclusiveMaximum"] = *s.ExclusiveMax.Value
			}
		}
	} else if s.ExclusiveMax.Value != nil {
		out["exclusiveMaximum"] = *s.ExclusiveMax.Value
	}
	if s.MultipleOf != nil {
		out["multipleOf"] = *s.MultipleOf
	}
}

func (c *SchemaConverter) copyArrayConstraints(s *openapi3.Schema, out map[string]any) {
	if s.MinItems > 0 {
		out["minItems"] = s.MinItems
	}
	if s.MaxItems != nil {
		out["maxItems"] = *s.MaxItems
	}
	if s.UniqueItems {
		out["uniqueItems"] = true
	}
}

func (c *SchemaConverter) copyObjectConstraints(s *openapi3.Schema, out map[string]any) {
	if s.MinProps > 0 {
		out["minProperties"] = s.MinProps
	}
	if s.MaxProps != nil {
		out["maxProperties"] = *s.MaxProps
	}
}

func (c *SchemaConverter) copyDocFields(s *openapi3.Schema, out map[string]any) {
	if s.Title != "" {
		out["title"] = s.Title
	}
	if s.Description != "" {
		out["description"] = s.Description
	}
	if s.Default != nil {
		out["default"] = s.Default
	}
	// OpenAPI 3.0 `example` and OpenAPI 3.1 `examples` both lower to the
	// JSON Schema `examples` array.
	var examples []any
	if s.Example != nil {
		examples = append(examples, s.Example)
	}
	examples = append(examples, s.Examples...)
	if len(examples) > 0 {
		out["examples"] = examples
	}
	if s.Deprecated {
		out["deprecated"] = true
	}
	if s.ReadOnly {
		out["readOnly"] = true
	}
	if s.WriteOnly {
		out["writeOnly"] = true
	}
}

// copyConstAndContent lowers the OpenAPI 3.1 `const` and content-annotation
// keywords. The OpenAI dialect has no `const`, so it becomes a single-value
// enum there; contentSchema (an applicator) is default-dialect only.
func (c *SchemaConverter) copyConstAndContent(s *openapi3.Schema, out map[string]any) {
	if s.Const != nil {
		if !c.OpenAICompat {
			out["const"] = s.Const
		} else if _, hasEnum := out["enum"]; !hasEnum {
			out["enum"] = []any{s.Const}
		}
	}
	if s.ContentMediaType != "" {
		out["contentMediaType"] = s.ContentMediaType
	}
	if s.ContentEncoding != "" {
		out["contentEncoding"] = s.ContentEncoding
	}
	if s.ContentSchema != nil && !c.OpenAICompat {
		out["contentSchema"] = c.Convert(s.ContentSchema)
	}
}

// copyApplicators lowers the OpenAPI 3.1 (JSON Schema 2020-12) applicator
// and validation keywords that have no OpenAPI 3.0 equivalent: prefixItems,
// contains/minContains/maxContains, patternProperties, dependentSchemas,
// dependentRequired, propertyNames, unevaluatedItems/unevaluatedProperties
// and if/then/else. The OpenAI strict dialect supports none of them, so they
// are dropped there (patternProperties is noted by copyAdditionalProperties).
func (c *SchemaConverter) copyApplicators(s *openapi3.Schema, out map[string]any) {
	if c.OpenAICompat {
		return
	}
	if len(s.PrefixItems) > 0 {
		out["prefixItems"] = c.convertList(s.PrefixItems)
	}
	if s.Contains != nil {
		out["contains"] = c.Convert(s.Contains)
	}
	if s.MinContains != nil {
		out["minContains"] = *s.MinContains
	}
	if s.MaxContains != nil {
		out["maxContains"] = *s.MaxContains
	}
	if len(s.PatternProperties) > 0 {
		out["patternProperties"] = c.convertSchemas(s.PatternProperties)
	}
	if len(s.DependentSchemas) > 0 {
		out["dependentSchemas"] = c.convertSchemas(s.DependentSchemas)
	}
	if len(s.DependentRequired) > 0 {
		deps := make(map[string]any, len(s.DependentRequired))
		for name, required := range s.DependentRequired {
			list := make([]any, len(required))
			for i, r := range required {
				list[i] = r
			}
			deps[name] = list
		}
		out["dependentRequired"] = deps
	}
	if s.PropertyNames != nil {
		out["propertyNames"] = c.Convert(s.PropertyNames)
	}
	if v, ok := c.convertBoolSchema(s.UnevaluatedItems); ok {
		out["unevaluatedItems"] = v
	}
	if v, ok := c.convertBoolSchema(s.UnevaluatedProperties); ok {
		out["unevaluatedProperties"] = v
	}
	if s.If != nil {
		out["if"] = c.Convert(s.If)
	}
	if s.Then != nil {
		out["then"] = c.Convert(s.Then)
	}
	if s.Else != nil {
		out["else"] = c.Convert(s.Else)
	}
}

// convertSchemas converts a keyword whose value maps names to schemas,
// iterating in sorted order so $defs naming stays deterministic.
func (c *SchemaConverter) convertSchemas(in openapi3.Schemas) map[string]any {
	out := make(map[string]any, len(in))
	for _, name := range slices.Sorted(maps.Keys(in)) {
		out[name] = c.Convert(in[name])
	}
	return out
}

func (c *SchemaConverter) convertBoolSchema(b openapi3.BoolSchema) (any, bool) {
	if b.Has != nil {
		return *b.Has, true
	}
	if b.Schema != nil {
		return c.Convert(b.Schema), true
	}
	return nil, false
}

func (c *SchemaConverter) copyComposition(s *openapi3.Schema, out map[string]any) {
	if c.OpenAICompat {
		// Flatten: take the first branch of oneOf/anyOf if present and fold its
		// fields into out. allOf entries are merged shallowly.
		switch {
		case len(s.AnyOf) > 0:
			c.mergeInto(out, c.Convert(s.AnyOf[0]))
		case len(s.OneOf) > 0:
			c.mergeInto(out, c.Convert(s.OneOf[0]))
		}
		for _, branch := range s.AllOf {
			c.mergeInto(out, c.Convert(branch))
		}
		appendDiscriminatorHint(s, out)
		return
	}
	if len(s.OneOf) > 0 {
		out["oneOf"] = c.convertList(s.OneOf)
	}
	if len(s.AnyOf) > 0 {
		out["anyOf"] = c.convertList(s.AnyOf)
	}
	if len(s.AllOf) > 0 {
		out["allOf"] = c.convertList(s.AllOf)
	}
	if s.Not != nil {
		out["not"] = c.Convert(s.Not)
	}
	appendDiscriminatorHint(s, out)
}

// appendDiscriminatorHint surfaces OpenAPI's `discriminator` semantics (which
// JSON Schema has no native equivalent for) as plain text in the schema's
// description. The hint names the discriminator property and, when a mapping
// table is present, lists the legal values in sorted order so callers can
// pick the right branch even without seeing the original spec.
func appendDiscriminatorHint(s *openapi3.Schema, out map[string]any) {
	if s.Discriminator == nil || s.Discriminator.PropertyName == "" {
		return
	}
	parts := []string{"Discriminator: " + s.Discriminator.PropertyName}
	if len(s.Discriminator.Mapping) > 0 {
		keys := make([]string, 0, len(s.Discriminator.Mapping))
		for k := range s.Discriminator.Mapping {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts = append(parts, "Values: "+strings.Join(keys, ", "))
	}
	appendDescription(out, strings.Join(parts, ". ")+".")
}

// appendDescription appends text to the schema's description under the
// "\n\n" separator convention, or sets it when no description exists (or it
// isn't a string).
func appendDescription(out map[string]any, text string) {
	if existing, ok := out["description"].(string); ok && existing != "" {
		out["description"] = existing + "\n\n" + text
		return
	}
	out["description"] = text
}

func (c *SchemaConverter) convertList(refs openapi3.SchemaRefs) []any {
	out := make([]any, len(refs))
	for i, r := range refs {
		out[i] = c.Convert(r)
	}
	return out
}

func (c *SchemaConverter) mergeInto(dst, src map[string]any) {
	for k, v := range src {
		if _, exists := dst[k]; exists && k == "properties" {
			if dstProps, ok1 := dst["properties"].(map[string]any); ok1 {
				if srcProps, ok2 := v.(map[string]any); ok2 {
					for pn, pv := range srcProps {
						dstProps[pn] = pv
					}
					continue
				}
			}
		}
		if _, exists := dst[k]; !exists {
			dst[k] = v
		}
	}
}

// refName derives a readable (unsanitised) name from a $ref string. For a
// fragment reference the conventional container prefix
// (components/schemas, definitions, $defs) is stripped and the remaining
// unescaped pointer tokens are joined with "_", so
// "./common.yaml#/components/schemas/Error" yields "Error" and
// "#/components/schemas/Pet/properties/owner" yields "Pet_properties_owner".
// A whole-document reference ("node.yaml") yields the file stem. Empty when
// ref is empty or names the document root ("#").
func refName(ref string) string {
	if ref == "" {
		return ""
	}
	file, fragment, hasFragment := strings.Cut(ref, "#")
	if hasFragment && strings.Trim(fragment, "/") != "" {
		fragment = strings.TrimPrefix(fragment, "/")
		for _, prefix := range []string{"components/schemas/", "definitions/", "$defs/"} {
			if strings.HasPrefix(fragment, prefix) {
				fragment = fragment[len(prefix):]
				break
			}
		}
		tokens := strings.Split(strings.Trim(fragment, "/"), "/")
		for i, token := range tokens {
			tokens[i] = unescapeJSONPointer(token)
		}
		return strings.Join(tokens, "_")
	}
	if file == "" {
		return ""
	}
	if i := strings.IndexAny(file, "?"); i >= 0 {
		file = file[:i]
	}
	base := path.Base(file)
	return strings.TrimSuffix(base, path.Ext(base))
}

func normaliseTypes(t *openapi3.Types) []string {
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(*t))
	for _, v := range *t {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func typeIs(out map[string]any, want string) bool {
	t, ok := out["type"]
	if !ok {
		return false
	}
	if s, ok := t.(string); ok {
		return s == want
	}
	if arr, ok := t.([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}
