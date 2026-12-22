package gitleaks

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
)

// TC-1848: the envelope says its lines are exact once the read check has run,
// and keeps from the model, as a whole, every file with a report the two
// scans do not agree on: one only the read check made or made longer, one it
// did not make, and one in a file of several pieces.
func TestReportedLinesAreExactWhereTwoScansAgree(t *testing.T) {
	long := []byte(strings.Repeat("a line of the file\n", pieceText/19+2))
	files := map[string][]byte{"main.go": []byte("package main\n"), "both.txt": []byte("a\nb\nc\n"), "longer.txt": []byte("a\nb\nc\nd\n"), "copy.txt": []byte("a\nb\nc\n"),
		"scan.txt": []byte("a\nb\nc\n"), "pieces.txt": long, "two.txt": []byte("a\nb\nc\nd\n")}
	scans := map[string]anypacktest.Recorded{".": readReport(nil, nil, templateRecord("private-key", "both.txt", 1, 2), templateRecord("private-key", "longer.txt", 2, 2),
		templateRecord("private-key", "scan.txt", 2, 2), templateRecord("private-key", "pieces.txt", 3, 3), templateRecord("private-key", "two.txt", 1, 1))}
	read := func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
		pieces, _ := readPieces(t, spec)
		return readReport(pieces, nil, templateRecord("private-key", pieceOf("both.txt", 0), 1, 2), templateRecord("private-key", pieceOf("longer.txt", 0), 2, 3),
			templateRecord("private-key", pieceOf("copy.txt", 0), 2, 2), templateRecord("private-key", pieceOf("pieces.txt", 0), 3, 3),
			templateRecord("private-key", pieceOf("two.txt", 0), 1, 1), templateRecord("private-key", pieceOf("two.txt", 0), 3, 3))
	}
	p := replay(t, replayCase{files: files, scans: scans, read: read})
	if p.res.Status != domain.TaskSucceeded || len(p.doc.Observations) != 7 || !p.doc.LinesExact() ||
		!slices.Equal(p.doc.WithheldFromModel, []string{"copy.txt", "longer.txt", "pieces.txt", "scan.txt", "two.txt"}) {
		t.Fatalf("%s/%s %d observations, exact %v, withheld %v", p.res.Status, p.res.Reason, len(p.doc.Observations), p.doc.LinesExact(), p.doc.WithheldFromModel)
	}
	// They stay processed files with a finding each.
	for _, f := range p.doc.WithheldFromModel {
		if !slices.Contains(p.doc.Coverage.ProcessedPaths, f) {
			t.Errorf("%s is not processed", f)
		}
	}
	s := sourceview.NewScreen(p.fx.Job.Snapshot.Manifest, p.fx.Job.Scope, p.doc)
	if len(s.Reported) != 1 || len(s.Reported["both.txt"]) != 1 || !s.Withheld["copy.txt"] || s.Withheld["both.txt"] {
		t.Errorf("%+v", s)
	}
	// A scan that failed says nothing of its lines.
	p = replay(t, replayCase{files: files, scans: scans, read: read, mutate: func(s executor.Spec, r *executor.Result) {
		if isReadScan(s) {
			r.Status, r.ExitCode = executor.StatusTimedOut, nil
		}
	}})
	if p.res.Status == domain.TaskSucceeded || p.doc.LinesExact() || p.doc.WithheldFromModel != nil {
		t.Errorf("a failed scan: %s, exact %v, withheld %v", p.res.Status, p.doc.LinesExact(), p.doc.WithheldFromModel)
	}
}

