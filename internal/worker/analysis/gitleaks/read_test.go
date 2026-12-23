package gitleaks

import (
	"bytes"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Read check of the head scan (A117). The CI tests answer its scans the
// way gitleaks 8.30.1 does (read_real_test.go measures the real tool): a
// mark record on each piece's last line, the trailer and the log summary.

// isReadScan reports a scan of the read check's copy (its argv carries
// gitleaks' own --timeout).
func isReadScan(s executor.Spec) bool { return isScan(s) && slices.Contains(s.Args, "--timeout") }

var markRule = regexp.MustCompile(`(?m)^regex = '''(codeyereadmark[0-9a-f]{32})'''$`)

// readPiece is one piece file of a read check scan.
type readPiece struct {
	Rel      string
	Text     []byte
	MarkLine int
}

// readPieces lists the piece files of a read check scan and its mark.
func readPieces(t *testing.T, spec executor.Spec) ([]readPiece, string) {
	t.Helper()
	i := slices.Index(spec.Args, "--config")
	cfg, err := os.ReadFile(spec.Args[i+1])
	if err != nil {
		t.Fatal(err)
	}
	m := markRule.FindSubmatch(cfg)
	if m == nil || !strings.HasPrefix(string(cfg), Config) {
		t.Fatalf("read check configuration %q", cfg)
	}
	var out []readPiece
	err = filepath.WalkDir(spec.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(spec.Dir, p)
		if !bytes.HasSuffix(b, append(append([]byte{}, m[1]...), '\n')) {
			t.Fatalf("piece %s does not end with the mark", rel)
		}
		out = append(out, readPiece{Rel: filepath.ToSlash(rel), Text: b, MarkLine: bytes.Count(b, []byte("\n"))})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Rel < out[b].Rel })
	return out, string(m[1])
}

// templateRecord is one record of the CODEYE report template.
func templateRecord(rule, file string, start, end int) string {
	return fmt.Sprintf(`{"rule":%q,"file":%q,"symlink":"","start_line":%d,"end_line":%d,"start_column":1,"end_column":20,"entropy":3.5000}`, rule, file, start, end) + "\n"
}

// readReport is a read check scan's streams: the mark of every piece keep
// accepts and the extra records.
func readReport(pieces []readPiece, keep func(readPiece) bool, extra ...string) anypacktest.Recorded {
	var b strings.Builder
	n := 0
	for _, p := range pieces {
		if keep == nil || keep(p) {
			b.WriteString(templateRecord(readMarkRule, p.Rel, p.MarkLine, p.MarkLine))
			n++
		}
	}
	for _, e := range extra {
		b.WriteString(e)
		n++
	}
	b.WriteString(`{"codeye_end":true,"findings":` + strconv.Itoa(n) + "}\n")
	stderr := "10:11PM INF scanned ~300 bytes (300 bytes) in 4.4ms\n10:11PM WRN leaks found: " + strconv.Itoa(n) + "\n"
	exit := ExitCodeLeaks
	if n == 0 {
		stderr, exit = "10:11PM INF scanned ~0 bytes (0 bytes) in 1ms\n10:11PM INF no leaks found\n", 0
	}
	return anypacktest.Recorded{Stdout: []byte(b.String()), Stderr: []byte(stderr), Exit: exit}
}

// markAll shows every piece read with no report.
func markAll(t *testing.T, spec executor.Spec) anypacktest.Recorded {
	pieces, _ := readPieces(t, spec)
	return readReport(pieces, nil)
}

// pieceOf is the piece file of snapshot path p (piece k).
func pieceOf(p string, k int) string { return "p" + strconv.Itoa(k) + "/" + p }

