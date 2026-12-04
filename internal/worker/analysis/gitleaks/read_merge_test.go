package gitleaks

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-834: a screen name keeps every rule path condition even when an
// earlier candidate leaves the allowlist: with the "codeye-" name taken by
// the allowlist, "pnpm-lock.yaml.codeye" would drop the .yaml rules, so
// the name with its extension kept is chosen.
func TestScreenNamesKeepTheRulePaths(t *testing.T) {
	saved := AllowlistPaths
	t.Cleanup(func() { AllowlistPaths = saved })
	AllowlistPaths = append(slices.Clone(saved), regexp.MustCompile(`(?:^|/)codeye-pnpm-lock\.yaml$`))
	got, ok := screenName("a1.0", "pnpm-lock.yaml")
	if !ok || got != "pnpm-lock_yaml.yaml" {
		t.Fatalf("screenName = %q %v", got, ok)
	}
}

// TC-835: a match whose last line crosses a cut of the ordinary scan is
// reported there ending on its first line and by the read check with its
// whole range: one observation remains, the fuller one. The same range
// from both stays the scan's observation.
func TestReadCheckKeepsTheFullerRangeOfOneMatch(t *testing.T) {
	files := map[string][]byte{"main.go": []byte("package main\n"), "keys.txt": []byte("a\nb\nc\nd\ne\nf\n")}
	scan := func(end int) map[string]anypacktest.Recorded {
		return map[string]anypacktest.Recorded{".": readReport(nil, nil, templateRecord("private-key", "keys.txt", 2, end))}
	}
	read := func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
		pieces, _ := readPieces(t, spec)
		return readReport(pieces, nil, templateRecord("private-key", pieceOf("keys.txt", 0), 2, 5))
	}
	p := replay(t, replayCase{files: files, scans: scan(2), read: read})
	if p.res.Status != domain.TaskSucceeded || len(p.doc.Observations) != 1 {
		t.Fatalf("%s/%s %+v", p.res.Status, p.res.Reason, p.doc.Observations)
	}
	if o := p.doc.Observations[0]; o.Location.StartLine != 2 || o.Location.EndLine != 5 || o.RawRef.Execution != execRead {
		t.Fatalf("observation %+v", o)
	}
	p = replay(t, replayCase{files: files, scans: scan(5), read: read})
	if len(p.doc.Observations) != 1 || p.doc.Observations[0].RawRef.Execution != execScan || p.doc.Observations[0].Location.EndLine != 5 {
		t.Fatalf("same range: %+v", p.doc.Observations)
	}
}

// TC-836: the read check's report records are stored in byte order with
// the trailer last, whatever order gitleaks' workers printed them in; a
// stream that is not records and a trailer stays as captured.
func TestReadStdoutIsStoredInOneOrder(t *testing.T) {
	recs := []string{templateRecord(readMarkRule, "p0/b.go", 3, 3), templateRecord(readMarkRule, "p0/a.go", 9, 9), templateRecord("private-key", "p1/a.go", 2, 4)}
	trailer := `{"codeye_end":true,"findings":3}` + "\n"
	var want string
	for _, perm := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 0, 2}, {1, 2, 0}} {
		var b strings.Builder
		for _, i := range perm {
			b.WriteString(recs[i])
		}
		b.WriteString(trailer)
		r := &executor.Result{Stdout: executor.Stream{Data: []byte(b.String())}}
		orderReadStdout(r)
		if want == "" {
			want = string(r.Stdout.Data)
		}
		if string(r.Stdout.Data) != want || !strings.HasSuffix(want, trailer) || len(want) != b.Len() {
			t.Fatalf("order %v: %q", perm, r.Stdout.Data)
		}
	}
	for _, in := range []string{recs[1] + recs[0], recs[1] + recs[0] + trailer[:len(trailer)-1], "noise\n" + recs[0] + trailer} {
		r := &executor.Result{Stdout: executor.Stream{Data: []byte(in)}}
		if orderReadStdout(r); string(r.Stdout.Data) != in {
			t.Fatalf("reordered %q", in)
		}
	}
	r := &executor.Result{Stdout: executor.Stream{Data: []byte(recs[1] + recs[0] + trailer), Truncated: true}}
	if orderReadStdout(r); string(r.Stdout.Data) != recs[1]+recs[0]+trailer {
		t.Fatal("a truncated stream was reordered")
	}
}

// TC-837: the screen of a default allowlist file leaves out the generic
// rules (GenericRules) only in checksum manifests (HashManifests), and
// never uses the repository's .gitleaksignore: a generic rule's report on
// go.sum flags nothing; one on a vendored source file or an svg flags it;
// a provider rule's report on a lock file flags it even when an ignore
// entry names it.
func TestAllowlistScreenIgnoresGenericRulesOnlyInHashManifests(t *testing.T) {
	files := map[string][]byte{"main.go": []byte("package main\n"), "go.sum": []byte("example.test/x v1.0.0 h1:abc=\n"),
		"vendor/github.com/acme/conf/config.go": []byte("package conf\n"), "img/logo.svg": []byte("<svg/>\n"),
		"package-lock.json": []byte("{}\n"), ".gitleaksignore": []byte("package-lock.json:aws-access-token:1\n")}
	p := replay(t, replayCase{files: files, scans: map[string]anypacktest.Recorded{".": readReport(nil, nil)}, read: func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
		pieces, _ := readPieces(t, spec)
		var extra []string
		for _, pc := range pieces {
			switch {
			case strings.HasSuffix(pc.Rel, "/go.sum.codeye"), strings.HasSuffix(pc.Rel, "/config.go"), strings.HasSuffix(pc.Rel, "/logo.svg.codeye"):
				extra = append(extra, templateRecord("generic-api-key", pc.Rel, 1, 1))
			case strings.HasSuffix(pc.Rel, "/codeye-package-lock.json"):
				extra = append(extra, templateRecord("aws-access-token", pc.Rel, 1, 1))
			}
		}
		if len(extra) != 4 {
			t.Fatalf("pieces %+v", pieces)
		}
		return readReport(pieces, nil, extra...)
	}})
	d := p.doc
	if p.res.Status != domain.TaskSucceeded || len(d.Observations) != 0 || !slices.Contains(d.Coverage.ProcessedPaths, "go.sum") ||
		slices.Contains(d.Coverage.ProcessedPaths, "package-lock.json") || slices.Contains(d.Coverage.ProcessedPaths, "vendor/github.com/acme/conf/config.go") ||
		slices.Contains(d.Coverage.ProcessedPaths, "img/logo.svg") || d.Coverage.Units[UnitFlaggedAllowlist] != 3 {
		t.Fatalf("%s/%s %+v %+v", p.res.Status, p.res.Reason, d.Coverage, d.Observations)
	}
}

// The checksum manifests are default allowlist names, and the default
// allowlist names that are not checksum manifests are not among them.
func TestHashManifestsAreAllowlistedNames(t *testing.T) {
	for _, n := range HashManifests {
		if !Allowlisted(n) || !Allowlisted("sub/"+n) || !hashManifest("sub/"+n) {
			t.Fatalf("%s", n)
		}
	}
	for _, p := range []string{"go.mod", "go.work", "vendor/modules.txt", "gradle.lockfile", "vendor/github.com/x/y/z.go", "node_modules/a/index.js",
		"venv/lib/python3.12/site.py", "img/logo.svg", ".gitleaks.toml", "a-1.0.dist-info/METADATA", "uv.lock", "Cargo.lock"} {
		if hashManifest(p) {
			t.Fatalf("%s is taken as a checksum manifest", p)
		}
	}
}
