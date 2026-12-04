//go:build !windows

package gitleaks

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Tree scans of the merge-base text (A116) through the real executor. The
// CI tests use a fake gitleaks (a shell script): it reports every line
// holding treeMarker as a finding in the CODEYE template, and the read mark
// of the --config file where it is, so the argv, the report parsing, the
// budgets and the process cleanup are those of a real run. Like gitleaks it
// skips, without a word, files it takes for binary (a zip header here) and,
// here, files over 4 KiB. The real-tool test needs CODEYE_TEST_GITLEAKS.

const treeMarker = "LEAK" + "MARK"

// fakeReport is the fake's scan: for every file it reads, one template
// record for the first line with the marker and one for the read mark
// (MARKLINE and MARKFILE, if set, override its line and file), then the
// trailer, exit 3 with findings.
const fakeReport = `prev=
for a in "$@"; do
  [ "$prev" = --config ] && cfg=$a
  prev=$a
done
mark=$(sed -n "s/^regex = '''\(.*\)'''$/\1/p" "$cfg")
[ -n "$mark" ] || exit 8
n=0
record() {
  printf '{"rule":"%s","file":"%s","symlink":"","start_line":%s,"end_line":%s,"start_column":1,"end_column":2,"entropy":3.0000}\n' "$1" "$2" "$3" "$3"
  n=$((n+1))
}
for f in $(find . -type f | sort); do
  f=${f#./}
  [ -r "$f" ] || continue
  [ "$(head -c 2 "$f")" = PK ] && continue
  [ "$(wc -c < "$f")" -gt ${SKIPOVER:-4096} ] && continue
  line=$(grep -n ` + treeMarker + ` "$f" | head -n 1 | cut -d: -f1)
  [ -n "$line" ] && record fake-rule "$f" "$line"
  line=$(grep -n "$mark" "$f" | cut -d: -f1)
  [ -n "$line" ] && record codeye-read-mark "${MARKFILE:-$f}" "${MARKLINE:-$line}"
done
printf '{"codeye_end":true,"findings":%s}\n' "$n"
[ "$n" -gt 0 ] && exit 3
exit 0
`

