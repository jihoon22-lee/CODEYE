package domain

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The stored record and report schemas list the same effort levels the
// settings and the record validation accept.
func TestModelEffortsMatchTheSchemas(t *testing.T) {
	for file, path := range map[string][]string{
		"../../schemas/review-record.schema.json": {"$defs", "call", "properties", "effort", "enum"},
		"../../schemas/report.schema.json":        {"$defs", "reviewCall", "properties", "effort", "enum"},
	} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var node any
		if err := json.Unmarshal(raw, &node); err != nil {
			t.Fatal(err)
		}
		for _, key := range path {
			node = node.(map[string]any)[key]
		}
		var got []string
		for _, v := range node.([]any) {
			got = append(got, v.(string))
		}
		if !slices.Equal(got, ModelEfforts) {
			t.Errorf("%s lists %v, want %v", file, got, ModelEfforts)
		}
	}
	if ValidModelEffort("") || ValidModelEffort("High") || !ValidModelEffort("xhigh") {
		t.Fatal("effort validation")
	}
}
