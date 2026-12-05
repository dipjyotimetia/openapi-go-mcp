// Copyright 2026 Dipjyoti Metia.
// Portions copyright oapi-codegen contributors (ToCamelCase, typeNamePrefix,
// SchemaNameToTypeName, PathToTypeName, mediaTypeToCamelCase and
// generateDefaultOperationID ported from oapi-codegen v2.9.0
// pkg/codegen, Apache-2.0).
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package generator

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The helpers in this file reproduce, byte for byte, how oapi-codegen v2
// (with its default ToCamelCase name normalizer) turns spec strings into Go
// identifiers. Generated companion code references those identifiers
// (<Op>WithResponse, <Op>Params, <Op>Params<Name>, component type names), so
// any divergence produces code that does not compile against the client.

// oapiSeparators are the only characters after which oapi-codegen's
// ToCamelCase starts a new (capitalised) word.
const oapiSeparators = "-#@!$&=.+:;_~ (){}[]"

// oapiToCamelCase ports oapi-codegen's ToCamelCase: upper-case letters and
// digits are kept, lower-case letters are kept and capitalised after a
// separator (or at the start), and everything else is dropped. Non-ASCII
// letters are kept; separators other than oapiSeparators (e.g. '/') are
// dropped without starting a new word.
func oapiToCamelCase(str string) string {
	s := strings.Trim(str, " ")
	var n strings.Builder
	capNext := true
	for _, v := range s {
		if unicode.IsUpper(v) {
			n.WriteRune(v)
		}
		if unicode.IsDigit(v) {
			n.WriteRune(v)
		}
		if unicode.IsLower(v) {
			if capNext {
				n.WriteString(strings.ToUpper(string(v)))
			} else {
				n.WriteRune(v)
			}
		}
		capNext = strings.ContainsRune(oapiSeparators, v)
	}
	return n.String()
}

// oapiTypeNamePrefix ports oapi-codegen's typeNamePrefix.
func oapiTypeNamePrefix(name string) (prefix string) {
	if name == "" {
		return "Empty"
	}
	for _, r := range name {
		switch r {
		case '$':
			if len(name) == 1 {
				return "DollarSign"
			}
		case '-':
			prefix += "Minus"
		case '+':
			prefix += "Plus"
		case '&':
			prefix += "And"
		case '|':
			prefix += "Or"
		case '~':
			prefix += "Tilde"
		case '=':
			prefix += "Equal"
		case '>':
			prefix += "GreaterThan"
		case '<':
			prefix += "LessThan"
		case '#':
			prefix += "Hash"
		case '.':
			prefix += "Dot"
		case '*':
			prefix += "Asterisk"
		case '^':
			prefix += "Caret"
		case '%':
			prefix += "Percent"
		case '_':
			prefix += "Underscore"
		default:
			if prefix == "" && unicode.IsDigit(r) {
				return "N"
			}
			return prefix
		}
	}
	return prefix
}

// oapiSchemaNameToTypeName ports oapi-codegen's SchemaNameToTypeName.
func oapiSchemaNameToTypeName(name string) string {
	return oapiTypeNamePrefix(name) + oapiToCamelCase(name)
}

// oapiPathToTypeName ports oapi-codegen's PathToTypeName.
func oapiPathToTypeName(path ...string) string {
	parts := make([]string, len(path))
	for i, p := range path {
		parts[i] = oapiToCamelCase(p)
	}
	name := strings.Join(parts, "_")
	if r, _ := utf8.DecodeRuneInString(name); unicode.IsDigit(r) {
		name = "N" + name
	}
	return name
}

// oapiOperationBase returns the Go operation identifier oapi-codegen derives
// for an operation (the prefix of <Op>WithResponse, <Op>Params, ...). A
// missing operationId is synthesised as "<lower method>-<path segments>",
// exactly as oapi-codegen's generateDefaultOperationID does.
func oapiOperationBase(operationID, method, path string) string {
	id := operationID
	if id == "" {
		id = strings.ToLower(method)
		for part := range strings.SplitSeq(path, "/") {
			if part != "" {
				id += "-" + part
			}
		}
	}
	id = oapiToCamelCase(id)
	id = oapiTypeNamePrefix(id) + id
	return oapiToCamelCase(id)
}

// oapiParamEnumTypeName returns the type oapi-codegen declares for an inline
// enum on an operation-level parameter: <Op>Params<Name>.
func oapiParamEnumTypeName(opBase, paramName string) string {
	return oapiSchemaNameToTypeName(oapiPathToTypeName(opBase+"Params", paramName))
}

// oapiInitialismsList is oapi-codegen's initialism list, in its order (the
// order matters: the alternation regex below is leftmost-first).
var oapiInitialismsList = []string{
	"ACL", "API", "ASCII", "CPU", "CSS", "DNS", "EOF", "GUID", "HTML", "HTTP", "HTTPS", "ID", "IP", "JSON",
	"QPS", "RAM", "RPC", "SLA", "SMTP", "SQL", "SSH", "TCP", "TLS", "TTL", "UDP", "UI", "GID", "UID", "UUID",
	"URI", "URL", "UTF8", "VM", "XML", "XMPP", "XSRF", "XSS", "SIP", "RTP", "AMQP", "DB", "TS",
}

var oapiInitialismRe = regexp.MustCompile(`(?i)(` + strings.Join(oapiInitialismsList, "|") + `)`)

// oapiMediaTypeToCamelCase ports oapi-codegen's mediaTypeToCamelCase, used to
// name request bodies for vendored JSON media types.
func oapiMediaTypeToCamelCase(s string) string {
	s = strings.Replace(s, "/", "_", 1)
	s = strings.Replace(s, "*", "Wildcard_", 1)
	s = strings.Replace(s, "+", "Plus_", 1)
	return oapiInitialismRe.ReplaceAllStringFunc(oapiToCamelCase(s), func(m string) string {
		if unicode.IsLower(rune(m[0])) {
			return m
		}
		return strings.ToUpper(m)
	})
}
