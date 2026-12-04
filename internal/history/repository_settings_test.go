package history

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
)

func applied(exclude []string, rules ...report.SettingsRule) *report.RepositorySettings {
	s := &report.RepositorySettings{State: reposettings.StateApplied, Path: reposettings.FileName, SHA256: strings.Repeat("d", 64),
		Exclude: []report.SettingsExclusion{}, DisableRules: rules, Rejected: []reposettings.Rejection{}, IgnoredFiles: []string{}}
	for _, p := range exclude {
		s.Exclude = append(s.Exclude, report.SettingsExclusion{Pattern: p})
	}
	if s.DisableRules == nil {
		s.DisableRules = []report.SettingsRule{}
	}
	return s
}

// TC-773: a finding that disappears because the current run's settings
// exclude its file or turn its rule off is absent_unverified with the
// settings reason, never resolved_observed, and the trend does not count it
// as resolved; a finding the baseline's settings hid is new with that
// reason; the differences name the settings change.
func TestRepositorySettingsComparison(t *testing.T) {
	gone := vetFinding("f2", "gen/b.go", 9, msg)
	base := vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "gen/b.go"}, vetFinding("f1", "a.go", 5, msg), gone)

	cur := vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "gen/b.go"}, vetFinding("f1", "a.go", 5, msg))
	cur.Report.RepositorySettings = applied([]string{"gen/"})
	c := Compare(cur, base)
	if e := only(t, c, StateAbsentUnverified); reason(e) != ReasonExcludedBySettings || c.Counts[StateResolvedObserved] != 0 {
		t.Fatalf("excluded file: %+v %v", e, c.Counts)
	}
	found := false
	for _, d := range c.Differences {
		found = found || d.Key == "repository_settings" && d.Baseline == nil && d.Current != nil && strings.HasPrefix(*d.Current, "applied ")
	}
	if !found {
		t.Fatalf("differences %+v", c.Differences)
	}
	if ch, ok := ChangeOf(cur, base); !ok || ch.Counts[StateResolvedObserved] != 0 {
		t.Fatalf("trend counted a settings exclusion as resolved: %+v", ch)
	}

	cur.Report.RepositorySettings = applied(nil, report.SettingsRule{Analyzer: "go.vet", Rule: "printf"})
	if e := only(t, Compare(cur, base), StateAbsentUnverified); reason(e) != ReasonRuleDisabledBySettings {
		t.Fatalf("disabled rule: %+v", e)
	}

	// Settings that do not touch the finding leave the comparison as it was.
	cur.Report.RepositorySettings = applied([]string{"docs/"})
	if e := only(t, Compare(cur, base), StateResolvedObserved); reason(e) != "" {
		t.Fatalf("unrelated settings: %+v", e)
	}

	// The baseline excluded the file: the finding is new for a reason.
	hidden := vetRun("base", "succeeded", "go1.27.4", []string{"a.go", "gen/b.go"}, vetFinding("f1", "a.go", 5, msg))
	hidden.Report.RepositorySettings = applied([]string{"gen/"})
	now := vetRun("cur", "succeeded", "go1.27.4", []string{"a.go", "gen/b.go"}, vetFinding("f1", "a.go", 5, msg), gone)
	if e := only(t, Compare(now, hidden), StateNew); reason(e) != ReasonExcludedBySettings {
		t.Fatalf("new after the baseline's exclusion: %+v", e)
	}
}

// secretsRun is a report whose secrets task scanned the given paths (the
// secrets scan ignores the repository settings) with findings.
func secretsRun(run string, processed []string, findings ...report.Finding) Side {
	s := vetRun(run, "succeeded", "go1.27.4", processed)
	s.Report.Findings = append([]report.Finding{}, findings...)
	s.Report.Tasks = append(s.Report.Tasks, report.Task{Key: "gitleaks", Status: "succeeded"})
	s.Report.Coverage.Tools = append(s.Report.Coverage.Tools, report.ToolCoverage{TaskKey: "gitleaks", Analyzer: "any.gitleaks", ToolVersion: strp("8.30.1"),
		ExitClass: "success_with_findings", FilesInScope: len(processed), ProcessedFiles: intp(len(processed)), ProcessedPaths: processed,
		RuleContext: &report.RuleContext{RulePack: "gitleaks", RulePackVersion: "8.30.1", Selection: []string{}, Config: report.ConfigNotRead}})
	return s
}

func secretFinding(id, path string) report.Finding {
	fp, b := report.ToolFingerprint("any.gitleaks", "generic-api-key", path, "", "secret detected by gitleaks rule generic-api-key (value withheld)")
	return report.Finding{ID: id, Fingerprint: fp, FingerprintBasis: &b, Severity: "low", Validation: "unreviewed", Category: "security", Disposition: "open",
		Locations: []report.Location{{Path: path, StartLine: 3, EndLine: 3}}}
}

// TC-773: the repository settings never change how a secrets finding is
// compared. A key newly committed in an excluded path is new without a
// reason (and counted as new by the trend); a key removed there is
// resolved_observed.
func TestRepositorySettingsNeverHideSecretsChanges(t *testing.T) {
	paths := []string{"a.go", "config/app.env"}
	side := func(run string, findings ...report.Finding) Side {
		s := secretsRun(run, paths, findings...)
		s.Report.RepositorySettings = applied([]string{"config/"}, report.SettingsRule{Analyzer: "any.gitleaks", Rule: "generic-api-key"})
		return s
	}
	clean, leaked := side("base"), side("cur", secretFinding("s1", "config/app.env"))
	if e := only(t, Compare(leaked, clean), StateNew); reason(e) != "" {
		t.Fatalf("new secret in an excluded path: %s %+v", reason(e), e)
	}
	if ch, ok := ChangeOf(leaked, clean); !ok || ch.New != 1 || ch.NewLeftOut != 0 {
		t.Fatalf("trend hides a new secret: %+v", ch)
	}
	base, fixed := side("base", secretFinding("s1", "config/app.env")), side("cur")
	if e := only(t, Compare(fixed, base), StateResolvedObserved); reason(e) != "" {
		t.Fatalf("removed secret in an excluded path: %+v", e)
	}
	if ch, ok := ChangeOf(fixed, base); !ok || ch.Counts[StateResolvedObserved] != 1 || ch.Counts[StateAbsentUnverified] != 0 {
		t.Fatalf("trend: %+v", ch)
	}
}