// TC-820: pieces are whole lines of at most one gitleaks piece, and a match
// that ends on its first line or is at most pieceOverlap bytes long lies
// whole in the last piece starting at or before it. A file is refused
// exactly when some line cannot be held so (linesHeld).
func TestPiecesHoldEveryShortOrSingleLineMatch(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	for round := range 40 {
		var b bytes.Buffer
		size := 1000 + r.IntN(400_000)
		for b.Len() < size {
			n := r.IntN(120)
			if r.IntN(50) == 0 {
				n = r.IntN(30_000)
			}
			b.WriteString(strings.Repeat("x", n))
			if r.IntN(10) > 0 || b.Len() >= size {
				b.WriteByte('\n')
			}
		}
		data := b.Bytes()
		if round%2 == 1 {
			data = data[:len(data)-1]
		}
		pieces, ok := splitPieces(data)
		if !ok {
			t.Fatalf("round %d: refused", round)
		}
		if pieces[0].start != 0 || pieces[len(pieces)-1].end != len(data) {
			t.Fatalf("round %d: pieces %v do not span the file", round, pieces)
		}
		for i, p := range pieces {
			if p.end-p.start > pieceText || (p.start > 0 && data[p.start-1] != '\n') || (p.end < len(data) && data[p.end-1] != '\n') ||
				p.line != bytes.Count(data[:p.start], []byte("\n"))+1 {
				t.Fatalf("round %d: piece %d %+v", round, i, p)
			}
			if i > 0 && (p.start <= pieces[i-1].start || p.start > pieces[i-1].end-pieceOverlap+1) {
				t.Fatalf("round %d: pieces %+v then %+v", round, pieces[i-1], p)
			}
		}
		holder := func(s int) span {
			j := sort.Search(len(pieces), func(i int) bool { return pieces[i].start > s }) - 1
			return pieces[j]
		}
		for range 2000 {
			s := r.IntN(len(data))
			e := min(len(data), s+1+r.IntN(pieceOverlap))
			if h := holder(s); e > h.end {
				t.Fatalf("round %d: match [%d,%d) of %d bytes not in %+v", round, s, e, e-s, h)
			}
			lineEnd := bytes.IndexByte(data[s:], '\n')
			if lineEnd < 0 {
				lineEnd = len(data)
			} else {
				lineEnd += s + 1
			}
			if h := holder(s); lineEnd > h.end {
				t.Fatalf("round %d: line match [%d,%d) not in %+v", round, s, lineEnd, h)
			}
		}
	}
	one := bytes.Repeat([]byte("a\n"), pieceText/2)
	if p, ok := splitPieces(one); !ok || len(p) != 1 || len(one) != pieceText {
		t.Fatalf("one piece: %v %v", p, ok)
	}
	if p, ok := splitPieces(append(one, 'b')); !ok || len(p) != 2 {
		t.Fatalf("one byte more: %v %v", p, ok)
	}
	if _, ok := splitPieces(append(append([]byte("x\n"), bytes.Repeat([]byte("y"), pieceText+10)...), '\n')); ok {
		t.Fatal("a line longer than a piece was cut")
	}
	// Long lines: refused exactly when a line and what a short match may
	// reach past its end do not fit one piece. A line of more than 67,185
	// bytes (its newline included) with more text after it blocks the file.
	for round := range 300 {
		var b bytes.Buffer
		size := 120_000 + r.IntN(300_000)
		for b.Len() < size {
			n := r.IntN(200)
			switch r.IntN(12) {
			case 0:
				n = 30_000 + r.IntN(40_000)
			case 1:
				n = 60_000 + r.IntN(12_000)
			}
			b.WriteString(strings.Repeat("y", n))
			b.WriteByte('\n')
		}
		data := b.Bytes()
		_, ok := splitPieces(data)
		if want := linesHeld(data); ok != want {
			t.Fatalf("round %d: split %v, want %v", round, ok, want)
		}
	}
	long := bytes.Repeat([]byte("z"), pieceText-pieceOverlap+1)
	head := bytes.Repeat([]byte("a\n"), 20_000)
	if _, ok := splitPieces(slices.Concat(head, long, []byte("\n"), bytes.Repeat([]byte("b\n"), 20_000))); ok {
		t.Fatal("a line of 67,186 bytes with text after it was cut")
	}
	if _, ok := splitPieces(slices.Concat(head, long[5:], []byte("\n"), bytes.Repeat([]byte("b\n"), 20_000))); !ok {
		t.Fatal("a line of 67,181 bytes was refused")
	}
}

