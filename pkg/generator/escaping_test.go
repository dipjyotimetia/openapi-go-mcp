// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package generator

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// hostileSpec carries spec text that must survive the trip into Go source:
// backticks in schema descriptions, a multi-line title and path, and
// parameter names containing quotes and backslashes.
const hostileSpec = `openapi: 3.0.3
info:
  title: "Hostile\nTitle"
  version: "1.0"
paths:
  /items/{p"q}/{a\b}:
    get:
      operationId: getItem
      description: "Use ` + "`v2`" + ` of the API"
      parameters:
        - {name: 'p"q', in: path, required: true, schema: {type: string}}
        - {name: 'a\b', in: path, required: true, schema: {type: string, description: "the ` + "`a`" + ` thing\r\nok"}}
        - {name: 'X-Weird"Head\er', in: header, schema: {type: string}}
        - {name: 'q"\uote', in: query, schema: {type: string}}
        - {name: 'c"k', in: cookie, schema: {type: string}}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  name: {type: string, description: "a ` + "`name`" + ` with ` + "```" + ` fences \ufeff"}
`

// parseGenerated parses src and returns every string constant's decoded
// value keyed by name, failing on any syntax error.
func parseGenerated(t *testing.T, src []byte) (*ast.File, map[string]string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "gen.go", src, parser.ParseComments|parser.AllErrors)
	if err != nil {
		t.Fatalf("generated source does not parse: %v\n%s", err, src)
	}
	consts := map[string]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Fatalf("const %s is not a single string literal", vs.Names[0].Name)
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatalf("unquote %s: %v", vs.Names[0].Name, err)
			}
			consts[vs.Names[0].Name] = v
		}
	}
	return f, consts
}

func TestRender_HostileSpecTextProducesValidGo(t *testing.T) {
	doc := mustLoad(t, hostileSpec)
	for _, tc := range []struct {
		name string
		opts Options
	}{
		{"companion", Options{PackageName: "hostilemcp", ClientImport: "example.com/client"}},
		{"companion-openai", Options{PackageName: "hostilemcp", ClientImport: "example.com/client", OpenAICompat: true}},
		{"proxy", Options{Mode: ModeProxy, PackageName: "hostilemcp", ModulePath: "example.com/hostile"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, err := Render(doc, tc.opts)
			if err != nil {
				t.Fatalf("render: %v\n%s", err, src)
			}
			_, consts := parseGenerated(t, src)
			if len(consts) == 0 {
				t.Fatal("no schema constants emitted")
			}
			sawBacktick := false
			for name, v := range consts {
				if !json.Valid([]byte(v)) {
					t.Errorf("const %s is not valid JSON: %s", name, v)
				}
				sawBacktick = sawBacktick || strings.Contains(v, "`v2`") || strings.Contains(v, "```")
			}
			if !sawBacktick {
				t.Error("backticks from the spec were lost from the schema constants")
			}
			s := string(src)
			for _, want := range []string{`"p\"q"`, `"a\\b"`} {
				if !strings.Contains(s, want) {
					t.Errorf("output missing quoted param name %s", want)
				}
			}
			if tc.opts.Mode == ModeProxy {
				for _, want := range []string{
					`httpReq.Header.Set("X-Weird\"Head\\er", param.Value)`,
					`strings.ReplaceAll(pathStr, "{p\"q}", param.Value)`,
					`Name: "q\"\\uote", In: "query"`,
					`Name: "c\"k", In: "cookie"`,
				} {
					if !strings.Contains(s, want) {
						t.Errorf("proxy output missing %s", want)
					}
				}
			} else if !strings.Contains(s, `runtime.DecodePathParam(req.Arguments, "p\"q", &p_q)`) {
				t.Error("companion output does not decode the quoted path param name")
			}
		})
	}
}

func TestGoStringLit(t *testing.T) {
	for _, in := range []string{
		"plain", "has `tick`", "cr\r\nlf", "bom\ufeff", "nul\x00", "bad\xffutf8", "",
	} {
		lit := goStringLit(in)
		got, err := strconv.Unquote(lit)
		if err != nil {
			t.Errorf("goStringLit(%q) = %s: not a Go literal: %v", in, lit, err)
			continue
		}
		if got != in {
			t.Errorf("goStringLit(%q) round-trips to %q", in, got)
		}
		if strings.ContainsAny(lit, "\r\x00\ufeff") {
			t.Errorf("goStringLit(%q) = %q carries bytes Go source cannot hold", in, lit)
		}
	}
	if got := goStringLit(`{"a":1}`); got != "`{\"a\":1}`" {
		t.Errorf("plain JSON should stay a raw string; got %s", got)
	}
}

func TestGoSafeIdent_NeverBlankOrKeyword(t *testing.T) {
	cases := map[string]string{
		"_":     "p_",
		"-":     "p_",
		"":      "p",
		"__":    "p__",
		"type":  "type_",
		"petId": "petId",
		"a-b":   "a_b",
		"1x":    "_x",
	}
	for in, want := range cases {
		if got := goSafeIdent(in); got != want {
			t.Errorf("goSafeIdent(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestNewGoVarUniquer_NoCollisions(t *testing.T) {
	u := newGoVarUniquer()
	var got []string
	for _, base := range []string{"a_b", "a_b", "a_b_2", "a_b", "a_b_3"} {
		got = append(got, u(base))
	}
	want := []string{"a_b", "a_b_2", "a_b_2_2", "a_b_3", "a_b_3_2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("uniquer = %v; want %v", got, want)
	}
}

func TestPathParamGoVars_AvoidPredeclaredAndCollisions(t *testing.T) {
	doc := mustLoad(t, `openapi: 3.0.3
info: {title: Vars, version: "1"}
paths:
  /v/{string}/{len}/{a-b}/{a_b}/{a_b_2}/{_}/{nil}:
    get:
      operationId: getV
      parameters:
        - {name: string, in: path, required: true, schema: {type: string}}
        - {name: len, in: path, required: true, schema: {type: string}}
        - {name: a-b, in: path, required: true, schema: {type: string}}
        - {name: a_b, in: path, required: true, schema: {type: string}}
        - {name: a_b_2, in: path, required: true, schema: {type: string}}
        - {name: _, in: path, required: true, schema: {type: string}}
        - {name: nil, in: path, required: true, schema: {type: string}}
      responses: {"204": {description: ok}}
`)
	ops, _, err := CollectOperations(doc, Options{ClientImport: "example.com/client"})
	if err != nil {
		t.Fatal(err)
	}
	var vars []string
	for _, p := range ops[0].PathParams {
		vars = append(vars, p.GoVar)
	}
	want := []string{"string_", "len_", "a_b", "a_b_2", "a_b_2_2", "p_", "nil_"}
	if strings.Join(vars, ",") != strings.Join(want, ",") {
		t.Errorf("path param GoVars = %v; want %v", vars, want)
	}
	if _, err := Render(doc, Options{PackageName: "varsmcp", ClientImport: "example.com/client"}); err != nil {
		t.Fatalf("render: %v", err)
	}
}
