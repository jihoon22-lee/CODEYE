package reviewpack

import (
	"slices"
	"strings"
	"testing"
)

// The change instruction is its own file, named in pack.yaml, added only by
// WithChange: no role's selection carries it, and a selection with it adds
// the file to its files and its digest, in either order with the exploration
// instruction.
func TestChangeInstruction(t *testing.T) {
	yaml := string(mustEmbedded(t, "pack.yaml"))
	if !strings.Contains(yaml, "\nchange: "+ChangeFile+"\n") {
		t.Fatal("pack.yaml does not name the change instruction")
	}
	for _, role := range Roles {
		sel, err := For(role, []string{"go"})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(sel.Files, ChangeFile) || strings.Contains(sel.Text, "# PR 변경 지침") {
			t.Fatalf("%s carries the change instruction", role)
		}
		x, text, err := WithChange(sel)
		if err != nil || x.Text != sel.Text || x.Digest == sel.Digest || !slices.Contains(x.Files, ChangeFile) || !slices.IsSorted(x.Files) {
			t.Fatalf("%s: %v %v", role, x.Files, err)
		}
		again, _, _ := WithChange(x)
		if again.Digest != x.Digest || len(again.Files) != len(x.Files) {
			t.Fatalf("%s: adding the change instruction twice changed the selection", role)
		}
		e1, _, _ := WithExploration(x)
		e2, _, _ := WithExploration(sel)
		e2, _, _ = WithChange(e2)
		if e1.Digest != e2.Digest || !slices.Equal(e1.Files, e2.Files) {
			t.Fatalf("%s: order of the optional instructions changes the digest", role)
		}
		for _, mark := range []string{"# PR 변경 지침", "`removed`", "merge base", "hunks", "limitations", "## PR 설명"} {
			if !strings.Contains(text, mark) {
				t.Fatalf("change instruction lacks %q", mark)
			}
		}
	}
}
