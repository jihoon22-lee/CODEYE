package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// withSettings puts a settings record into the fixture's result manifest.
func withSettings(t *testing.T, f *fixture, rec reposettings.Record) {
	t.Helper()
	var rm analysis.ResultManifest
	if err := json.Unmarshal(f.in.Bodies[f.in.ResultManifest.ID], &rm); err != nil {
		t.Fatal(err)
	}
	rm.RepositorySettings = &rec
	f.setManifest(t, rm)
}

func settingsRecord(exclude []string, rules []reposettings.Rule, excluded int) reposettings.Record {
	return reposettings.Record{State: reposettings.StateApplied, Source: reposettings.SourceHead, SHA256: strings.Repeat("c", 64),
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
	for _, want := range []string{"저장소 설정", "**/*_test.go", "copylocks", "분석하지 않은 것입니다", "파일 2개를 분석에서 뺐습니다"} {
		if !strings.Contains(md, want) || !strings.Contains(string(html), strings.ReplaceAll(want, "*", "*")) {
			t.Errorf("rendering lacks %q", want)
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