// linesHeld is the piece-fit condition of decision A117 (docs/analyzers/structure.md#gitleaks) computed directly: every line
// [u, v) fits one piece together with the line start at or after
// v-1+pieceOverlap (or the end of the data), or data is one piece.
func linesHeld(data []byte) bool {
	if len(data) <= pieceText {
		return true
	}
	var starts []int
	for i, c := range data {
		if c == '\n' && i+1 < len(data) {
			starts = append(starts, i+1)
		}
	}
	u := 0
	for _, v := range append(starts, len(data)) {
		reach := len(data)
		if i := sort.SearchInts(starts, v-1+pieceOverlap); i < len(starts) {
			reach = starts[i]
		}
		if reach-u > pieceText {
			return false
		}
		u = v
	}
	return true
}

// TC-821: a default allowlist file is copied under the first name the
// allowlist does not match that keeps the rule path conditions.
func TestScreenNamesLeaveTheAllowlist(t *testing.T) {
	for p, want := range map[string]string{
		"go.mod": "go.mod.codeye", "sub/go.sum": "go.sum.codeye", "web/package-lock.json": "codeye-package-lock.json",
		"pnpm-lock.yaml": "codeye-pnpm-lock.yaml", "vendor/github.com/x/y/z.go": "z.go", "node_modules/a/index.js": "index.js",
		".gitleaks.toml": "_gitleaks_toml.toml", "conf/gitleaks.toml": "gitleaks_toml.toml", "img/logo.svg": "logo.svg.codeye",
		"db/Database.refactorlog": "codeye-screen.refactorlog", "lib/jquery-3.7.1.min.js": "codeye-jquery-3.7.1.min.js",
		"build/verification-metadata.xml": "verification-metadata_xml.xml", "venv/lib/python3.12/site.py": "site.py",
	} {
		if !Allowlisted(p) {
			t.Fatalf("%s is not allowlisted", p)
		}
		got, ok := screenName("a1.0", p)
		if !ok || got != want || Allowlisted("a1.0/"+got) {
			t.Fatalf("screenName(%q) = %q %v, want %q", p, got, ok, want)
		}
		for _, re := range RulePaths {
			if re.MatchString("a1.0/"+got) != re.MatchString(p) {
				t.Fatalf("%s: %s changes %s", p, got, re)
			}
		}
	}
}

// TC-822: a read check report the scans would have dropped by the
// repository .gitleaksignore is dropped too: its fingerprint is in the
// ignore file of every scan root holding the file.
func TestIgnoredMirrorsTheIgnoreFile(t *testing.T) {
	fx := anypacktest.New(t, "", anypacktest.Text(map[string]string{
		".gitleaksignore": "# comment\nsrc/a.py:aws-access-token:3\n  src\\b.py:aws-access-token:1  \nabc123:src/c.py:aws-access-token:2\n",
		"src/a.py":        "x\n", "src/b.py": "x\n", "src/c.py": "x\n",
		"src/.gitleaksignore": "src/a.py:aws-access-token:3\n",
	}), domain.Scope{})
	files := anypack.Files(fx.Job, nil, false)
	sets := ignoreSets(fx.Job.Snapshot.SnapshotDir, files, []string{".", "src"})
	for _, c := range []struct {
		roots []string
		path  string
		line  int
		want  bool
	}{
		{[]string{"."}, "src/a.py", 3, true},
		{[]string{"."}, "src/a.py", 4, false},
		{[]string{"."}, "src/b.py", 1, true},
		{[]string{"."}, "src/c.py", 2, false},
		{[]string{".", "src"}, "src/a.py", 3, true},
		{[]string{".", "src"}, "src/b.py", 1, false},
		{[]string{"other"}, "src/a.py", 3, false},
	} {
		if got := ignored(sets, c.roots, c.path, "aws-access-token", c.line); got != c.want {
			t.Fatalf("ignored(%v, %s:%d) = %v", c.roots, c.path, c.line, got)
		}
	}
}

