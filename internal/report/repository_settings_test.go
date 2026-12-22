package report

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// settingsFileDigest is the digest of the fixture's settings file.
var settingsFileDigest = strings.Repeat("c", 64)

// addSettingsFile puts a root .codeye.yml into the fixture's snapshot
// manifest and rebinds the digests that name the manifest.
func addSettingsFile(t *testing.T, f *fixture) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(f.in.SourceManifest, &m); err != nil {
		t.Fatal(err)
	}
	entry := map[string]any{"path": reposettings.FileName, "kind": "file", "size_bytes": 10, "mode": 420, "sha256": settingsFileDigest, "encoding": "utf-8"}
	m["entries"] = append([]any{entry}, m["entries"].([]any)...)
	src := canonical(t, m)
	digest := domain.Digest(src)
	f.in.SourceManifest, f.in.Snapshot.ManifestDigest = src, digest
	for i := range f.in.Artifacts {
		if f.in.Artifacts[i].Role == "source_manifest" {
			f.in.Artifacts[i].SHA256, f.in.Artifacts[i].SizeBytes = digest, int64(len(src))
		}
	}
	var rm analysis.ResultManifest
	if err := json.Unmarshal(f.in.Bodies[f.in.ResultManifest.ID], &rm); err != nil {
		t.Fatal(err)
	}
	rm.Snapshot.ManifestDigest = digest
	// Every observations document names the manifest digest.
	for i, a := range f.in.Artifacts {
		if a.MediaType != analysis.MediaObservations || f.in.Bodies[a.ID] == nil {
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(f.in.Bodies[a.ID], &doc); err != nil {
			t.Fatal(err)
		}
		doc["snapshot_manifest_digest"] = digest
		body := canonical(t, doc)
		f.in.Bodies[a.ID] = body
		f.in.Artifacts[i].SHA256, f.in.Artifacts[i].SizeBytes = domain.Digest(body), int64(len(body))
		for ti := range rm.Tasks {
			for ai := range rm.Tasks[ti].Artifacts {
				if rm.Tasks[ti].Artifacts[ai].ArtifactID == a.ID {
					rm.Tasks[ti].Artifacts[ai].SHA256, rm.Tasks[ti].Artifacts[ai].SizeBytes = domain.Digest(body), int64(len(body))
				}
			}
		}
		if a.ID == f.docArt {
			f.doc = doc
		}
	}
	f.setManifest(t, rm)
}

// withSettings puts a settings record into the fixture's result manifest;
// a head record of a file adds the file to the snapshot.
func withSettings(t *testing.T, f *fixture, rec reposettings.Record) {
	t.Helper()
	if rec.Source == reposettings.SourceHead && rec.State != reposettings.StateAbsent {
		addSettingsFile(t, f)
	}
	putRecord(t, f, rec)
}

// putRecord puts a settings record into the result manifest as it is.
func putRecord(t *testing.T, f *fixture, rec reposettings.Record) {
	t.Helper()
	var rm analysis.ResultManifest
	if err := json.Unmarshal(f.in.Bodies[f.in.ResultManifest.ID], &rm); err != nil {
		t.Fatal(err)
	}
	rm.RepositorySettings = &rec
	f.setManifest(t, rm)
}

func settingsRecord(exclude []string, rules []reposettings.Rule, excluded int) reposettings.Record {
	return reposettings.Record{State: reposettings.StateApplied, Source: reposettings.SourceHead, SHA256: settingsFileDigest,
		Exclude: exclude, Include: []string{}, DisableRules: rules, Rejected: []reposettings.Rejection{}, IgnoredFiles: []string{}, ExcludedFiles: excluded}
}

