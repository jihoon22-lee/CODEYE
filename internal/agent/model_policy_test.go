package agent

import (
	"errors"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

func TestModelSourceGrantIsSeparateFromAcquisition(t *testing.T) {
	approved, readOnly := domain.NewID(), domain.NewID()
	ag := Agent{cfg: Config{SourceRoots: map[string]string{approved: t.TempDir(), readOnly: t.TempDir()}, ModelSourceRoots: map[string]bool{approved: true}}}
	for _, tc := range []struct {
		kind, id string
		allowed  bool
	}{
		{"local", approved, true}, {"local", readOnly, false}, {"git", approved, false},
	} {
		a := activeAttempt{}
		a.job.Source = nodeproto.JobSource{Kind: tc.kind, SourceRootID: tc.id}
		if j := ag.buildJob(&a); j.AllowModelReview != tc.allowed {
			t.Fatalf("%s: unexpected model source grant", tc.kind)
		}
	}
}

// The repository-code grant (docs/ANALYZERS.md#저장소-코드-실행-허가) mirrors the model-source grant:
// it is node configuration per local source root, separate from acquisition
// and from the model grant, and git sources never get it.
func TestRepositoryCodeGrantIsSeparateFromAcquisition(t *testing.T) {
	granted, other := domain.NewID(), domain.NewID()
	ag := Agent{cfg: Config{SourceRoots: map[string]string{granted: t.TempDir(), other: t.TempDir()},
		ModelSourceRoots: map[string]bool{other: true}, RepositoryCodeSourceRoots: map[string]bool{granted: true}}}
	for _, tc := range []struct {
		kind, id     string
		code, models bool
	}{
		{"local", granted, true, false}, {"local", other, false, true}, {"git", granted, false, false},
	} {
		a := activeAttempt{}
		a.job.Source = nodeproto.JobSource{Kind: tc.kind, SourceRootID: tc.id}
		if j := ag.buildJob(&a); j.AllowRepositoryCode != tc.code || j.AllowModelReview != tc.models {
			t.Fatalf("%s: repository code %v, model %v", tc.kind, j.AllowRepositoryCode, j.AllowModelReview)
		}
	}
	// A grant for a root the node does not map is an option error.
	_, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), Workers: 1,
		SourceRoots: map[string]string{granted: t.TempDir()}, RepositoryCodeSourceRoots: map[string]bool{other: true}})
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != ExitUsage || exit.Msg != "repository-code source root must have a local source mapping" {
		t.Fatalf("unmapped repository-code root: %v", err)
	}
}

// Under --project-analysis-policy the project's own choices decide, for
// local and Git sources alike; the per-root grants play no part.
func TestProjectAnalysisPolicyFollowsTheProject(t *testing.T) {
	root := domain.NewID()
	both := domain.AnalysisChoices{SendSourceToModel: true, RunBuildScripts: true}
	neither := domain.AnalysisChoices{}
	for _, tc := range []struct {
		kind     string
		model    string
		choices  *domain.AnalysisChoices
		reviewed bool
		code     bool
	}{
		{"local", "openai/m", &both, true, true},
		{"git", "openai/m", &both, true, true},
		{"git", "openai/m", &neither, false, false},
		{"local", "openai/m", nil, true, true}, // a controller that sends no choices: the defaults
		{"local", "", &both, true, true},       // no model: the review records model_not_configured
	} {
		ag := Agent{cfg: Config{SourceRoots: map[string]string{root: t.TempDir()}, ModelName: tc.model, ProjectAnalysisPolicy: true,
			GitHosts: []string{"github.com"}}}
		a := activeAttempt{}
		a.job.Source = nodeproto.JobSource{Kind: tc.kind, SourceRootID: root, RepositoryURL: "https://github.com/o/r", Host: "github.com"}
		a.job.Analysis = tc.choices
		if j := ag.buildJob(&a); j.AllowModelReview != tc.reviewed || j.AllowRepositoryCode != tc.code {
			t.Errorf("%s model=%q choices=%v: model %v, code %v", tc.kind, tc.model, tc.choices, j.AllowModelReview, j.AllowRepositoryCode)
		}
	}
	// Without --project-analysis-policy (a node an operator starts) the
	// stored choices change nothing.
	ag := Agent{cfg: Config{SourceRoots: map[string]string{root: t.TempDir()}, ModelName: "openai/m"}}
	a := activeAttempt{}
	a.job.Source = nodeproto.JobSource{Kind: "local", SourceRootID: root}
	a.job.Analysis = &both
	if j := ag.buildJob(&a); j.AllowModelReview || j.AllowRepositoryCode {
		t.Fatal("a node without the policy flag followed the project's choices")
	}
}

