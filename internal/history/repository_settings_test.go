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