// TC-770: an exclusion and a disabled rule take their diagnostics and the
// tool findings resting on them out of the report, count them per entry,
// leave the excluded files out of the analysed count and say so in the
// limitations, the overview and both text formats.
func TestRepositorySettingsSuppressDiagnostics(t *testing.T) {
	base := build(t, newFixture(t, goVet(t)).in, DefaultRegistry())
	if base.RepositorySettings == nil || base.RepositorySettings.State != SettingsNotRecorded || len(base.Observations) != 5 {
		t.Fatalf("without a record: %+v, %d observations", base.RepositorySettings, len(base.Observations))
	}
	f := newFixture(t, goVet(t))
	withSettings(t, f, settingsRecord([]string{"**/*_test.go"}, []reposettings.Rule{{Analyzer: "go.vet", Rule: "copylocks"}}, 2))
	r := build(t, f.in, DefaultRegistry())
	s := r.RepositorySettings
	if s == nil || s.State != reposettings.StateApplied || s.ExcludedFiles != 2 || s.Exclude[0].Files != 2 || s.Exclude[0].Observations != 2 ||
		s.DisableRules[0].Observations != 2 || s.SuppressedObservations != 4 || s.SuppressedFindings != 4 {
		t.Fatalf("section %+v", s)
	}
	if len(r.Observations) != 1 || r.Observations[0].RuleID != "printf" || r.Observations[0].Location.Path != "bad/bad.go" || len(r.Findings) != 1 {
		t.Fatalf("left %d observations, %d findings", len(r.Observations), len(r.Findings))
	}
	if !has(r.Limitations, LimSettingsExcludedFiles+":2") || !has(r.Limitations, LimSettingsRulesDisabled) || has(r.Limitations, LimSettingsRejected) {
		t.Fatalf("limitations %v", r.Limitations)
	}
	// The excluded files are taken out of the analysed count, or the count
	// is unknown when the analyzers did not list the paths they read.
	if p := r.Coverage.ToolProcessedFiles; p != nil && *base.Coverage.ToolProcessedFiles-*p != 2 {
		t.Fatalf("processed %d, without settings %d", *p, *base.Coverage.ToolProcessedFiles)
	}
	attention := map[string]int{}
	for _, a := range r.Overview.Attention {
		attention[a.Code] = a.Count
	}
	if attention["repository_settings_excluded_files"] != 2 || attention["repository_settings_suppressed_observations"] != 4 {
		t.Fatalf("attention %+v", r.Overview.Attention)
	}
	md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean))
	html, err := RenderHTML(r, strings.Repeat("0", 64), Korean)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"저장소 설정", "**/*_test.go", "copylocks", "분석하지 않았습니다", "파일 2개를 분석에서 뺐습니다"} {
		if !strings.Contains(md, want) || !strings.Contains(string(html), strings.ReplaceAll(want, "*", "*")) {
			t.Errorf("rendering lacks %q", want)
		}
	}
}