// TC-823: a batch's report is read strictly. Marks on each piece's last
// line show it read; reports map to snapshot lines and only the piece that
// holds a match's start keeps it; a report inside the mark is dropped and
// one running into it ends on the last text line. A report about a file
// it was not given, disagreeing counts or an exit of 1 count nothing, and
// gitleaks stopping at --timeout is the time budget.
func TestBatchVerdictReadsTheReportStrictly(t *testing.T) {
	file := &readFile{Entry: source.Entry{Path: "big.go"}}
	refs := func() map[string]*pieceRef {
		return map[string]*pieceRef{
			"p0/big.go": {File: file, Line: 1, MarkLine: 101, Next: 61},
			"p1/big.go": {File: file, Line: 61, MarkLine: 81},
		}
	}
	result := func(rec anypacktest.Recorded) *executor.Result {
		code := rec.Exit
		return &executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed,
			Stdout: executor.Stream{Data: rec.Stdout, TotalBytes: int64(len(rec.Stdout))}, Stderr: executor.Stream{Data: rec.Stderr, TotalBytes: int64(len(rec.Stderr))}}
	}
	pieces := []readPiece{{Rel: "p0/big.go", MarkLine: 101}, {Rel: "p1/big.go", MarkLine: 81}}
	rs := refs()
	verdict, hits := batchVerdict(result(readReport(pieces, nil,
		templateRecord("generic-api-key", "p0/big.go", 10, 10),   // kept: line 10
		templateRecord("generic-api-key", "p0/big.go", 70, 71),   // the next piece holds it
		templateRecord("generic-api-key", "p1/big.go", 10, 11),   // kept: lines 70-71
		templateRecord("private-key", "p1/big.go", 79, 81),       // runs into the mark: lines 139-140
		templateRecord("generic-api-key", "p1/big.go", 81, 81))), // inside the mark
		rs, execRead)
	if verdict != "" || !rs["p0/big.go"].Read || !rs["p1/big.go"].Read {
		t.Fatalf("verdict %q refs %+v %+v", verdict, rs["p0/big.go"], rs["p1/big.go"])
	}
	var got []string
	for _, h := range hits {
		got = append(got, h.Rule+":"+strconv.Itoa(h.StartLine)+"-"+strconv.Itoa(h.EndLine))
		if h.Path != "big.go" || h.Exec != execRead || h.StreamSHA256 == "" || h.ByteEnd <= h.ByteStart {
			t.Fatalf("hit %+v", h)
		}
	}
	if want := []string{"generic-api-key:10-10", "generic-api-key:70-71", "private-key:139-140"}; !slices.Equal(got, want) {
		t.Fatalf("hits %v, want %v", got, want)
	}
	// A mark on another line shows nothing.
	rs = refs()
	if v, _ := batchVerdict(result(readReport([]readPiece{{Rel: "p0/big.go", MarkLine: 100}, {Rel: "p1/big.go", MarkLine: 81}}, nil)), rs, execRead); v != "" || rs["p0/big.go"].Read || !rs["p1/big.go"].Read {
		t.Fatalf("mark elsewhere: %q %+v", v, rs["p0/big.go"])
	}
	for name, c := range map[string]struct {
		rec  anypacktest.Recorded
		want string
	}{
		"unknown file": {readReport(append(pieces, readPiece{Rel: "p0/other.go", MarkLine: 2}), nil), UnitReadFailed},
		"exit 1":       {func() anypacktest.Recorded { r := readReport(pieces, nil); r.Exit = 1; return r }(), UnitReadFailed},
		"count": {func() anypacktest.Recorded {
			r := readReport(pieces, nil)
			r.Stderr = []byte("10:11PM INF scanned ~1 bytes (1 bytes) in 1ms\n10:11PM WRN leaks found: 3\n")
			return r
		}(), UnitReadFailed},
		"skipped": {func() anypacktest.Recorded {
			r := readReport(pieces, nil)
			r.Stderr = append([]byte("10:11PM WRN skipping file: permission denied\n"), r.Stderr...)
			return r
		}(), UnitReadFailed},
		"own timeout": {anypacktest.Recorded{Exit: 1, Stdout: []byte(`{"codeye_end":true,"findings":0}` + "\n"),
			Stderr: []byte("10:11PM ERR failed scan directory error=\"context deadline exceeded\"\n10:11PM WRN scanned ~1 bytes (1 bytes)\n10:11PM WRN partial scan completed in 1s\n10:11PM WRN no leaks found in partial scan\n")}, UnitReadTimeBudget},
	} {
		rs := refs()
		if v, hits := batchVerdict(result(c.rec), rs, execRead); v != c.want || hits != nil {
			t.Fatalf("%s: %q %v", name, v, hits)
		}
	}
	if v, _ := batchVerdict(nil, refs(), execRead); v != UnitReadFailed {
		t.Fatalf("no execution: %q", v)
	}
}

