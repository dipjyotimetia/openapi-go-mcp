package generator

import (
	"reflect"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestOutputSchemaStatuses(t *testing.T) {
	pet := &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"object"}}}
	other := &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"object"}}}
	jsonResp := func(s *openapi3.SchemaRef) *openapi3.ResponseRef {
		return &openapi3.ResponseRef{Value: &openapi3.Response{Content: openapi3.NewContentWithJSONSchemaRef(s)}}
	}
	cases := []struct {
		name  string
		resps map[string]*openapi3.ResponseRef
		want  []int
	}{
		{"single 200", map[string]*openapi3.ResponseRef{"200": jsonResp(pet)}, []int{200}},
		{"shared schema", map[string]*openapi3.ResponseRef{"200": jsonResp(pet), "201": jsonResp(pet)}, []int{200, 201}},
		{"different 2xx schema excluded", map[string]*openapi3.ResponseRef{"200": jsonResp(pet), "202": jsonResp(other)}, []int{200}},
		{"default covers all", map[string]*openapi3.ResponseRef{"default": jsonResp(pet)}, nil},
		{"2XX range covers all", map[string]*openapi3.ResponseRef{"2XX": jsonResp(pet)}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resps := openapi3.NewResponses()
			resps.Delete("default")
			for c, r := range tc.resps {
				resps.Set(c, r)
			}
			pick := pickResponseContent(resps)
			if got := outputSchemaStatuses(resps, pick); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("outputSchemaStatuses = %v, want %v (pick %q)", got, tc.want, pick.Code)
			}
		})
	}
}
