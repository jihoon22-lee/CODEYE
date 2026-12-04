package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// recordingScanner is a BaseScanner that records the tree it was given
// (path to content) and answers with run, after reports adds hits for the
// files whose text holds a marker. Unless run fails or lists Read itself, it
// shows it read every file but unread.
type recordingScanner struct {
	skip    string
	unread  string
	max     int64
	marker  string
	run     BaseScanRun
	block   bool
	seen    map[string]string
	workDir string
	timeout time.Duration
}

func (r *recordingScanner) Reads(p string) bool { return p != r.skip }

func (r *recordingScanner) MaxFileBytes() int64 {
	if r.max == 0 {
		return 1 << 30
	}
	return r.max
}

func (r *recordingScanner) Scan(ctx context.Context, work, tree string, timeout time.Duration) BaseScanRun {
	r.seen, r.workDir, r.timeout = map[string]string{}, work, timeout
	_ = filepath.WalkDir(tree, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(tree, p)
			r.seen[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	if r.block {
		<-ctx.Done()
		return BaseScanRun{Analyzer: "fake", Failed: BaseTimeBudget}
	}
	out := r.run
	if out.Analyzer == "" {
		out.Analyzer = "fake"
	}
	if out.Failed == "" && out.Read == nil {
		for p := range r.seen {
			if p != r.unread {
				out.Read = append(out.Read, p)
			}
		}
	}
	for p, text := range r.seen {
		if r.marker == "" {
			continue
		}
		for i, line := range strings.Split(text, "\n") {
			if strings.Contains(line, r.marker) {
				out.Hits = append(out.Hits, BaseHit{Path: p, Rule: "fake-rule", StartLine: i + 1, EndLine: i + 1})
			}
		}
	}
	return out
}

// baseScanRepo is changeRepo whose base keep.go also holds a line with
// marker, which the pull request removes with the guard.
func baseScanRepo(t *testing.T, marker string) (root, data, base, head string) {
	t.Helper()
	root, data = fixture(t)
	git(t, root, "init", "-b", "main")
	put(t, root, "keep.go", "package p\n\nvar seed = \""+marker+"\"\n\nfunc A() int {\n\tif x == nil {\n\t\treturn 0\n\t}\n\treturn 1\n}\n")
	put(t, root, "gone.go", "package p\n\nfunc Gone() {}\n")
	put(t, root, "old/name.go", "package old\n\nconst Name = \"stay\"\nconst Other = 1\n")
	put(t, root, "skip.go", "package p\n\nconst S = 1\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "base")
	base = git(t, root, "rev-parse", "HEAD")
	git(t, root, "checkout", "-b", "feature")
	put(t, root, "keep.go", "package p\n\nfunc A() int {\n\treturn 1\n}\n")
	put(t, root, "added.go", "package p\n\nfunc New() {}\n")
	put(t, root, "skip.go", "package p\n\nconst S = 2\n")
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "old", "name.go")); err != nil {
		t.Fatal(err)
	}
	put(t, root, "new/name.go", "package old\n\nconst Name = \"stay\"\nconst Other = 2\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-m", "change")
	head = git(t, root, "rev-parse", "HEAD")
	git(t, root, "update-ref", "refs/pull/7/head", head)
	git(t, root, "checkout", "-f", "main")
	return root, data, base, head
}

func baseScanOptions(t *testing.T, root, base, head string, s BaseScanner) GitOptions {
	return GitOptions{Executable: gitBin(t), AllowedLocalRoot: root, Timeout: time.Minute, PullRequest: 7, ExpectSHA: head, BaseSHA: base, ScanBase: true, BaseScanner: s}
}

func entryOf(b *BaseScan, p string) BaseScanEntry {
	for _, f := range b.Files {
		if f.Path == p {
			return f
		}
	}
	return BaseScanEntry{}
}

// TC-800: the acquisition writes the merge-base version of every changed
// file whose removed lines could be sent (not a deleted, added or binary
// file; a renamed file at its base path) for the secrets analyzer, keeps
// its verdicts beside the change context (rule and base lines, never the
// text), removes the scan tree and reads the result back on a pinned retry.
func TestBaseScanRecordsTheAnalyzerVerdictPerFile(t *testing.T) {
	marker := "MARK" + "ER-" + strings.Repeat("q", 6)
	root, data, base, head := baseScanRepo(t, marker)
	sc := &recordingScanner{marker: marker, skip: "skip.go", run: BaseScanRun{Version: "8.30.1"}}
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), baseScanOptions(t, root, base, head, sc))
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	keys := make([]string, 0, len(sc.seen))
	for k := range sc.seen {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// The base versions: whole files (the key name on the same line as the
	// value, a multi-line key), never the head text.
	if !slices.Equal(keys, []string{"keep.go", "old/name.go"}) || !strings.Contains(sc.seen["keep.go"], marker) || !strings.Contains(sc.seen["old/name.go"], "Other = 1") {
		t.Fatalf("scanned tree %v", keys)
	}
	b := s.BaseScan
	if b == nil || b.Validate(s.Change.Digest) != nil || b.Analyzer != "fake" || b.Version != "8.30.1" {
		t.Fatalf("scan %+v", b)
	}
	if f := entryOf(b, "keep.go"); f.State != BaseFlagged || len(f.Findings) != 1 || f.Findings[0] != (BaseFinding{Rule: "fake-rule", StartLine: 3, EndLine: 3}) {
		t.Fatalf("keep.go %+v", f)
	}
	if f := entryOf(b, "old/name.go"); f.State != BaseClean {
		t.Fatalf("renamed %+v", f)
	}
	if f := entryOf(b, "skip.go"); f.State != BaseNotScanned || f.Reason != BaseNotRead {
		t.Fatalf("a path the analyzer does not read %+v", f)
	}
	for _, p := range []string{"gone.go", "added.go", "new/name.go"} {
		if entryOf(b, p).Path != "" {
			t.Fatalf("%s is a candidate", p)
		}
	}
	if _, err := os.Stat(sc.workDir); !os.IsNotExist(err) {
		t.Fatal("the scan tree was left behind")
	}
	raw, err := os.ReadFile(filepath.Join(s.Root, BaseScanFile))
	if err != nil || strings.Contains(string(raw), marker) {
		t.Fatalf("stored scan holds the text: %v", err)
	}
	if again := LoadBaseScan(s.Root, s.Change.Digest); again == nil || again.Validate(s.Change.Digest) != nil || entryOf(again, "keep.go").State != BaseFlagged {
		t.Fatal("a pinned retry does not read the scan back")
	}
	if LoadBaseScan(s.Root, strings.Repeat("0", 64)) != nil || LoadBaseScan(t.TempDir(), s.Change.Digest) != nil {
		t.Fatal("a scan of another change, or none, was read")
	}
	if state, why := (*BaseScan)(nil).Verdict("keep.go"); state != BaseNotScanned || why != BaseNotRecorded {
		t.Fatal("no scan is not not_recorded")
	}
	for _, e := range s.Manifest.Entries {
		if strings.Contains(e.Path, BaseScanFile) || strings.HasPrefix(e.Path, "base-scan") {
			t.Fatal("the scan is a snapshot entry")
		}
	}
}