// TC-824: a report of the read check the scans did not make becomes an
// observation pointing into the read check's stream; one they made is not
// repeated. The copy is gone after the task.
func TestReadCheckAddsWhatTheScansMissed(t *testing.T) {
	p := replay(t, replayCase{files: cleanFiles(), scans: map[string]anypacktest.Recorded{".": anypacktest.LoadCapture(t, "clean")},
		read: func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
			pieces, _ := readPieces(t, spec)
			return readReport(pieces, nil, templateRecord("generic-api-key", pieceOf("main.go", 0), 3, 3))
		}})
	if p.res.Status != domain.TaskSucceeded || p.doc.Outcome.ExitClass != obsdoc.ExitSuccessWithFindings || len(p.doc.Observations) != 1 {
		t.Fatalf("%s/%s %+v %+v", p.res.Status, p.res.Reason, p.doc.Outcome, p.doc.Observations)
	}
	o := p.doc.Observations[0]
	if o.Location.Path != "main.go" || o.Location.StartLine != 3 || o.RawRef.Execution != execRead || o.RuleID != "generic-api-key" ||
		!slices.Equal(p.doc.Coverage.ProcessedPaths, []string{"README.md", "config/app.yaml", "main.go"}) {
		t.Fatalf("observation %+v coverage %+v", o, p.doc.Coverage)
	}
	if _, err := os.Stat(filepath.Join(p.fx.Job.Scratch, "analyzers", Name, "read")); !os.IsNotExist(err) {
		t.Fatalf("the read copy stayed: %v", err)
	}
	// The scans' own findings, reported again by the read check (and
	// twice by two overlapping pieces), stay four observations.
	p = replay(t, replayCase{scans: findings(t), read: func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
		pieces, _ := readPieces(t, spec)
		return readReport(pieces, nil, templateRecord("aws-access-token", pieceOf("config/settings.yaml", 0), 2, 2), templateRecord("aws-access-token", pieceOf("src/app.py", 0), 3, 3))
	}})
	if p.res.Status != domain.TaskSucceeded || len(p.doc.Observations) != 4 {
		t.Fatalf("%s/%s %d observations", p.res.Status, p.res.Reason, len(p.doc.Observations))
	}
	for _, o := range p.doc.Observations {
		if o.RawRef.Execution != execScan {
			t.Fatalf("observation from %s", o.RawRef.Execution)
		}
	}
}

// TC-825: a text file whose mark is not reported is not processed (the
// review withholds it) and the envelope says so; the task still succeeds.
// The default allowlist files are screened: a provider rule's report there
// flags the file without a finding; a generic rule's report (hashes of
// go.sum) does not, nor does the repository's .gitleaksignore clear one.
func TestFilesNotShownReadAreNotProcessed(t *testing.T) {
	p := replay(t, replayCase{scans: findings(t), read: func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
		pieces, _ := readPieces(t, spec)
		var flag, generic string
		for _, pc := range pieces {
			switch {
			case strings.HasSuffix(pc.Rel, "/codeye-package-lock.json"):
				flag = templateRecord("aws-access-token", pc.Rel, 1, 1)
			case strings.HasSuffix(pc.Rel, "/go.sum.codeye"):
				generic = templateRecord("generic-api-key", pc.Rel, 1, 1)
			}
		}
		return readReport(pieces, func(pc readPiece) bool { return pc.Rel != pieceOf("README.md", 0) }, flag, generic)
	}})
	d := p.doc
	if p.res.Status != domain.TaskSucceeded || len(d.Observations) != 4 || slices.Contains(d.Coverage.ProcessedPaths, "README.md") || slices.Contains(d.Coverage.ProcessedPaths, "package-lock.json") ||
		!slices.Contains(d.Coverage.ProcessedPaths, "go.sum") || d.Coverage.Units[UnitNotShownRead] != 1 || d.Coverage.Units[UnitFlaggedAllowlist] != 1 || d.Coverage.Units[UnitScreenedAllowlist] != 3 ||
		!slices.Contains(d.Limitations, LimFilesNotShownRead) || !slices.Contains(d.Limitations, LimAllowlistFlagged) || d.Target.Properties[PropReadProof] != ReadProofMarkedPieces {
		t.Fatalf("%s/%s coverage %+v limitations %v", p.res.Status, p.res.Reason, d.Coverage, d.Limitations)
	}
}

