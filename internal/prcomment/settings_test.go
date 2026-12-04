package prcomment

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

func settingsSection(state, change string, exclude ...string) *report.RepositorySettings {
	s := &report.RepositorySettings{State: state, Path: reposettings.FileName, Source: reposettings.SourceBase, BaseSHA: base, PullRequestChange: change,
		Exclude: []report.SettingsExclusion{}, DisableRules: []report.SettingsRule{}, Rejected: []reposettings.Rejection{}, IgnoredFiles: []string{}}
	for _, p := range exclude {
		s.Exclude = append(s.Exclude, report.SettingsExclusion{Pattern: p})
	}
	return s
}

// TC-779: the result comment says, from the report's settings section and
// the pinned changed files, that the base commit's settings were applied
// and how many changed files they left out of the analysis, that the base
// file could not be read, and that the pull request changes the file. The
// file's own text never reaches the comment, and a run the settings did
// not touch gets the comment it had before settings existed.
func TestCommentStatesTheRepositorySettings(t *testing.T) {
	render := func(s *report.RepositorySettings) string {
		t.Helper()
		r, err := report.Unmarshal(prReport(t, headA))
		if err != nil {
			t.Fatal(err)
		}
		r.RepositorySettings = s
		p := pin(headA, true)
		p.Files = []domain.PullRequestFile{{Path: "example.go", Status: "modified"}, {Path: "gen/a.go", Status: "modified"}, {Path: "gen/b.go", Status: "added"},
			{Path: "gen/c.go", Status: "removed"}, {Path: reposettings.FileName, Status: "modified"}}
		return Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: p, Report: &r})
	}
	plain := render(nil)
	for _, s := range []*report.RepositorySettings{settingsSection(reposettings.StateAbsent, reposettings.ChangeUnchanged),
		settingsSection(reposettings.StateIgnored, reposettings.ChangeUnchanged)} {
		if got := render(s); got != plain {
			t.Fatalf("%s changed the comment:\n%s", s.State, got)
		}
	}

	applied := settingsSection(reposettings.StateApplied, reposettings.ChangeUnchanged, "gen/", "@settingsowner/**")
	applied.SHA256, applied.ExcludedFiles, applied.SuppressedObservations = strings.Repeat("c", 64), 3, 4
	body := render(applied)
	if !strings.Contains(body, "변경 파일 2개를 분석에서 뺐고(분석하지 않음), 도구 진단 4건을") || strings.Contains(body, msg("settings_changed")) {
		t.Fatalf("applied settings:\n%s", body)
	}
	// A merge-base scan that withheld removed lines (A116) beside the
	// settings: the comment keeps the settings line and says nothing more.
	r, err := report.Unmarshal(prReport(t, headA))
	if err != nil || r.PullRequest == nil {
		t.Fatalf("fixture: %v", err)
	}
	r.RepositorySettings = applied
	r.PullRequest.Change = &report.PullRequestChange{State: report.ChangeComputed, Limitations: []string{"removed_lines_withheld:base_secret", "removed_lines_withheld:repository_settings"},
		BaseScan: &record.BaseScanRef{Analyzer: "gitleaks", Files: 2, Clean: 1, Flagged: 1, Findings: 1, FlaggedFiles: []record.BaseScanFlag{{Path: "gen/a.go", Rules: []string{"fake-rule"}}}}}
	p := pin(headA, true)
	p.Files = []domain.PullRequestFile{{Path: "example.go", Status: "modified"}, {Path: "gen/a.go", Status: "modified"}, {Path: "gen/b.go", Status: "added"},
		{Path: "gen/c.go", Status: "removed"}, {Path: reposettings.FileName, Status: "modified"}}
	if both := Render(Input{ProjectID: project, RunID: runA, Version: 100, Pin: p, Report: &r}); both != body {
		t.Fatalf("a base scan beside the settings changed the comment:\n%s", both)
	}
	shown := body[strings.Index(body, "###"):]
	if strings.Contains(shown, "settingsowner") || strings.Contains(shown, "gen/") {
		t.Fatalf("the settings file's text reached the comment:\n%s", shown)
	}

	changed := settingsSection(reposettings.StateApplied, reposettings.ChangeChanged, "gen/")
	changed.SHA256 = strings.Repeat("c", 64)
	if body := render(changed); !strings.Contains(body, msg("settings_changed")) {
		t.Fatalf("a pull request that changes the file:\n%s", body)
	}
	added := settingsSection(reposettings.StateAbsent, reposettings.ChangeChanged)
	if body := render(added); !strings.Contains(body, msg("settings_changed")) || strings.Contains(body, "변경 파일 2개를") {
		t.Fatalf("a pull request that adds the file:\n%s", body)
	}
	unavailable := settingsSection(reposettings.StateUnavailable, reposettings.ChangeUnknown)
	unavailable.Reason = reposettings.ReasonBaseUnreadable
	if body := render(unavailable); !strings.Contains(body, "설정 없이 분석했습니다") {
		t.Fatalf("an unreadable base:\n%s", body)
	}
}