// TC-1849: with the real gitleaks, wherever in a file a secret stands, a
// model that may read the file sees every other line at its number and no
// part of the secret; the files it may not read are those where the lines
// are not sure or the secret is most of the file.
func TestRealGitleaksReportsLinesThatHideTheSecret(t *testing.T) {
	a, err := New(Settings{Executable: testGitleaks(t)})
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(19, 23))
	var secrets []string
	secret := func() string {
		s := contribsysValue(r)
		secrets = append(secrets, s)
		return s
	}
	set := func() string { return "BUNDLE_GEMS__CONTRIBSYS__COM = \"" + secret() + "\"" }
	key := func() string {
		k := keyBlock(r)
		for line := range strings.Lines(k) {
			if line = strings.TrimSpace(strings.TrimPrefix(line, "//")); !strings.HasPrefix(line, "-----") {
				secrets = append(secrets, line)
			}
		}
		return k
	}
	again := secret()
	pad := "one\ntwo\n\nfour\nfive\nsix\nseven\neight\n"
	keyPad := strings.Repeat(pad, 5)
	served := map[string]struct {
		text string
		// secret are the lines that hold one.
		secret []int
	}{
		"first.py":     {set() + "\n" + pad, []int{1}},
		"last.py":      {pad + set(), []int{9}},
		"last_line.py": {pad + set() + "\n", []int{9}},
		"blank.py":     {pad + "\n\n\n" + set() + "\n\n\n" + pad, []int{12}},
		"crlf.py":      {strings.ReplaceAll(pad+set()+"\n"+pad, "\n", "\r\n"), []int{9}},
		"tabs.go":      {pad + "\t\t" + set() + " // why\n" + pad, []int{9}},
		"two.py":       {set() + "\n" + pad + set() + "\n" + pad, []int{1, 10}},
		"data.json":    {"{\n  \"a\": 1,\n  \"bundle_gems__contribsys__com\": \"" + secret() + "\",\n  \"b\": 2,\n  \"c\": 3\n}\n", []int{3}},
		"again.py":     {"BUNDLE_GEMS__CONTRIBSYS__COM = \"" + again + "\"\n" + pad + "x = \"" + again + "\"\n" + pad, []int{1, 10}},
		"key.go":       {keyPad + key() + keyPad, nil},
		"elsewhere.md": {pad + "Never use " + again + ".\n", []int{9}},
	}
	withheld := map[string]string{
		// The two scans end this key on different lines.
		"no_newline.go":                 keyPad + strings.TrimSuffix(key(), "\n"),
		"only.py":                       set() + "\n",
		"only_key.go":                   key(),
		"pieces.py":                     strings.Repeat(pad, pieceText/len(pad)+1) + set() + "\n",
		"vendor/github.com/acme/x/v.go": pad + set() + "\n" + pad,
	}
	files := map[string][]byte{"README.md": []byte("# lines\n")}
	for p, f := range served {
		files[p] = []byte(f.text)
	}
	for p, text := range withheld {
		files[p] = []byte(text)
	}
	fx := anypacktest.New(t, "", files, domain.Scope{})
	res := packtest.RunTask(t, a, fx.Job, Name, &executor.Executor{})
	doc, _ := anypacktest.ReadEnvelope(t, fx.Job, res)
	if res.Status != domain.TaskSucceeded || !doc.LinesExact() {
		t.Fatalf("%s/%s", res.Status, res.Reason)
	}
	m := fx.Job.Snapshot.Manifest
	v := sourceview.New(fx.Job.Snapshot, sourceview.NewScreen(m, fx.Job.Scope, doc), sourceview.SecretValues(fx.Job.Snapshot.SnapshotDir, m, doc))
	for p := range files {
		lines, code, err := v.Lines(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, whole := withheld[p]; whole {
			if code != explore.RefuseWithheld {
				t.Errorf("%s is served: %q", p, code)
			}
			continue
		}
		if code != "" {
			t.Errorf("%s: %s, reported at %v, kept whole %v", p, code, places(doc, p), doc.WithheldFromModel)
			continue
		}
		text := strings.Join(lines, "\n")
		for _, s := range secrets {
			if len(s) >= 8 && (strings.Contains(text, s) || len(s) > 16 && strings.Contains(text, s[8:])) {
				t.Errorf("%s: a secret is shown, reported at %v", p, places(doc, p))
			}
		}
		original := strings.Split(strings.TrimSuffix(string(files[p]), "\n"), "\n")
		if len(lines) != len(original) {
			t.Fatalf("%s has %d lines, not %d", p, len(lines), len(original))
		}
		changed := []int{}
		for i := range lines {
			if lines[i] != original[i] {
				changed = append(changed, i+1)
			}
		}
		if want := served[p].secret; want != nil && !slices.Equal(changed, want) {
			t.Errorf("%s: lines %v are hidden, not %v", p, changed, want)
		}
		if served[p].secret == nil && strings.HasSuffix(p, ".go") && (len(changed) < 20 || changed[0] != 41) {
			t.Errorf("%s: lines %v are hidden", p, changed)
		}
	}
}

func places(d obsdoc.Document, p string) (out [][2]int) {
	for _, o := range d.Observations {
		if o.Location != nil && o.Location.Path == p {
			out = append(out, [2]int{o.Location.StartLine, o.Location.EndLine})
		}
	}
	return out
}
