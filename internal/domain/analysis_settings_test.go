package domain

import (
	"encoding/json"
	"testing"
)

// TC-776: the project's ignore_repository_settings switch is off when
// absent and then not stored, so every project that never set it keeps its
// stored choices byte for byte; on, it survives the strict parser, the
// stored form and the lenient decoder of a node job; a non-boolean is
// refused.
func TestIgnoreRepositorySettingsChoice(t *testing.T) {
	base := `{"send_source_to_model":true,"run_build_scripts":false`
	off, err := ParseAnalysisChoices([]byte(base + `}`))
	if err != nil || off.IgnoreRepositorySettings {
		t.Fatalf("absent: %+v %v", off, err)
	}
	stored, _ := json.Marshal(off.Stored())
	if string(stored) != `{"run_build_scripts":false,"send_source_to_model":true}` {
		t.Fatalf("off stored as %s", stored)
	}
	on, err := ParseAnalysisChoices([]byte(base + `,"ignore_repository_settings":true}`))
	if err != nil || !on.IgnoreRepositorySettings {
		t.Fatalf("on: %+v %v", on, err)
	}
	stored, _ = json.Marshal(on.Stored())
	var lenient AnalysisChoices
	if err := json.Unmarshal(stored, &lenient); err != nil || !lenient.IgnoreRepositorySettings {
		t.Fatalf("lenient %s: %+v %v", stored, lenient, err)
	}
	if _, err := ParseAnalysisChoices([]byte(base + `,"ignore_repository_settings":"yes"}`)); err == nil {
		t.Fatal("a string switch was accepted")
	}
}