// TC-1777: the modules the settings left out as a whole are named with
// their language in the section and in both text formats; a record that
// names a module without an excluded source file is not trusted, and a
// section that names one without an exclusion is invalid.
func TestExcludedModulesAreReported(t *testing.T) {
	record := func(f *fixture, pattern string, module reposettings.ExcludedModule) reposettings.Record {
		var m source.Manifest
		if err := json.Unmarshal(f.in.SourceManifest, &m); err != nil {
			t.Fatal(err)
		}
		rec := settingsRecord([]string{pattern}, []reposettings.Rule{}, reposettings.Build(reposettings.Settings{Exclude: []string{pattern}}, domain.Scope{Kind: "full"}).CountExcluded(m))
		rec.ExcludedModules = []reposettings.ExcludedModule{module}
		return rec
	}
	f := newFixture(t, goVet(t))
	withSettings(t, f, record(f, "bad/", reposettings.ExcludedModule{Ecosystem: "go", Path: "bad"}))
	r := build(t, f.in, DefaultRegistry())
	if s := r.RepositorySettings; !slices.Equal(s.ExcludedModules, []reposettings.ExcludedModule{{Ecosystem: "go", Path: "bad"}}) {
		t.Fatalf("section %+v, limitations %v", s, r.Limitations)
	}
	md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean))
	html, err := RenderHTML(r, strings.Repeat("0", 64), Korean)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"markdown": md, "html": string(html)} {
		_, part, ok := strings.Cut(text, "제외 설정으로 분석하지 않은 모듈")
		if !ok || !strings.Contains(part, "Go") || !strings.Contains(part, "bad") {
			t.Errorf("%s does not name the module", name)
		}
	}
	for name, x := range map[string]struct {
		pattern string
		module  reposettings.ExcludedModule
	}{
		"a module the patterns leave in": {"go.mod", reposettings.ExcludedModule{Ecosystem: "go", Path: "bad"}},
		"a language without source":      {"bad/", reposettings.ExcludedModule{Ecosystem: "rust", Path: "bad"}},
		"a directory without source":     {"bad/", reposettings.ExcludedModule{Ecosystem: "go", Path: "none"}},
	} {
		f := newFixture(t, goVet(t))
		withSettings(t, f, record(f, x.pattern, x.module))
		if r := build(t, f.in, DefaultRegistry()); !has(r.Limitations, LimResultManifestRejected+":repository_settings_mismatch") {
			t.Errorf("%s was accepted: %+v", name, r.RepositorySettings)
		}
	}
	for name, edit := range map[string]func(*RepositorySettings){
		"no exclusion": func(s *RepositorySettings) { s.Exclude, s.ExcludedFiles = []SettingsExclusion{}, 0 },
		"twice":        func(s *RepositorySettings) { s.ExcludedModules = append(s.ExcludedModules, s.ExcludedModules[0]) },
		"no path":      func(s *RepositorySettings) { s.ExcludedModules = []reposettings.ExcludedModule{{Ecosystem: "go"}} },
	} {
		bad, s := r, *r.RepositorySettings
		s.ExcludedModules = slices.Clone(s.ExcludedModules)
		edit(&s)
		bad.RepositorySettings = &s
		if validRepositorySettings(bad) == nil {
			t.Errorf("a section with %s passed", name)
		}
	}
}