// The service's offer bounds the project's choices and what only the offer
// took away is marked as withheld; a node on the controller's machine
// (ControllerSources) takes a root or Git host the administrator added in
// the web from the job, offline only a Git host the operator listed
// (--git-host); a node without ControllerSources takes neither. Git fetches
// use the platform credential (--git-credential-file), never a user's.
func TestOfferAndControllerSources(t *testing.T) {
	both := domain.AnalysisChoices{SendSourceToModel: true, RunBuildScripts: true}
	ag := Agent{cfg: Config{ModelName: "openai/m", ProjectAnalysisPolicy: true, ControllerSources: true}}
	root := t.TempDir()
	a := activeAttempt{}
	a.job.Source = nodeproto.JobSource{Kind: "local", SourceRootID: domain.NewID(), RootPath: root, RelativePath: "."}
	a.job.Analysis = &both
	a.job.Offered = &nodeproto.AnalysisOffer{ModelReview: false, BuildScripts: true}
	j := ag.buildJob(&a)
	if j.Source.ApprovedRoot != root || j.AllowModelReview || !j.ModelReviewWithheld || !j.AllowRepositoryCode || j.RepositoryCodeWithheld {
		t.Fatalf("offer without model review: %+v", j)
	}
	a.job.Offered = &nodeproto.AnalysisOffer{ModelReview: true}
	if j := ag.buildJob(&a); !j.AllowModelReview || j.ModelReviewWithheld || j.AllowRepositoryCode || !j.RepositoryCodeWithheld {
		t.Fatalf("offer without build scripts: %+v", j)
	}
	// The project did not choose it: not withheld, just off.
	a.job.Analysis = &domain.AnalysisChoices{}
	if j := ag.buildJob(&a); j.AllowRepositoryCode || j.RepositoryCodeWithheld || j.ModelReviewWithheld {
		t.Fatalf("not chosen: %+v", j)
	}
	a.job.Source = nodeproto.JobSource{Kind: "git", RepositoryURL: "https://ghe.example.com/o/r", Host: "ghe.example.com"}
	if j := ag.buildJob(&a); j.Source.AllowedHost != "ghe.example.com" {
		t.Fatalf("git job %+v", j.Source)
	}
	// TC-1352: a pull request whose head is in a fork runs no repository
	// code even when the project chose it and the offer allows it, and says
	// so with its own reason; a head in the base repository follows both.
	a.job.Analysis = &both
	a.job.Offered = &nodeproto.AnalysisOffer{ModelReview: true, BuildScripts: true}
	a.job.PullRequest = &domain.PullRequestJob{Number: 7, HeadFork: true}
	if j := ag.buildJob(&a); j.AllowRepositoryCode || j.RepositoryCodeWithheld || !j.RepositoryCodeFromFork || !j.AllowModelReview {
		t.Fatalf("fork head: %+v", j)
	}
	a.job.PullRequest.HeadFork = false
	if j := ag.buildJob(&a); !j.AllowRepositoryCode || j.RepositoryCodeWithheld || j.RepositoryCodeFromFork {
		t.Fatalf("head in the base repository: %+v", j)
	}
	a.job.PullRequest = nil
	ag.cfg.Offline = true
	if j := ag.buildJob(&a); j.Source.AllowedHost != "" {
		t.Fatalf("unconfigured offline host: %+v", j.Source)
	}
	ag.cfg.GitHosts = []string{"ghe.example.com", "github.com"}
	if j := ag.buildJob(&a); j.Source.AllowedHost != "ghe.example.com" {
		t.Fatalf("configured offline host: %+v", j.Source)
	}
	a.job.Source = nodeproto.JobSource{Kind: "git", RepositoryURL: "https://github.com/o/r", Host: "github.com"}
	if j := ag.buildJob(&a); j.Source.AllowedHost != "" {
		t.Fatalf("public GitHub offline: %+v", j.Source)
	}
	plain := Agent{cfg: Config{ModelName: "openai/m", ProjectAnalysisPolicy: true}}
	if j := plain.buildJob(&a); j.Source.AllowedHost != "" {
		t.Fatalf("separate node git job %+v", j.Source)
	}
	a.job.Source = nodeproto.JobSource{Kind: "local", SourceRootID: domain.NewID(), RootPath: root, RelativePath: "."}
	if j := plain.buildJob(&a); j.Source.ApprovedRoot != "" {
		t.Fatalf("separate node took the root path %q", j.Source.ApprovedRoot)
	}
}

