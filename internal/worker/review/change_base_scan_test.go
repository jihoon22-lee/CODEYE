package review

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gitleaks"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The merge-base secrets scan in review requests (A116): removed lines
// travel only from files whose merge-base text the node's secrets
// analyzer read and cleared; the pattern screens stay behind it. Every
// value of a credential shape here is made up at run time from parts.

// contribsysShaped is a made-up value of the Sidekiq Enterprise
// credential shape (two runs of eight hex digits), generated here: 17
// characters, under every length the pattern screens look at. gitleaks
// knows it by the setting's name on the same line (rule sidekiq-secret);
// no pattern screen of the review does.
func contribsysShaped(seed uint64) string {
	r := rand.New(rand.NewPCG(seed, seed+1))
	hex := func() string {
		b := make([]byte, 8)
		for i := range b {
			b[i] = "0123456789abcdef"[r.IntN(16)]
		}
		return string(b)
	}
	return hex() + ":" + hex()
}

// withVerdict is j's merge-base scan with gateway.go's verdict replaced.
func withVerdict(j *analysis.Job, e source.BaseScanEntry) {
	b := clearedBase(j.Snapshot.Change)
	for i := range b.Files {
		if b.Files[i].Path == e.Path {
			b.Files[i] = e
		}
	}
	j.Snapshot.BaseScan = b
}

// TC-805: a pull request that removes a credential of a format only the
// secrets analyzer knows: the pattern screens alone would send it, the
// analyzer's verdict on the merge-base text withholds it. It is in no
// request, the records say base_secret with the counts of the scan and the
// flagged file's base path and rule, and the report names it as a
// change-scope limitation with those (no finding, no value, no line).
func TestCredentialOnlyTheAnalyzerKnowsIsWithheld(t *testing.T) {
	token := contribsysShaped(5)
	removed := []string{"\tos.Setenv(\"BUNDLE_GEMS__CONTRIBSYS__COM\", \"" + token + "\")"}
	// The pattern screens do not know the shape: with a clean scan the
	// lines would travel.
	j := changedModules(t, removed, "")
	s := &roleStage{j: j}
	if blocks, why := s.removedOf(j.Snapshot.Change, j.Snapshot.Change.Files[1]); why != "" || len(blocks) != 1 {
		t.Fatalf("the pattern screens alone withheld it (%q): the test needs a shape only the analyzer knows", why)
	}
	withVerdict(&j, source.BaseScanEntry{Path: "gateway.go", State: source.BaseFlagged, Findings: []source.BaseFinding{{Rule: "sidekiq-secret", StartLine: 11, EndLine: 11}}})
	f := &scriptedCaller{script: validScript(t)}
	runRole(t, j, vetStub{obs: gatewayObservation}, f, "1.27.4")
	if len(f.requests) == 0 {
		t.Fatal("no request")
	}
	for _, q := range f.requests {
		if strings.Contains(string(q.Input)+q.Instructions, token) {
			t.Fatalf("%s request carries the credential", q.Role)
		}
	}
	inv := readRecord(t, j, "investigate")
	c := inv.ChangeContext
	if len(c.RemovedBlocks) != 0 || !slices.Equal(c.RemovedWithheld, []string{record.RemovedWithheldBaseSecret}) || !slices.Contains(inv.Limitations, record.LimRemovedWithheld) ||
		slices.Contains(inv.Limitations, record.LimRemovedSecretScanned) {
		t.Fatalf("record %+v %v", c, inv.Limitations)
	}
	if b := c.BaseScan; b == nil || b.Files != 1 || b.Flagged != 1 || b.Findings != 1 || b.Clean != 0 || b.NotScanned != 0 || b.Analyzer != "gitleaks" ||
		len(b.FlaggedFiles) != 1 || b.FlaggedFiles[0].Path != "gateway.go" || !slices.Equal(b.FlaggedFiles[0].Rules, []string{"sidekiq-secret"}) {
		t.Fatalf("base scan %+v", c.BaseScan)
	}
	r := changeReport(t, changedFlagged(t, removed), &scriptedCaller{script: exampleScript(t)})
	pc := r.PullRequest.Change
	if pc == nil || !slices.Contains(pc.Limitations, "removed_lines_withheld:base_secret") || pc.BaseScan == nil || pc.BaseScan.Flagged != 1 || pc.RemovedBlocks != 0 {
		t.Fatalf("change block %+v", pc)
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	raw, err := report.Marshal(r)
	if err != nil || strings.Contains(string(raw), token) || len(pc.BaseScan.FlaggedFiles) != 1 || pc.BaseScan.FlaggedFiles[0].Path != "gateway.go" || !slices.Equal(pc.BaseScan.FlaggedFiles[0].Rules, []string{"sidekiq-secret"}) {
		t.Fatalf("the report holds the value or not the flagged file: %v %+v", err, pc.BaseScan)
	}
	html, err := report.RenderHTMLAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	md := string(report.RenderMarkdownAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull))
	want := report.Korean.Labels["pr.change_base_scan"]
	if strings.Contains(string(html)+md, token) || !strings.Contains(md, want[:strings.Index(want, "%d")]) || !strings.Contains(md, `gateway\.go\(규칙 sidekiq\-secret\)`) || !strings.Contains(string(html), "gateway.go(규칙 sidekiq-secret)") {
		t.Fatal("the report renders the value or not the scan")
	}
}