// TC-771: a record the snapshot or the pull request contradicts (a wrong
// excluded count, a base record on a branch run) rejects the result
// manifest; nothing is filtered by it.
func TestRepositorySettingsRecordMismatch(t *testing.T) {
	f := newFixture(t, goVet(t))
	withSettings(t, f, settingsRecord([]string{"**/*_test.go"}, []reposettings.Rule{}, 3))
	r := build(t, f.in, DefaultRegistry())
	if !has(r.Limitations, LimResultManifestRejected+":repository_settings_mismatch") || r.RepositorySettings.State != SettingsNotRecorded || len(r.Observations) != 0 {
		t.Fatalf("limitations %v section %+v", r.Limitations, r.RepositorySettings)
	}
	f = newFixture(t, goVet(t))
	rec := settingsRecord([]string{}, []reposettings.Rule{}, 0)
	rec.State, rec.SHA256 = reposettings.StateAbsent, ""
	rec.Source, rec.BaseSHA, rec.PullRequestChange = reposettings.SourceBase, strings.Repeat("a", 40), reposettings.ChangeUnchanged
	withSettings(t, f, rec)
	r = build(t, f.in, DefaultRegistry())
	if !has(r.Limitations, LimResultManifestRejected+":repository_settings_mismatch") {
		t.Fatalf("a base record on a branch run was accepted: %v", r.Limitations)
	}

	// The record's state and digest must be the snapshot's file.
	mismatch := func(name string, withFile bool, rec reposettings.Record) {
		t.Helper()
		f := newFixture(t, goVet(t))
		if withFile {
			addSettingsFile(t, f)
		}
		putRecord(t, f, rec)
		r := build(t, f.in, DefaultRegistry())
		if !has(r.Limitations, LimResultManifestRejected+":repository_settings_mismatch") || len(r.Observations) != 0 {
			t.Fatalf("%s was accepted: %v", name, r.Limitations)
		}
	}
	applied := settingsRecord([]string{"**/*_test.go"}, []reposettings.Rule{}, 2)
	mismatch("an applied record without the file in the snapshot", false, applied)
	other := applied
	other.SHA256 = strings.Repeat("e", 64)
	mismatch("an applied record of another file", true, other)
	absent := settingsRecord([]string{}, []reposettings.Rule{}, 0)
	absent.State, absent.SHA256 = reposettings.StateAbsent, ""
	mismatch("an absent record over a snapshot with the file", true, absent)
	ignored := absent
	ignored.State, ignored.SHA256 = reposettings.StateIgnored, settingsFileDigest
	mismatch("an ignored record without the file", false, ignored)

	// A pull request: the head digest and the change must be the snapshot's.
	pr := func(rec reposettings.Record, withFile bool) []string {
		f := newFixture(t, goVet(t))
		if withFile {
			addSettingsFile(t, f)
		}
		f.in.PullRequest = testPin(domain.PullRequestFile{Path: reposettings.FileName, Status: "added"})
		putRecord(t, f, rec)
		r, err := Build(f.in, DefaultRegistry())
		if err != nil {
			return []string{err.Error()}
		}
		return r.Limitations
	}
	base := settingsRecord([]string{}, []reposettings.Rule{}, 0)
	base.State, base.SHA256 = reposettings.StateAbsent, ""
	base.Source, base.BaseSHA, base.HeadSHA256, base.PullRequestChange = reposettings.SourceBase, strings.Repeat("1", 40), settingsFileDigest, reposettings.ChangeChanged
	if l := pr(base, true); has(l, LimResultManifestRejected+":repository_settings_mismatch") || len(l) > 0 && strings.HasPrefix(l[0], "report_input_invalid") {
		t.Fatalf("a pull request that adds the file was refused: %v", l)
	}
	for name, edit := range map[string]func(*reposettings.Record){
		"another head digest":       func(r *reposettings.Record) { r.HeadSHA256 = strings.Repeat("e", 64) },
		"the change said unchanged": func(r *reposettings.Record) { r.PullRequestChange = reposettings.ChangeUnchanged },
	} {
		rec := base
		edit(&rec)
		if l := pr(rec, true); !has(l, LimResultManifestRejected+":repository_settings_mismatch") {
			t.Fatalf("pull request with %s was accepted: %v", name, l)
		}
	}
	if l := pr(base, false); !has(l, LimResultManifestRejected+":repository_settings_mismatch") {
		t.Fatalf("a head digest without the file in the snapshot was accepted: %v", l)
	}
}