// TC-813: "no report" is not "read and found nothing". A file the
// analyzer gave no sign of reading (one it skipped by its own rules) is not
// scanned, never clean, and a sign of reading a file it was not given
// discards the scan.
func TestBaseScanCleanNeedsProofOfReading(t *testing.T) {
	root, data, base, head := baseScanRepo(t, "plain")
	sc := &recordingScanner{unread: "old/name.go"}
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), baseScanOptions(t, root, base, head, sc))
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if f := entryOf(s.BaseScan, "old/name.go"); f.State != BaseNotScanned || f.Reason != BaseNotRead {
		t.Fatalf("a file the analyzer did not show it read %+v", f)
	}
	if f := entryOf(s.BaseScan, "keep.go"); f.State != BaseClean {
		t.Fatalf("a file it read %+v", f)
	}
	if s.BaseScan.Validate(s.Change.Digest) != nil {
		t.Fatal("invalid scan")
	}
	root, data, base, head = baseScanRepo(t, "plain")
	sc = &recordingScanner{run: BaseScanRun{Read: []string{"keep.go", "elsewhere.go"}}}
	s, err = AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), baseScanOptions(t, root, base, head, sc))
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	for _, p := range []string{"keep.go", "old/name.go"} {
		if f := entryOf(s.BaseScan, p); f.State != BaseNotScanned || f.Reason != BaseScanFailed {
			t.Fatalf("%s after a sign about another file %+v", p, f)
		}
	}
}