// changedFlagged is changedModules with removed lines whose merge-base
// text the analyzer flagged.
func changedFlagged(t *testing.T, removed []string) analysis.Job {
	j := changedModules(t, removed, "")
	withVerdict(&j, source.BaseScanEntry{Path: "gateway.go", State: source.BaseFlagged, Findings: []source.BaseFinding{{Rule: "sidekiq-secret", StartLine: 11, EndLine: 11}}})
	return j
}

// TC-806: removed lines whose merge-base text was not scanned are not sent,
// however ordinary: no secrets analyzer on the node, a scan past its time
// budget, and a snapshot without a scan (a pinned retry of an acquisition
// that predates it). The record says base_not_scanned and why.
func TestRemovedLinesNotScannedAreWithheld(t *testing.T) {
	for _, tc := range []struct {
		name string
		scan func(c *source.ChangeContext) *source.BaseScan
		why  string
	}{
		{"no analyzer", notScanned(source.BaseScannerMissing), source.BaseScannerMissing},
		{"past its time", notScanned(source.BaseTimeBudget), source.BaseTimeBudget},
		{"not recorded", func(*source.ChangeContext) *source.BaseScan { return nil }, source.BaseNotRecorded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := changedModules(t, guard, "")
			j.Snapshot.BaseScan = tc.scan(j.Snapshot.Change)
			f := &scriptedCaller{script: validScript(t)}
			runRole(t, j, vetStub{obs: gatewayObservation}, f, "1.27.4")
			for _, q := range f.requests {
				var in investigateInput
				if q.Role == "investigate" {
					in = decodeAs[investigateInput](t, q)
					if _, ok := removedExcerpt(in.Scope.Excerpts); ok || in.Scope.Change == nil {
						t.Fatalf("investigate %+v", in.Scope.Change)
					}
				}
			}
			inv := readRecord(t, j, "investigate")
			c := inv.ChangeContext
			if len(c.RemovedBlocks) != 0 || !slices.Equal(c.RemovedWithheld, []string{record.RemovedWithheldBaseNotScanned}) || c.BaseScan == nil ||
				c.BaseScan.NotScanned != 1 || !slices.Equal(c.BaseScan.NotScannedReasons, []string{tc.why}) || slices.Contains(inv.Limitations, record.LimRemovedSecretScanned) {
				t.Fatalf("record %+v %+v", c, c.BaseScan)
			}
		})
	}
}

func notScanned(why string) func(c *source.ChangeContext) *source.BaseScan {
	return func(c *source.ChangeContext) *source.BaseScan {
		b := clearedBase(c)
		b.Analyzer, b.Version = "", ""
		for i := range b.Files {
			b.Files[i] = source.BaseScanEntry{Path: b.Files[i].Path, State: source.BaseNotScanned, Reason: why}
		}
		return b
	}
}

// TC-808: a controller that predates the scan (no removed_scan on the job)
// gets no removed line and a record it can read: removed_lines_withheld
// without a reason, no base scan.
func TestControllerBeforeTheScanGetsNoRemovedLines(t *testing.T) {
	j := changedModules(t, guard, "")
	j.PullRequest.RemovedScan = false
	f := &scriptedCaller{script: validScript(t)}
	runRole(t, j, vetStub{obs: gatewayObservation}, f, "1.27.4")
	for _, q := range f.requests {
		if strings.Contains(string(q.Input), `"kind":"removed"`) {
			t.Fatalf("%s request carries removed lines", q.Role)
		}
	}
	inv := readRecord(t, j, "investigate")
	c := inv.ChangeContext
	if len(c.RemovedBlocks) != 0 || len(c.RemovedWithheld) != 0 || c.BaseScan != nil || !slices.Contains(inv.Limitations, record.LimRemovedWithheld) {
		t.Fatalf("record %+v %v", c, inv.Limitations)
	}
}