// TC-826: the read check stopped by its own time budget (gitleaks exits
// at --timeout) leaves the files of that batch and the later ones not
// read, never clean, and the task succeeds with the earlier batches. When
// no file was shown read the task fails as an unusable secrets result.
func TestReadCheckTimeBudgetLeavesFilesUnread(t *testing.T) {
	saved := readBatchBytes
	readBatchBytes = 1
	t.Cleanup(func() { readBatchBytes = saved })
	stopped := anypacktest.Recorded{Exit: 1, Stdout: []byte(`{"codeye_end":true,"findings":0}` + "\n"),
		Stderr: []byte("10:11PM ERR failed scan directory error=\"context deadline exceeded\"\n10:11PM WRN partial scan completed in 1s\n")}
	calls := 0
	p := replay(t, replayCase{files: cleanFiles(), scans: map[string]anypacktest.Recorded{".": anypacktest.LoadCapture(t, "clean")},
		read: func(t *testing.T, spec executor.Spec) anypacktest.Recorded {
			calls++
			if calls > 1 {
				return stopped
			}
			return markAll(t, spec)
		}})
	d := p.doc
	// README.md (a guidance document) and main.go come first; each file is
	// a batch of its own here.
	if p.res.Status != domain.TaskSucceeded || calls != 3 || !slices.Equal(d.Coverage.ProcessedPaths, []string{"README.md"}) || d.Coverage.Units[UnitReadTimeBudget] != 2 ||
		!slices.Contains(d.Limitations, LimFilesNotShownRead) || len(d.Executions) != 5 || d.Executions[2].Name != readExecName(0, 3) || d.Executions[4].Name != readExecName(2, 3) {
		t.Fatalf("%s/%s calls %d coverage %+v executions %d", p.res.Status, p.res.Reason, calls, d.Coverage, len(d.Executions))
	}
	p = replay(t, replayCase{files: cleanFiles(), scans: map[string]anypacktest.Recorded{".": anypacktest.LoadCapture(t, "clean")},
		read: func(*testing.T, executor.Spec) anypacktest.Recorded { return stopped }})
	if p.res.Status != domain.TaskFailed || p.res.Reason != LimFilesNotShownRead || p.doc.Coverage.ProcessedPaths != nil {
		t.Fatalf("nothing read: %s/%s %+v", p.res.Status, p.res.Reason, p.doc.Coverage)
	}
}

// TC-827: a read check the executor had to stop, cancel or could not
// clean up after, or whose report was cut, fails the task like a scan.
func TestReadCheckExecutionFailuresFailTheTask(t *testing.T) {
	onRead := func(f func(r *executor.Result)) func(executor.Spec, *executor.Result) {
		return func(s executor.Spec, r *executor.Result) {
			if isReadScan(s) {
				f(r)
			}
		}
	}
	for _, c := range []struct {
		name   string
		mutate func(executor.Spec, *executor.Result)
		status domain.TaskStatus
		reason string
	}{
		{"timeout", onRead(func(r *executor.Result) { r.Status, r.ExitCode = executor.StatusTimedOut, nil }), domain.TaskTimedOut, anypack.ReasonTimeout},
		{"cancelled", onRead(func(r *executor.Result) { r.Status, r.ExitCode = executor.StatusCancelled, nil }), domain.TaskCancelled, anypack.ReasonCancelled},
		{"cleanup uncertain", onRead(func(r *executor.Result) { r.Cleanup = executor.CleanupUncertain }), domain.TaskFailed, anypack.ReasonCleanupUncertain},
		{"truncated", onRead(func(r *executor.Result) { r.Stdout.Truncated = true }), domain.TaskFailed, anypack.ReasonOutputTruncated},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := replay(t, replayCase{scans: findings(t), mutate: c.mutate})
			if p.res.Status != c.status || p.res.Reason != c.reason || len(p.doc.Coverage.ProcessedPaths) != 0 {
				t.Fatalf("%s/%s %+v", p.res.Status, p.res.Reason, p.doc.Coverage)
			}
		})
	}
}
