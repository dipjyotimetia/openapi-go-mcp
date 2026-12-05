package runtime

import (
	"net/http"
	"testing"
)

func TestNewToolResultFromHTTPFor_FiltersUndescribedStatuses(t *testing.T) {
	h := http.Header{"Content-Type": []string{"application/json"}}
	body := []byte(`{"id":1}`)

	if res := NewToolResultFromHTTPFor(200, h, body, "application/json", 200, 201); res.StructuredContent == nil {
		t.Fatal("200 is described by the output schema; want structured content")
	}
	res := NewToolResultFromHTTPFor(202, h, body, "application/json", 200)
	if res.StructuredContent != nil {
		t.Fatalf("202 is not described by the output schema; got structured content %v", res.StructuredContent)
	}
	if res.IsError || res.Text != string(body) {
		t.Fatalf("202 should stay a text-only success; got IsError=%v Text=%q", res.IsError, res.Text)
	}
	if res := NewToolResultFromHTTPFor(202, h, body, "application/json"); res.StructuredContent == nil {
		t.Fatal("no status list means no filtering")
	}
	if res := NewToolResultFromHTTPFor(404, h, body, "application/json", 200); !res.IsError || res.StructuredContent == nil {
		t.Fatal("error envelopes must be unaffected by the status filter")
	}
}
