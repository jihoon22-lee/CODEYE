package opencode

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Every relay descriptor field is either part of the route a skipped
// scheduled run compares or left out for a stated reason; a new field fails
// here until it is decided.
func TestRelayRouteFieldsDecided(t *testing.T) {
	decided := map[string]string{
		"BaseURL":        "left out: the relay's loopback address changes with every start",
		"Token":          "left out: a secret",
		"Model":          "in the route",
		"ToolRoundTrips": "in the route",
		"OutputTokens":   "left out: set by the adapter, never read from the descriptor",
		"ContextTokens":  "left out: set by the adapter, never read from the descriptor",
	}
	typ := reflect.TypeOf(executor.LocalModelRelay{})
	for i := range typ.NumField() {
		if _, ok := decided[typ.Field(i).Name]; !ok {
			t.Errorf("LocalModelRelay.%s is not decided for the relay route", typ.Field(i).Name)
		}
	}
	if len(decided) != typ.NumField() {
		t.Errorf("decided %d fields, struct has %d", len(decided), typ.NumField())
	}
}

func TestRelayRouteReadsOnlyTheRoute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "relay.json")
	if err := os.WriteFile(path, []byte(`{"base_url":"http://127.0.0.1:41234/v1","token":"t0ken","model":"up-model","tool_round_trips":"messages"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	model, trips, err := RelayRoute(path)
	if err != nil || model != "up-model" || trips != "messages" {
		t.Fatalf("route %q %q %v", model, trips, err)
	}
}
