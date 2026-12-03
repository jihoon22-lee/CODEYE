package domain

import (
	"encoding/json"
	"os"
	"testing"
)

func TestStateSchemaVocabulary(t *testing.T) {
	data, err := os.ReadFile("../../schemas/state.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err = json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	for _, value := range schema.Properties["run_status"].Enum {
		if !RunStatus(value).Valid() {
			t.Fatalf("schema run status absent in domain: %s", value)
		}
	}
	for _, value := range schema.Properties["task_status"].Enum {
		if !TaskStatus(value).Valid() {
			t.Fatalf("schema task status absent in domain: %s", value)
		}
	}
	// The schema and the domain name the same statuses: every schema value is
	// known above, and the domain has no status the schema lacks.
	if len(schema.Properties["run_status"].Enum) != len(runTransitions) || len(schema.Properties["task_status"].Enum) != len(taskTransitions) {
		t.Fatal("vocabulary changed; reconcile API/schema/domain contracts")
	}
	if len(runTransitions) != 12 || len(taskTransitions) != 10 {
		t.Fatal("vocabulary changed; reconcile API/schema/domain contracts")
	}
}