// TC-816: a base file larger than the analyzer reads as one piece is not
// written for it and ends not scanned (size_budget): a match across a cut
// of its pieces would go unreported while the rest reads clean.
func TestBaseScanSkipsFilesLargerThanOnePiece(t *testing.T) {
	root, data, base, head := baseScanRepo(t, "plain")
	oldName := "package old\n\nconst Name = \"stay\"\nconst Other = 1\n"
	sc := &recordingScanner{max: int64(len(oldName))}
	s, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), baseScanOptions(t, root, base, head, sc))
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if _, ok := sc.seen["keep.go"]; ok || len(sc.seen) != 2 {
		t.Fatalf("written %v", sc.seen)
	}
	if f := entryOf(s.BaseScan, "keep.go"); f.State != BaseNotScanned || f.Reason != BaseSizeBudget {
		t.Fatalf("a file over one piece %+v", f)
	}
	if f := entryOf(s.BaseScan, "old/name.go"); f.State != BaseClean {
		t.Fatalf("a file of one piece %+v", f)
	}
}

// TC-801: without a secrets analyzer, past the scan's own budgets or when
// the analyzer fails, the acquisition keeps its snapshot and every file
// is not scanned with the reason; only an unconfirmed cleanup is
// recovery_required.
func TestBaseScanNeverFailsTheAcquisition(t *testing.T) {
	marker := "MARK" + "ER-" + strings.Repeat("z", 6)
	root, data, base, head := baseScanRepo(t, marker)
	cases := []struct {
		name    string
		scanner BaseScanner
		tune    func(*GitOptions)
		want    string
	}{
		{"no analyzer", nil, nil, BaseScannerMissing},
		{"analyzer failed", &recordingScanner{run: BaseScanRun{Failed: BaseScanFailed}}, nil, BaseScanFailed},
		{"report about another file", &recordingScanner{run: BaseScanRun{Hits: []BaseHit{{Path: "elsewhere.go", Rule: "r", StartLine: 1, EndLine: 1}}}}, nil, BaseScanFailed},
		{"past its time", &recordingScanner{block: true}, func(o *GitOptions) { o.BaseScanTimeout = 2 * time.Second }, BaseTimeBudget},
		{"past its size", &recordingScanner{}, func(o *GitOptions) { o.BaseScanBytes = 8 }, BaseSizeBudget},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := baseScanOptions(t, root, base, head, tc.scanner)
			if tc.tune != nil {
				tc.tune(&o)
			}
			start := time.Now()
			s, err := AcquireGit(context.Background(), fileURL(root), "", filepath.Join(data, strings.ReplaceAll(tc.name, " ", "-")), DefaultLimits(), o)
			if err != nil {
				t.Fatalf("acquisition failed: %v", err)
			}
			cleanupSnapshot(t, s)
			if find(s, "added.go").SHA256 == "" || !s.Change.Available() {
				t.Fatal("the snapshot is not usable")
			}
			if f := entryOf(s.BaseScan, "keep.go"); f.State != BaseNotScanned || f.Reason != tc.want {
				t.Fatalf("keep.go %+v", f)
			}
			if _, err := os.Stat(filepath.Join(s.Root, "recovery-required")); err == nil {
				t.Fatal("recovery marker")
			}
			if time.Since(start) > 30*time.Second {
				t.Fatal("the scan delayed the acquisition past its budget")
			}
		})
	}
	o := baseScanOptions(t, root, base, head, uncertainScanner{})
	if _, err := AcquireGit(context.Background(), fileURL(root), "", filepath.Join(data, "uncertain"), DefaultLimits(), o); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("unconfirmed cleanup: %v", err)
	}
	// A controller that does not read the scan gets none.
	o = baseScanOptions(t, root, base, head, &recordingScanner{})
	o.ScanBase = false
	s, err := AcquireGit(context.Background(), fileURL(root), "", filepath.Join(data, "off"), DefaultLimits(), o)
	if err != nil {
		t.Fatal(err)
	}
	cleanupSnapshot(t, s)
	if s.BaseScan != nil {
		t.Fatal("scanned without the controller reading it")
	}
	if _, err := os.Stat(filepath.Join(s.Root, BaseScanFile)); !os.IsNotExist(err) {
		t.Fatal("a scan file without a scan")
	}
}

