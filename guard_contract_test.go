package search_test

import (
	"encoding/json"
	"os"

	"testing"
)

func TestGuardReadContract(t *testing.T) {
	want := map[string]string{
		"/api/v1/search":         "search",
		"/api/v1/search/popular": "search",
	}
	var contract struct {
		Paths map[string]map[string]json.RawMessage
	}
	raw, err := os.ReadFile("contracts/search.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}
	for path, operations := range contract.Paths {
		for _, method := range []string{"get", "head"} {
			operation, exists := operations[method]
			if !exists {
				continue
			}
			var read struct {
				Category string `json:"x-stuhelper-guard-category"`
			}
			if err := json.Unmarshal(operation, &read); err != nil {
				t.Fatal(err)
			}
			if read.Category != want[path] {
				t.Errorf("%s %s category = %q, want %q", method, path, read.Category, want[path])
			}
		}
	}
	for path := range want {
		if _, exists := contract.Paths[path]["get"]; !exists {
			t.Errorf("missing guarded GET operation %s", path)
		}
	}
}
