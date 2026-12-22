//go:build !windows

package gitleaks

import (
	"encoding/base64"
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

// TC-1849: with the real gitleaks, wherever in a file a secret stands, a
// model that may read the file sees every other line at its number and no
// part of the secret; the files it may not read are those where the value or
// its place is not sure, another secret may stand unreported, or the secret is
// most of the file.
func TestRealGitleaksPlacesTheValuesToHide(t *testing.T) {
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
	const letters = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	token := func() string {
		b := make([]byte, 32)
		for i := range b {
			b[i] = letters[r.IntN(len(letters))]
		}
		b[0] = 'k' // gitleaks takes a password that begins with an x for a mask
		secrets = append(secrets, string(b))
		return string(b)
	}
	again, generic, basic := secret(), token(), token()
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
		"generic.py":   {pad + "api_key = \"" + generic + "\"\n" + pad + "say('" + generic + "')\n", []int{9, 18}},
		"generic.env":  {pad + "MY_API_KEY=" + token() + "\n" + pad, []int{9}},
		"one_line.py":  {pad + "k = f(api_key=\"" + token() + "\", auth_token=\"" + token() + "\")\n" + pad, []int{9}},
		"above.py":     {pad + "BUNDLE_GEMS__CONTRIBSYS__COM =\n   \"" + secret() + "\"\n" + pad, []int{9, 10}},
		"wide.py":      {pad + "가나다 = 1; " + set() + " # 라마\n" + pad, []int{9}},
		"beside.py":    {set() + "\n" + pad + "password = 'sunshine'\n" + pad, []int{1, 10}},
		"curl.sh":      {pad + "curl -u \"robot-account:" + basic + "\" https://example.test/x\n" + pad + "echo " + basic + "\n", []int{9, 18}},
		"key.go":       {keyPad + key() + keyPad, nil},
		"elsewhere.md": {pad + "Never use " + again + ".\n", []int{9}},
	}
	withheld := map[string]string{
		// The two scans end this key on different lines.
		"no_newline.go": keyPad + strings.TrimSuffix(key(), "\n"),
		"only.py":       set() + "\n",
		"only_key.go":   key(),
		"user.sh":       "curl -u \"robot:" + token() + "\" https://example.test/x\n" + pad,
		"goes_on.py":    set() + " \\\n  \"" + token() + "\"\n" + pad,
		// The place is that of the encoded text.
		"encoded.txt": pad + "k = " + base64.StdEncoding.EncodeToString([]byte("api_key = \""+token()+"\"")) + "\n" + pad,
		// gitleaks may cut it, and counts each piece's lines from its own first.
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
	if res.Status != domain.TaskSucceeded {
		t.Fatalf("%s/%s", res.Status, res.Reason)
	}
	m := fx.Job.Snapshot.Manifest
	found := sourceview.Found{Doc: doc, Spans: res.SecretSpans}
	_, hidden := sourceview.SecretValues(fx.Job.Snapshot.SnapshotDir, m, found)
	v := sourceview.New(fx.Job.Snapshot, sourceview.NewScreen(m, fx.Job.Scope, found), hidden)
	for p := range files {
		lines, code, err := v.Lines(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, whole := withheld[p]; whole {
			if code != explore.RefuseWithheld {
				t.Errorf("%s is served: %q, reported at %v", p, code, places(doc, p))
			}
			continue
		}
		if code != "" {
			t.Errorf("%s: %s, reported at %v", p, code, places(doc, p))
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
