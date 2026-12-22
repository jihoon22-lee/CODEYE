package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// TC-1703: the read tools and the check of a location see the project as it
// was received. A value the secrets analysis found is masked where it
// stands, and every line keeps its number.
func TestSnapshotFilesAreShownWithSecretsMasked(t *testing.T) {
	value := "q7" + "Zr2" + "mPx9" + "LwT4"
	key := strings.Join([]string{"-----BEGIN RSA PRIVATE" + " KEY-----", "MIIabc", "defGHI", "-----END RSA PRIVATE" + " KEY-----"}, "\n")
	s := testSnapshot(t, map[string]string{
		"app/config.py": "import os\nregion = \"kr\"\nlicense = \"" + value + "\"\nprint(\"" + value + "\")\n",
		"deploy/id":     "first\n" + key + "\nlast\n",
		"app/logo.png":  "\x89PNG\x00\x01",
		"empty":         "",
	})
	f := newSnapshotFiles(s)
	f.hide(f.foundSecrets(obsdoc.Document{Observations: []obsdoc.Observation{
		{Location: &obsdoc.Location{Path: "app/config.py", StartLine: 3, StartCol: 1, EndLine: 3, EndCol: 32, ColumnUnit: "byte"}},
		{Location: &obsdoc.Location{Path: "gone.py", StartLine: 1, EndLine: 1}}, {}}}))

	lines, refusal, err := f.Lines("app/config.py")
	if err != nil || refusal != "" || len(lines) != 5 || lines[1] != `region = "kr"` {
		t.Fatalf("%q %q %v", lines, refusal, err)
	}
	if lines[2] != `license = "`+credshape.Masked+`"` || lines[3] != `print("`+credshape.Masked+`")` {
		t.Errorf("masked where it stands and wherever it is used: %q", lines)
	}
	lines, _, _ = f.Lines("deploy/id")
	if got := strings.Join(lines, "\n"); len(lines) != 7 || strings.Contains(got, "MIIabc") || strings.Contains(got, "defGHI") || lines[0] != "first" || lines[5] != "last" {
		t.Errorf("a private key keeps its lines and loses its body: %q", lines)
	}
	for p, want := range map[string]string{"app/logo.png": explore.RefuseUnreadable, "nowhere.py": explore.RefuseNotInSnapshot} {
		if _, got, err := f.Lines(p); got != want || err != nil {
			t.Errorf("%s: %q %v, want %q", p, got, err, want)
		}
	}
	places := lineCounts{f}
	for p, want := range map[string]int{"app/config.py": 4, "deploy/id": 6, "empty": 0} {
		if n, ok := places.Lines(p); !ok || n != want {
			t.Errorf("%s has %d lines, want %d", p, n, want)
		}
	}
	if _, ok := places.Lines("app/logo.png"); ok || !places.Dir("app") || !places.Dir(".") || places.Dir("lib") {
		t.Error("a picture has no lines, and a directory is one that holds files")
	}
	if got := f.Files(); !slices.ContainsFunc(got, func(x explore.File) bool { return x.Path == "app/logo.png" && x.Size == 6 }) || len(got) != 4 {
		t.Errorf("files: %v", got)
	}
	if f.EvidenceID("app/config.py", 1, 2) == f.EvidenceID("app/config.py", 1, 3) || !f.original("empty") || f.original("app") {
		t.Error("a range has its own id, and only files are the project's own")
	}
}

// TC-1703: what a detection points at is told apart from the name beside it.
func TestValueOfADetection(t *testing.T) {
	v := "abcd" + "1234" + "efgh"
	for text, want := range map[string]string{
		`password = "` + v + `"`:              v,
		`{"user": "x", "secret": '` + v + `'`: v,
		`TOKEN=` + v:                          v,
		`token: ` + v + `,`:                   v,
		v + "==":                              v + "==",
	} {
		if got := valueIn(text); got != want {
			t.Errorf("%s: %q", text, got)
		}
	}
}
