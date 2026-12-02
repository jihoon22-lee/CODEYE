package sourceexcerpt

import (
	"encoding/json"
	"strings"
	"testing"
)

// TC-456: the reason a bundle is refused, which becomes the report limitation
// source_excerpts_unreadable:<reason>.
func TestCheckNamesWhyABundleIsRefused(t *testing.T) {
	sha := strings.Repeat("a", 64)
	lookup := func(string) (string, bool) { return sha, true }
	item := Item{Path: "a.go", SHA256: sha, Anchor: 1, Excerpt: Excerpt{StartLine: 1, EndLine: 1, Text: "package a"}}
	doc := func(version string, n int) []byte {
		d := Document{SchemaVersion: version, RunID: "run", AttemptID: "attempt", Snapshot: "snap"}
		for i := range n {
			x := item
			x.Anchor, x.StartLine, x.EndLine = i+1, i+1, i+1
			d.Items = append(d.Items, x)
		}
		b, _ := json.Marshal(d)
		return b
	}
	for name, c := range map[string]struct {
		body []byte
		run  string
		want string
	}{
		"accepted":            {doc(Version, 1), "run", ""},
		"wide accepted":       {doc(WideVersion, NarrowMaxItems+1), "run", ""},
		"unknown edition":     {doc("0.9", 1), "run", RefusedEdition},
		"narrow over its cap": {doc(DocumentVersion, NarrowMaxItems+1), "run", RefusedItemCount},
		"wide over its cap":   {doc(WideVersion, MaxItems+1), "run", RefusedItemCount},
		"empty":               {doc(Version, 0), "run", RefusedItemCount},
		"other run":           {doc(Version, 1), "other", RefusedBinding},
		"not JSON":            {[]byte("{"), "run", RefusedSyntax},
		"oversize":            {make([]byte, MaxBytes+1), "run", RefusedOversize},
	} {
		if _, got := Check(c.body, c.run, "attempt", "snap", lookup); got != c.want {
			t.Errorf("%s: refused %q, want %q", name, got, c.want)
		}
	}
	if _, got := Check(doc(Version, 1), "run", "attempt", "snap", func(string) (string, bool) { return "b", true }); got != RefusedItem {
		t.Errorf("a window of another blob: refused %q, want %q", got, RefusedItem)
	}
}