// A proxy URL with a credential is a usage error that does not repeat it.
func TestDependencyProxyCredentialRefused(t *testing.T) {
	for _, cfg := range []Config{{GoProxy: "https://user:s3cret@proxy.example"}, {GoSumDB: "sum+k https://u:s3cret@sum.example"}} {
		cfg.ControllerURL, cfg.StateDir, cfg.Workers, cfg.DependencyFetch = "http://127.0.0.1:1", t.TempDir(), 1, true
		_, err := New(cfg)
		var exit *ExitError
		if !errors.As(err, &exit) || exit.Code != ExitUsage || strings.Contains(exit.Msg, "s3cret") {
			t.Fatalf("credential proxy: %v", err)
		}
	}
}

// TC-776: the project's switch that ignores the repository settings file
// reaches the job on every node, with or without the project analysis
// policy; a job without choices applies the file. The controller's
// announcement that it reads the settings record reaches the worker as is.
func TestIgnoreRepositorySettingsReachesTheJob(t *testing.T) {
	root := domain.NewID()
	on := domain.AnalysisChoices{SendSourceToModel: true, IgnoreRepositorySettings: true}
	off := domain.AnalysisChoices{SendSourceToModel: true}
	for _, policy := range []bool{true, false} {
		ag := Agent{cfg: Config{SourceRoots: map[string]string{root: t.TempDir()}, ProjectAnalysisPolicy: policy}}
		for _, kind := range []string{"local", "git"} {
			for _, tc := range []struct {
				choices *domain.AnalysisChoices
				want    bool
			}{{&on, true}, {&off, false}, {nil, false}} {
				a := activeAttempt{}
				a.job.Source = nodeproto.JobSource{Kind: kind, SourceRootID: root}
				a.job.Analysis, a.job.RepositorySettings = tc.choices, tc.want
				if j := ag.buildJob(&a); j.IgnoreRepositorySettings != tc.want || j.RepositorySettings != tc.want {
					t.Errorf("%s policy=%v choices=%v: ignore %v", kind, policy, tc.choices, j.IgnoreRepositorySettings)
				}
			}
		}
	}
}

