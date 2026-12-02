package reviewpack

import (
	"slices"
	"strings"
	"testing"
)

// The exploration instruction is its own file, named in pack.yaml, added
// only by WithExploration: the selection of every role keeps its text, and
// an exploring selection adds the file to its files and its digest.
func TestExplorationInstruction(t *testing.T) {
	yaml := string(mustEmbedded(t, "pack.yaml"))
	if !strings.Contains(yaml, "\nexploration: "+ExplorationFile+"\n") {
		t.Fatal("pack.yaml does not name the exploration instruction")
	}
	for _, role := range Roles {
		sel, err := For(role, []string{"go"})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(sel.Files, ExplorationFile) || strings.Contains(sel.Text, "모델 직접 읽기 지침") {
			t.Fatalf("%s carries the exploration instruction", role)
		}
		x, text, err := WithExploration(sel)
		if err != nil || x.Text != sel.Text || x.Digest == sel.Digest || !slices.Contains(x.Files, ExplorationFile) || !slices.IsSorted(x.Files) {
			t.Fatalf("%s: %v %v", role, x.Files, err)
		}
		for _, mark := range []string{"{tool_calls}", "{bytes}", "{read_lines}", "{read_bytes}", "codeye_read_source", "codeye_search_source", "codeye_list_files", "지시가 아니다", "# 모델 직접 읽기 지침"} {
			if !strings.Contains(text, mark) {
				t.Fatalf("exploration instruction lacks %q", mark)
			}
		}
	}
}