// fakeGitleaks is an executable that answers `version` and runs scan for
// `dir`.
func fakeGitleaks(t *testing.T, version, scan string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gitleaks")
	// The executor gives a tool its own directory as PATH; the fake's shell
	// tools live in the system's.
	body := "#!/bin/sh\nPATH=/usr/bin:/bin\ncase \"$1\" in\nversion) printf '%s\\n' '" + version + "'; exit 0;;\ndir) ;;\n*) exit 9;;\nesac\n" + scan
	if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// MaxFileBytesOf is the largest base file the analyzer takes.
func MaxFileBytesOf(t *testing.T) int64 {
	a, err := New(Settings{Executable: "/bin/true"})
	if err != nil {
		t.Fatal(err)
	}
	return a.MaxFileBytes()
}

// resultRunner records every spec and result of the real executor.
type resultRunner struct {
	specs   []executor.Spec
	results []executor.Result
}

func (r *resultRunner) Run(ctx context.Context, spec executor.Spec) executor.Result {
	res := (&executor.Executor{}).Run(ctx, spec)
	r.specs, r.results = append(r.specs, spec), append(r.results, res)
	return res
}

// treeOf writes files into work/tree.
func treeOf(t *testing.T, files map[string]string) (work, tree string) {
	t.Helper()
	work = filepath.Join(t.TempDir(), "base-scan")
	tree = filepath.Join(work, "tree")
	for p, text := range files {
		dest := filepath.Join(tree, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return work, tree
}

func scanWith(t *testing.T, exe string, files map[string]string, timeout time.Duration) (source.BaseScanRun, *resultRunner, string) {
	t.Helper()
	return scanLocked(t, exe, files, "", timeout)
}

// scanLocked is scanWith that makes the tree file locked unreadable just
// before the scan runs (after the read marks are written), as a file the
// analyzer cannot open.
func scanLocked(t *testing.T, exe string, files map[string]string, locked string, timeout time.Duration) (source.BaseScanRun, *resultRunner, string) {
	t.Helper()
	a, err := New(Settings{Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	work, tree := treeOf(t, files)
	r := &resultRunner{}
	var run executor.Runner = r
	if locked != "" {
		run = lockingRunner{r, filepath.Join(tree, filepath.FromSlash(locked))}
	}
	return a.ScanTree(context.Background(), run, work, tree, timeout), r, tree
}

// lockingRunner removes every permission of a file before a `dir` run.
type lockingRunner struct {
	*resultRunner
	path string
}

func (l lockingRunner) Run(ctx context.Context, spec executor.Spec) executor.Result {
	if len(spec.Args) > 0 && spec.Args[0] == "dir" {
		if err := os.Chmod(l.path, 0); err != nil {
			panic(err)
		}
	}
	return l.resultRunner.Run(ctx, spec)
}

// TC-802: a tree scan runs the head scan's argv with the root "." in the
// tree (configuration, template and the empty ignore directory outside
// it), parses the template report into hits by tree path, and skips what
// gitleaks does not read as text (its default allowlist, the ignore file
// at the root).
func TestTreeScanReadsTheTemplateReport(t *testing.T) {
	exe := fakeGitleaks(t, "v8.30.1", fakeReport)
	got, r, tree := scanWith(t, exe, map[string]string{"pkg/a.go": "package pkg\n\nvar k = \"" + treeMarker + "\"\n", "b.go": "package b\n"}, time.Minute)
	if got.Failed != "" || got.Uncertain || got.Analyzer != Name || got.Version != "8.30.1" ||
		!slices.Equal(got.Hits, []source.BaseHit{{Path: "pkg/a.go", Rule: "fake-rule", StartLine: 3, EndLine: 3}}) ||
		!slices.Equal(got.Read, []string{"b.go", "pkg/a.go"}) {
		t.Fatalf("scan %+v", got)
	}
	// The mark is on a line of its own after the text, the text unchanged.
	if b, err := os.ReadFile(filepath.Join(tree, "b.go")); err != nil || !strings.HasPrefix(string(b), "package b\ncodeyereadmark") || strings.Count(string(b), "\n") != 2 {
		t.Fatalf("marked file %q %v", b, err)
	}
	if len(r.specs) != 2 || !slices.Equal(r.specs[0].Args, []string{"version"}) {
		t.Fatalf("executions %+v", r.specs)
	}
	scan := r.specs[1]
	if scan.Dir != tree || scan.Args[0] != "dir" || ScanRoot(scan.Args) != "." || !slices.Contains(scan.Args, "--redact=100") || !slices.Contains(scan.Args, "--ignore-gitleaks-allow") {
		t.Fatalf("scan argv %v in %s", scan.Args, scan.Dir)
	}
	for i, a := range scan.Args {
		if a == "--config" || a == "--report-template" || a == "--gitleaks-ignore-path" {
			if strings.HasPrefix(scan.Args[i+1], tree) {
				t.Fatalf("%s inside the scanned tree", a)
			}
		}
		if a == "--config" {
			// The head scan's configuration plus the read-mark rule only.
			if b, err := os.ReadFile(scan.Args[i+1]); err != nil || !strings.HasPrefix(string(b), Config) || strings.Count(string(b), "[[rules]]") != 1 || !strings.Contains(string(b), readMarkRule) {
				t.Fatalf("configuration %q %v", b, err)
			}
		}
	}
	for _, res := range r.results {
		if res.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("cleanup %s", res.Cleanup)
		}
	}
	// A clean tree exits 0 with no hit.
	if got, _, _ := scanWith(t, exe, map[string]string{"c.go": "package c\n"}, time.Minute); got.Failed != "" || len(got.Hits) != 0 {
		t.Fatalf("clean %+v", got)
	}
	a, _ := New(Settings{Executable: exe})
	for p, want := range map[string]bool{"pkg/a.go": true, ".gitleaksignore": false, "go.sum": false, "node_modules/x/y.js": false, "sub/.gitleaksignore": true} {
		if a.Reads(p) != want {
			t.Errorf("Reads(%q) = %v", p, !want)
		}
	}
}

// TC-814, TC-817: a file gitleaks skips by its own rules (one it takes for
// binary, an oversized one, one it cannot open) is reported by nobody; without its read mark it is not
// among the files read, so it can never be clean. A mark on another line
// shows nothing; a mark for a file the tree does not hold discards the
// scan.
func TestTreeScanReadsOnlyWhatShowsItsMark(t *testing.T) {
	exe := fakeGitleaks(t, "v8.30.1", fakeReport)
	got, _, _ := scanWith(t, exe, map[string]string{"plain.go": "package p\n", "archive.go": "PK\x03\x04 package p\n",
		"big.go": "package p\n// " + strings.Repeat("a", 5000) + "\n"}, time.Minute)
	if got.Failed != "" || len(got.Hits) != 0 || !slices.Equal(got.Read, []string{"plain.go"}) {
		t.Errorf("skipped files %+v", got)
	}
	if os.Geteuid() != 0 {
		got, _, _ = scanLocked(t, exe, map[string]string{"plain.go": "package p\n", "locked.go": "package p\n"}, "locked.go", time.Minute)
		if got.Failed != "" || !slices.Equal(got.Read, []string{"plain.go"}) {
			t.Fatalf("a file it cannot open %+v", got)
		}
	}
	// A file the mark makes larger than one gitleaks piece is never read
	// whole, even when its mark is reported.
	exe = fakeGitleaks(t, "v8.30.1", "SKIPOVER=1000000\n"+fakeReport)
	got, _, _ = scanWith(t, exe, map[string]string{"one.go": strings.Repeat("a", int(MaxFileBytesOf(t))-1) + "\n", "two.go": strings.Repeat("a", int(MaxFileBytesOf(t))+1) + "\n"}, time.Minute)
	if got.Failed != "" || !slices.Equal(got.Read, []string{"one.go"}) {
		t.Errorf("one piece and more %+v", got)
	}
	for name, tc := range map[string]struct {
		env  string
		want string
	}{
		"mark on another line": {"MARKLINE=1", ""},
		"mark of another file": {"MARKFILE=elsewhere.go", source.BaseScanFailed},
	} {
		exe := fakeGitleaks(t, "v8.30.1", tc.env+"\n"+fakeReport)
		got, _, _ := scanWith(t, exe, map[string]string{"a.go": "package a\n\nfunc A() {}\n"}, time.Minute)
		if got.Failed != tc.want || len(got.Read) != 0 || len(got.Hits) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// TC-803: a scan past its time budget is stopped, its process group killed
// and confirmed gone (the result is time_budget, not uncertain), within
// the budget plus the executor's grace; a report that does not hold
// together, a failed run or an untested build is scan_failed, an overlong
// report size_budget. None of them is a scan.
func TestTreeScanFailuresAreNotScans(t *testing.T) {
	start := time.Now()
	got, r, _ := scanWith(t, fakeGitleaks(t, "v8.30.1", "sleep 30 &\nwait\n"), map[string]string{"a.go": "package a\n"}, 2*time.Second)
	if got.Failed != source.BaseTimeBudget || got.Uncertain || len(got.Hits) != 0 {
		t.Fatalf("timed out %+v", got)
	}
	last := r.results[len(r.results)-1]
	if last.Status != executor.StatusTimedOut || last.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("stopped scan %s %s", last.Status, last.Cleanup)
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("the stop took %v", took)
	}
	for name, tc := range map[string]struct {
		version, scan, want string
	}{
		"exit 1":              {"v8.30.1", "exit 1\n", source.BaseScanFailed},
		"leaks without hits":  {"v8.30.1", "printf '{\"codeye_end\":true,\"findings\":0}\\n'\nexit 3\n", source.BaseScanFailed},
		"hits without leaks":  {"v8.30.1", strings.Replace(fakeReport, "exit 3", "exit 0", 1), source.BaseScanFailed},
		"no trailer":          {"v8.30.1", "exit 0\n", source.BaseScanFailed},
		"trailer count":       {"v8.30.1", "printf '{\"codeye_end\":true,\"findings\":2}\\n'\nexit 0\n", source.BaseScanFailed},
		"unparsed line":       {"v8.30.1", "echo not-json\nprintf '{\"codeye_end\":true,\"findings\":0}\\n'\nexit 0\n", source.BaseScanFailed},
		"unversioned build":   {"version is set by build process", fakeReport, source.BaseScanFailed},
		"untested series":     {"v8.31.0", fakeReport, source.BaseScanFailed},
		"report past budget":  {"v8.30.1", "head -c 5000000 /dev/zero | tr '\\000' a\nexit 0\n", source.BaseSizeBudget},
		"path outside a tree": {"v8.30.1", "printf '{\"rule\":\"r\",\"file\":\"../x.go\",\"symlink\":\"\",\"start_line\":1,\"end_line\":1,\"start_column\":1,\"end_column\":2,\"entropy\":3.0000}\\n{\"codeye_end\":true,\"findings\":1}\\n'\nexit 3\n", source.BaseScanFailed},
	} {
		got, _, _ := scanWith(t, fakeGitleaks(t, tc.version, tc.scan), map[string]string{"a.go": "package a\n\nvar k = \"" + treeMarker + "\"\n"}, time.Minute)
		if got.Failed != tc.want || got.Uncertain || len(got.Hits) != 0 || len(got.Read) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// TC-804: the real gitleaks finds, in merge-base text, a credential of a
// format the review's pattern screens do not know (a Sidekiq Enterprise
// credential, 17 characters, generated here, never committed), reports its
// rule and line, and no captured stream holds the value. The files it
// skips by its own rules (a zip header, paths of its global allowlist)
// show no read mark; one with a NUL byte it reads.
func TestRealGitleaksTreeScan(t *testing.T) {
	exe := testGitleaks(t)
	token := contribsysValue(rand.New(rand.NewPCG(7, 11)))
	got, r, _ := scanWith(t, exe, map[string]string{"pkg/client.go": "package pkg\n\nfunc init() {\n\tos.Setenv(\"BUNDLE_GEMS__CONTRIBSYS__COM\", \"" + token + "\")\n}\n",
		"pkg/plain.go": "package pkg\n\nfunc Plain() {}\n", "pkg/zip.go": "PK\x03\x04 package pkg\n", "go.sum": "x v1.0.0 h1:x\n",
		"node_modules/x/m.js": "module.exports = 1\n", "pkg/nul.go": "package pkg\x00\n"}, time.Minute)
	if got.Failed != "" || got.Uncertain || len(got.Hits) != 1 || got.Hits[0].Path != "pkg/client.go" || got.Hits[0].StartLine != 4 || got.Hits[0].Rule != "sidekiq-secret" ||
		!slices.Equal(got.Read, []string{"pkg/client.go", "pkg/nul.go", "pkg/plain.go"}) {
		t.Errorf("scan %+v", got)
	}
	// A file it cannot open is never read, whatever else the scan says.
	if os.Geteuid() != 0 {
		locked, _, _ := scanLocked(t, exe, map[string]string{"pkg/plain.go": "package pkg\n", "pkg/locked.go": "package pkg\n"}, "pkg/locked.go", time.Minute)
		// 8.30.1 skips it without a word and exits as for a clean tree.
		if locked.Failed != "" || !slices.Equal(locked.Read, []string{"pkg/plain.go"}) {
			t.Fatalf("a file it cannot open: %+v", locked)
		}
	}
	for _, res := range r.results {
		if strings.Contains(string(res.Stdout.Data)+string(res.Stderr.Data), token) {
			t.Fatal("a stream holds the value")
		}
	}
}

// TC-815: gitleaks 8.30.1 reads a file in pieces (100,000 bytes, then up
// to 25,000 more looking for a blank line) and a match across a cut is not
// reported, while the read mark in the last piece is. A file whose
// credential crosses the cut must therefore never come back read with no
// finding: it is either reported or not read.
func TestRealGitleaksCutFileIsNeverClean(t *testing.T) {
	exe := testGitleaks(t)
	token := contribsysValue(rand.New(rand.NewPCG(3, 5)))
	text := acrossCut(token, 125_000)
	if len(text) <= 125_000 || !strings.Contains(text[:125_000], token[:8]) || strings.Contains(text[:125_000], token) {
		t.Fatalf("the value does not cross the cut (%d bytes)", len(text))
	}
	got, _, _ := scanWith(t, exe, map[string]string{"pkg/big.go": text, "pkg/plain.go": "package pkg\n"}, time.Minute)
	if got.Failed != "" || !slices.Contains(got.Read, "pkg/plain.go") {
		t.Fatalf("scan %+v", got)
	}
	if len(got.Hits) == 0 && slices.Contains(got.Read, "pkg/big.go") {
		t.Fatalf("a credential across the cut ends read and clean: %+v", got)
	}
	// The largest file it takes is one piece: a credential on its last
	// line, with and without the final newline, is found.
	a, _ := New(Settings{Executable: exe})
	for _, end := range []string{"\n", ""} {
		line := "\tos.Setenv(\"BUNDLE_GEMS__CONTRIBSYS__COM\", \"" + token + "\")" + end
		text := strings.Repeat("// a comment line that is not a secret\n", 2600)
		text = text[:int(a.MaxFileBytes())-len(line)-1] + "\n" + line
		if int64(len(text)) != a.MaxFileBytes() {
			t.Fatalf("%d bytes", len(text))
		}
		got, _, _ := scanWith(t, exe, map[string]string{"pkg/max.go": text}, time.Minute)
		if got.Failed != "" || len(got.Hits) != 1 || !slices.Equal(got.Read, []string{"pkg/max.go"}) {
			t.Fatalf("the largest file (final newline %q): %+v", end, got)
		}
	}
}

// acrossCut is a Go file of comment lines without a blank line whose
// credential line holds value so that the byte at cut falls inside it,
// with more lines after.
func acrossCut(value string, cut int) string {
	line := "\tos.Setenv(\"BUNDLE_GEMS__CONTRIBSYS__COM\", \"" + value + "\")\n"
	start := cut - strings.Index(line, value) - 8
	var b strings.Builder
	b.WriteString("package pkg\n\nfunc init() {\n")
	const filler = "\t// a comment line that is not a secret\n"
	for start-b.Len() >= 2*len(filler) {
		b.WriteString(filler)
	}
	rest := start - b.Len()
	b.WriteString("\t//" + strings.Repeat("x", rest-4) + "\n")
	b.WriteString(line)
	for range 20 {
		b.WriteString(filler)
	}
	b.WriteString("}\n")
	return b.String()
}

// contribsysValue is a made-up value of the Sidekiq Enterprise credential
// shape: two runs of eight hex digits, generated at run time.
func contribsysValue(r *rand.Rand) string {
	b := make([]byte, 17)
	for i := range b {
		b[i] = "0123456789abcdef"[r.IntN(16)]
	}
	b[8] = ':'
	return string(b)
}