// Fetching dependencies needs the operator's switch and the project's
// choice, on every node; a job without choices keeps the default (on).
func TestDependencyFetchNeedsSwitchAndChoice(t *testing.T) {
	root := domain.NewID()
	on, off := domain.AnalysisChoices{FetchDependencies: true}, domain.AnalysisChoices{SendSourceToModel: true}
	for _, tc := range []struct {
		fetch, policy bool
		choices       *domain.AnalysisChoices
		want          bool
	}{
		{true, true, &on, true}, {true, true, &off, false}, {true, true, nil, true},
		{true, false, &on, true}, {true, false, &off, false}, {true, false, nil, true},
		{false, true, &on, false}, {false, false, nil, false},
	} {
		ag := Agent{cfg: Config{SourceRoots: map[string]string{root: t.TempDir()}, DependencyFetch: tc.fetch, ProjectAnalysisPolicy: tc.policy}}
		for _, kind := range []string{"local", "git"} {
			a := activeAttempt{}
			a.job.Source = nodeproto.JobSource{Kind: kind, SourceRootID: root}
			a.job.Analysis = tc.choices
			if j := ag.buildJob(&a); j.AllowDependencyFetch != tc.want {
				t.Errorf("%s switch=%v policy=%v choices=%v: fetch %v", kind, tc.fetch, tc.policy, tc.choices, j.AllowDependencyFetch)
			}
		}
	}
}

// TC-1485: the controller's announcement that it reads the options of the
// tool settings record (tool_options, A177) reaches the worker only with
// the record itself (tool_settings): an earlier controller sends neither
// and gets neither the options edition nor the extra_option fact.
func TestToolOptionsReachTheJobWithTheRecord(t *testing.T) {
	ag := Agent{cfg: Config{}}
	for _, tc := range []struct{ settings, options, want bool }{{true, true, true}, {true, false, false}, {false, true, false}, {false, false, false}} {
		a := activeAttempt{}
		a.job.Source = nodeproto.JobSource{Kind: "git"}
		a.job.ToolSettings, a.job.ToolOptions = tc.settings, tc.options
		if j := ag.buildJob(&a); j.ToolSettings != tc.settings || j.ToolOptions != tc.want {
			t.Errorf("settings %v options %v: job %v %v", tc.settings, tc.options, j.ToolSettings, j.ToolOptions)
		}
	}
}

// TC-1606: the controller's limit_stops sign reaches the worker's job as it
// came; without it the worker ignores the handler's limit-stopped
// processes (A195).
func TestLimitStopsReachTheJob(t *testing.T) {
	ag := Agent{cfg: Config{}}
	for _, want := range []bool{true, false} {
		a := activeAttempt{}
		a.job.Source = nodeproto.JobSource{Kind: "git"}
		a.job.LimitStops = want
		if j := ag.buildJob(&a); j.LimitStops != want {
			t.Errorf("limit_stops %v: job %v", want, j.LimitStops)
		}
	}
}

// TC-1774, TC-1777: the controller's stage_progress and excluded_modules
// signs reach the worker's job as they came.
func TestStageProgressReachesTheJob(t *testing.T) {
	ag := Agent{cfg: Config{}}
	for _, want := range []bool{true, false} {
		a := activeAttempt{}
		a.job.Source = nodeproto.JobSource{Kind: "git"}
		a.job.StageProgress, a.job.ExcludedModules = want, want
		if j := ag.buildJob(&a); j.StageProgress != want || j.ExcludedModules != want {
			t.Errorf("%v: job %v %v", want, j.StageProgress, j.ExcludedModules)
		}
	}
}

// TC-1616: the controller's session_cap_stops sign reaches the worker's job
// as it came; without it the worker records a session-role call stopped at
// its output cap as before (A196).
func TestSessionCapStopsReachTheJob(t *testing.T) {
	ag := Agent{cfg: Config{}}
	for _, want := range []bool{true, false} {
		a := activeAttempt{}
		a.job.Source = nodeproto.JobSource{Kind: "git"}
		a.job.SessionCapStops = want
		if j := ag.buildJob(&a); j.SessionCapStops != want {
			t.Errorf("session_cap_stops %v: job %v", want, j.SessionCapStops)
		}
	}
}
