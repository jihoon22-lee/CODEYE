package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// TC-1881: choices changed at the same time are all kept, each in its own
// revision; the rest of the configuration stays as it was.
func TestAnalysisChoicesChangedAtTheSameTime(t *testing.T) {
	s := testStore(t)
	ctx, owner, project, _ := seed(t, s)
	on, off, five := true, false, 5
	patches := []domain.AnalysisChoicesPatch{{SendSourceToModel: &off}, {RunBuildScripts: &off}, {FetchDependencies: &off}, {CommentOnPullRequest: &on},
		{OmitCommentReportLink: &on}, {InlineCommentLimit: &five}, {IgnoreRepositorySettings: &on}}
	errs := make([]error, len(patches))
	var wg sync.WaitGroup
	for i, p := range patches {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.PatchProjectAnalysis(ctx, owner, project.ID, p)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProject(ctx, owner, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"analysis":{"comment_on_pull_request":true,"fetch_dependencies":false,"ignore_repository_settings":true,"inline_comment_limit":5,"omit_comment_report_link":true,"run_build_scripts":false,"send_source_to_model":false},"source":{"kind":"local"}}`
	if string(got.Config) != want || got.Revision != project.Revision+int64(len(patches)) {
		t.Fatalf("revision %d of %s, want %d of %s", got.Revision, got.Config, project.Revision+int64(len(patches)), want)
	}
}

// TC-1881: a project that records no choices keeps the defaults of its source
// for the choices a patch does not name.
func TestAnalysisPatchKeepsTheSourceDefaults(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, err := s.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	for kind, scripts := range map[domain.SourceKind]bool{domain.SourceLocal: true, domain.SourceGit: false} {
		p, err := s.CreateProject(ctx, owner, string(kind), json.RawMessage(`{"source":{"kind":"`+string(kind)+`"}}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.PatchProjectAnalysis(ctx, owner, p.ID, domain.AnalysisChoicesPatch{FetchDependencies: &off}); err != nil {
			t.Fatal(err)
		}
		view, err := s.GetProjectSummary(ctx, owner, p.ID)
		if want := (domain.AnalysisChoices{SendSourceToModel: true, RunBuildScripts: scripts}); err != nil || view.Analysis != want {
			t.Errorf("%s: %+v, want %+v (%v)", kind, view.Analysis, want, err)
		}
	}
}