type uncertainScanner struct{}

func (uncertainScanner) Reads(string) bool { return true }

func (uncertainScanner) MaxFileBytes() int64 { return 1 << 30 }
func (uncertainScanner) Scan(context.Context, string, string, time.Duration) BaseScanRun {
	return BaseScanRun{Uncertain: true, Failed: BaseTimeBudget}
}

// A stored scan that does not keep its shape is not read.
func TestBaseScanValidation(t *testing.T) {
	d := strings.Repeat("a", 64)
	good := BaseScan{SchemaVersion: BaseScanVersion, ChangeDigest: d, Files: []BaseScanEntry{{Path: "a.go", State: BaseClean}, {Path: "b.go", State: BaseFlagged, Findings: []BaseFinding{{Rule: "r", StartLine: 2, EndLine: 2}}},
		{Path: "c.go", State: BaseNotScanned, Reason: BaseTimeBudget}}}
	if good.Validate(d) != nil {
		t.Fatal("a valid scan was refused")
	}
	for name, edit := range map[string]func(*BaseScan){
		"other digest":         func(b *BaseScan) { b.ChangeDigest = strings.Repeat("b", 64) },
		"unsorted":             func(b *BaseScan) { b.Files[0], b.Files[1] = b.Files[1], b.Files[0] },
		"flagged without hits": func(b *BaseScan) { b.Files[1].Findings = nil },
		"clean with a reason":  func(b *BaseScan) { b.Files[0].Reason = BaseTimeBudget },
		"unknown reason":       func(b *BaseScan) { b.Files[2].Reason = "tired" },
		"bad line":             func(b *BaseScan) { b.Files[1].Findings[0].StartLine = 0 },
		"bad path":             func(b *BaseScan) { b.Files[0].Path = "../a.go" },
	} {
		b := good
		b.Files = slices.Clone(good.Files)
		b.Files[1].Findings = slices.Clone(good.Files[1].Findings)
		edit(&b)
		if b.Validate(d) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-801: base text never stays beside a snapshot unnoticed: a scan tree
// that cannot be removed fails the acquisition, and its cleanup removes
// the acquisition's root with the tree.
func TestBaseScanTreeThatStaysFailsTheAcquisition(t *testing.T) {
	root, data, base, head := baseScanRepo(t, "plain")
	removeScanTree = func(string) error { return errors.New("cannot remove") }
	t.Cleanup(func() { removeScanTree = Remove })
	sc := &recordingScanner{}
	_, err := AcquireGit(context.Background(), fileURL(root), "", data, DefaultLimits(), baseScanOptions(t, root, base, head, sc))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(sc.workDir); !os.IsNotExist(err) {
		t.Fatalf("the scan tree stayed: %v", err)
	}
}