// TC-772: states without an effect filter nothing; a refused file and
// refused entries are reported with their reasons; secrets diagnostics are
// never filtered.
func TestRepositorySettingsStatesAndSecrets(t *testing.T) {
	for _, state := range []string{reposettings.StateAbsent, reposettings.StateIgnored, reposettings.StateRejected} {
		f := newFixture(t, goVet(t))
		rec := settingsRecord([]string{}, []reposettings.Rule{}, 0)
		rec.State = state
		switch state {
		case reposettings.StateAbsent:
			rec.SHA256 = ""
		case reposettings.StateRejected:
			rec.Reason = reposettings.ReasonUnsupportedSyntax
		}
		withSettings(t, f, rec)
		r := build(t, f.in, DefaultRegistry())
		if r.RepositorySettings.State != state || len(r.Observations) != 5 || has(r.Limitations, LimResultManifestRejected) {
			t.Fatalf("%s: section %+v, %d observations, %v", state, r.RepositorySettings, len(r.Observations), r.Limitations)
		}
		if (state == reposettings.StateRejected) != has(r.Limitations, LimSettingsRejected) {
			t.Fatalf("%s: limitations %v", state, r.Limitations)
		}
		md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean))
		if state == reposettings.StateRejected && !strings.Contains(md, "지원하지 않는 YAML 문법") {
			t.Fatalf("the refusal reason is not rendered")
		}
	}
	f := newFixture(t, goVet(t))
	rec := settingsRecord([]string{}, []reposettings.Rule{{Analyzer: "go.vet", Rule: "printf"}}, 0)
	rec.Rejected = []reposettings.Rejection{{Entry: reposettings.KeyDisableRules, Analyzer: "secrets.gitleaks", Index: 0, Value: "generic-api-key", Reason: reposettings.ReasonSecretsNotDisabled}}
	withSettings(t, f, rec)
	r := build(t, f.in, DefaultRegistry())
	if len(r.Observations) != 2 || !has(r.Limitations, LimSettingsRejected) || r.RepositorySettings.DisableRules[0].Observations != 3 {
		t.Fatalf("%d observations, %v, %+v", len(r.Observations), r.Limitations, r.RepositorySettings)
	}

	// The secrets analyzer's diagnostics stay whatever the settings say.
	a := reposettings.Build(reposettings.Settings{Exclude: []string{"bad/"}, DisableRules: []reposettings.Rule{{Analyzer: "secrets.gitleaks", Rule: "generic-api-key"}}}, domain.Scope{Kind: "full"})
	s := &RepositorySettings{Exclude: []SettingsExclusion{{Pattern: "bad/"}}, DisableRules: []SettingsRule{{Analyzer: "secrets.gitleaks", Rule: "generic-api-key"}}}
	c := Contribution{Observations: []Observation{{ID: "o1", Tool: "secrets.gitleaks", RuleID: "generic-api-key", Location: &ObservationLocation{Path: "bad/bad.go"}}}}
	settingsFilter(&c, "gitleaks", a, s)
	if len(c.Observations) != 1 || s.SuppressedObservations != 0 {
		t.Fatal("a secrets diagnostic was filtered")
	}
	settingsFilter(&c, "go-vet", a, s)
	if len(c.Observations) != 0 || s.Exclude[0].Observations != 1 {
		t.Fatal("the same diagnostic of another task was not filtered")
	}
}

// TC-770: files the settings exclude that an analyzer did list as
// processed are not counted as analysed in the headline count; the
// analyzer's own row keeps what the tool read.
func TestRepositorySettingsLeaveExcludedFilesOutOfTheAnalysedCount(t *testing.T) {
	plain := build(t, analyzerFixture(t, nil, goVet(t), staticcheckTask(t)).in, DefaultRegistry())
	f := analyzerFixture(t, nil, goVet(t), staticcheckTask(t))
	var m source.Manifest
	if err := json.Unmarshal(f.in.SourceManifest, &m); err != nil {
		t.Fatal(err)
	}
	excluded := reposettings.Build(reposettings.Settings{Exclude: []string{"find/"}}, domain.Scope{Kind: "full"}).CountExcluded(m)
	withSettings(t, f, settingsRecord([]string{"find/"}, []reposettings.Rule{}, excluded))
	r := build(t, f.in, DefaultRegistry())
	if has(r.Limitations, LimResultManifestRejected+":repository_settings_mismatch") || r.RepositorySettings.State != reposettings.StateApplied {
		t.Fatalf("record refused: %v", r.Limitations)
	}
	listed := 0
	for _, tc := range plain.Coverage.Tools {
		for _, p := range tc.ProcessedPaths {
			if strings.HasPrefix(p, "find/") {
				listed++
			}
		}
	}
	row := toolRow(r, "staticcheck")
	if plain.Coverage.ToolProcessedFiles == nil || *plain.Coverage.ToolProcessedFiles != 6 || listed == 0 || r.Coverage.ToolProcessedFiles == nil ||
		*r.Coverage.ToolProcessedFiles != 4 || row == nil || *row.ProcessedFiles != 3 {
		t.Fatalf("analysed %v of %v (listed find/ %d), staticcheck row %+v", r.Coverage.ToolProcessedFiles, plain.Coverage.ToolProcessedFiles, listed, row)
	}
}