// TC-809: records written before the scan (removed lines pattern-screened
// only, no base scan) stay valid; a record cannot claim scanned removed
// lines without a clean scan, nor a scan with counts that do not add up or
// an unknown reason.
func TestRecordsBeforeTheScanStayReadable(t *testing.T) {
	j := changedModules(t, guard, "")
	f := &scriptedCaller{script: citingRemoved(t)}
	runRole(t, j, vetStub{obs: gatewayObservation}, f, "1.27.4")
	inv := readRecord(t, j, "investigate")
	if !slices.Contains(inv.Limitations, record.LimRemovedSecretScanned) || !slices.Contains(inv.Limitations, record.LimRemovedPatternScreened) {
		t.Fatalf("limitations %v", inv.Limitations)
	}
	want := expectRecord(j, "investigate")
	old := inv
	c := *inv.ChangeContext
	c.BaseScan = nil
	old.ChangeContext = &c
	old.Limitations = slices.DeleteFunc(slices.Clone(inv.Limitations), func(l string) bool { return l == record.LimRemovedSecretScanned })
	if err := record.Validate(old, want); err != nil {
		t.Fatalf("a record from before the scan: %v", err)
	}
	for name, edit := range map[string]func(r *record.Record){
		"scanned without a scan": func(r *record.Record) {
			c := *r.ChangeContext
			c.BaseScan = nil
			r.ChangeContext = &c
		},
		"counts that do not add up": func(r *record.Record) {
			c := *r.ChangeContext
			b := *c.BaseScan
			b.Clean++
			c.BaseScan = &b
			r.ChangeContext = &c
		},
		"an unknown reason": func(r *record.Record) {
			c := *r.ChangeContext
			b := *c.BaseScan
			b.Files, b.NotScanned, b.NotScannedReasons = b.Files+1, 1, []string{"tired"}
			c.BaseScan = &b
			r.ChangeContext = &c
		},
		"an unknown withheld reason": func(r *record.Record) {
			c := *r.ChangeContext
			c.RemovedWithheld = []string{"base_maybe"}
			r.ChangeContext = &c
			r.Limitations = addLim(r.Limitations, record.LimRemovedWithheld)
		},
	} {
		bad := inv
		bad.Limitations = slices.Clone(inv.Limitations)
		edit(&bad)
		if record.Validate(bad, want) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TC-810: the node finds the secrets analyzer it scans merge-base text
// with through the handlers that wrap the static composite; a handler
// without one has none (every file is then not scanned).
func TestTheNodeFindsItsSecretsAnalyzer(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "gitleaks")
	if err := os.WriteFile(exe, []byte("not run\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := gitleaks.New(gitleaks.Settings{Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	composite, err := pack.NewComposite(a)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := discovery.Wrap(Handler{Static: composite}, discovery.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if got := analysis.TreeScannerOf(wrapped); got != analysis.TreeScanner(a) {
		t.Fatalf("found %v", got)
	}
	if analysis.TreeScannerOf(Handler{Static: vetStub{}}) != nil {
		t.Fatal("a handler without a secrets analyzer has one")
	}
}

// TC-818: a verify or leads request rebuilds the removed text a record
// cites from the change context; it does so only for a file whose
// merge-base text the scan cleared. Flagged, not scanned or no scan at all:
// the excerpt is refused, never rebuilt.
func TestRereadingRemovedTextNeedsTheScanVerdict(t *testing.T) {
	j := changedModules(t, guard, "")
	c := j.Snapshot.Change
	x := record.Excerpt{Kind: record.KindRemoved, Path: "gateway.go", SHA256: c.Digest, Start: 11, End: 13}
	x.ID = record.ExcerptID(j.Snapshot.Digest, x.Path, x.SHA256, x.Start, x.End)
	got, err := (&roleStage{j: j}).withText([]record.Excerpt{x})
	if err != nil || len(got) != 1 || got[0].Text != strings.Join(guard, "\n") {
		t.Fatalf("a cleared file: %+v %v", got, err)
	}
	for name, scan := range map[string]*source.BaseScan{
		"flagged":     changedFlagged(t, guard).Snapshot.BaseScan,
		"not scanned": notScanned(source.BaseTimeBudget)(c),
		"no scan":     nil,
	} {
		j.Snapshot.BaseScan = scan
		if got, err := (&roleStage{j: j}).withText([]record.Excerpt{x}); err == nil || len(got) != 0 {
			t.Errorf("%s: the removed text was rebuilt: %+v", name, got)
		}
	}
}
