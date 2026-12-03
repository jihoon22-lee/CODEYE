package domain

import (
	"encoding/json"
	"testing"
)

// The line-comment limit: absent is the default and is not stored, 0 (off)
// survives every form, a value out of range is refused by the strict
// parser, and the lenient decoder of a node job keeps it.
func TestInlineCommentLimitChoice(t *testing.T) {
	base := `{"send_source_to_model":true,"run_build_scripts":false`
	for _, c := range []struct {
		in     string
		limit  int
		stored string
	}{
		{base + `}`, DefaultInlineCommentLimit, `{"run_build_scripts":false,"send_source_to_model":true}`},
		{base + `,"inline_comment_limit":10}`, 10, `{"run_build_scripts":false,"send_source_to_model":true}`},
		{base + `,"inline_comment_limit":0}`, 0, `{"inline_comment_limit":0,"run_build_scripts":false,"send_source_to_model":true}`},
		{base + `,"inline_comment_limit":3}`, 3, `{"inline_comment_limit":3,"run_build_scripts":false,"send_source_to_model":true}`},
	} {
		got, err := ParseAnalysisChoices([]byte(c.in))
		if err != nil || got.InlineLimit() != c.limit {
			t.Fatalf("%s: %v %v", c.in, got.InlineLimit(), err)
		}
		stored, _ := json.Marshal(got.Stored())
		if string(stored) != c.stored {
			t.Fatalf("%s stored as %s", c.in, stored)
		}
		var lenient AnalysisChoices
		if err := json.Unmarshal(stored, &lenient); err != nil || lenient.InlineLimit() != c.limit {
			t.Fatalf("lenient %s: %v %v", stored, lenient.InlineLimit(), err)
		}
		again, _ := json.Marshal(got)
		var back AnalysisChoices
		if err := json.Unmarshal(again, &back); err != nil || back.InlineLimit() != c.limit {
			t.Fatalf("round trip %s: %v", again, back.InlineLimit())
		}
	}
	for _, bad := range []string{base + `,"inline_comment_limit":-1}`, base + `,"inline_comment_limit":51}`, base + `,"inline_comment_limit":"5"}`} {
		if _, err := ParseAnalysisChoices([]byte(bad)); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
	if AnalysisChoicesOf(nil, SourceGit).InlineLimit() != DefaultInlineCommentLimit {
		t.Fatal("default of a project without choices")
	}
}
