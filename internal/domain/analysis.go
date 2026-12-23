package domain

import (
	"encoding/json"
	"errors"
	"fmt"
)

// AnalysisChoices are a project's own analysis choices (the "analysis" object
// of the project configuration). A node started with
// --project-analysis-policy (the service) follows them for local and Git
// sources alike; other nodes keep the operator's per-source-root grants.
type AnalysisChoices struct {
	// SendSourceToModel lets the configured review model read the
	// project's source.
	SendSourceToModel bool `json:"send_source_to_model"`
	// RunBuildScripts lets analyzers that execute repository-controlled code
	// (build scripts, cargo check) run (docs/ANALYZERS.md#저장소-코드-실행-허가).
	RunBuildScripts bool `json:"run_build_scripts"`
	// FetchDependencies lets the dependency tasks fetch the third-party
	// dependencies the project's manifests and lockfiles name, so the
	// analyzers that resolve imports can analyze
	// (docs/ARCHITECTURE.md#의존성-준비). It also needs the node operator's
	// switch (--dependency-fetch). Absent means on: older records and
	// clients that do not know the field keep the default.
	FetchDependencies bool `json:"fetch_dependencies"`
	// CommentOnPullRequest is the project's remembered answer to "post the
	// result of a pull-request run as the pull request's CODEYE comment"
	// (docs/GITHUB.md#결과-댓글). Absent means off; it is written only when on,
	// so the choices of every other project keep their bytes.
	CommentOnPullRequest bool `json:"comment_on_pull_request,omitempty"`
	// OmitCommentReportLink keeps the public service address out of PR comments.
	OmitCommentReportLink bool `json:"omit_comment_report_link,omitempty"`
	// InlineCommentLimit is how many findings a pull-request run that posts
	// its result comment may also comment on the changed lines, in one review
	// (docs/GITHUB.md#변경-줄-댓글); 0 turns the line comments off. Absent means
	// DefaultInlineCommentLimit; it is written only when it differs, so the
	// choices of every other project keep their bytes.
	InlineCommentLimit *int `json:"inline_comment_limit,omitempty"`
	// IgnoreRepositorySettings makes runs read the repository's settings
	// file (.codeye.yml) and apply none of it (docs/DECISIONS.md A114): for
	// a repository whose owner the project does not trust. Absent means
	// off (the file applies); it is written only when on, so the choices
	// of every other project keep their bytes.
	IgnoreRepositorySettings bool `json:"ignore_repository_settings,omitempty"`
}

// Line comments of a pull-request run: the default and the largest limit.
const (
	DefaultInlineCommentLimit = 10
	MaxInlineCommentLimit     = 50
)

// InlineLimit is the effective line-comment limit (0: off).
func (c AnalysisChoices) InlineLimit() int {
	if c.InlineCommentLimit == nil {
		return DefaultInlineCommentLimit
	}
	return min(max(*c.InlineCommentLimit, 0), MaxInlineCommentLimit)
}

// inlineLimitOf keeps a decoded limit only when it is not the default.
func inlineLimitOf(n *int) *int {
	if n == nil || *n == DefaultInlineCommentLimit {
		return nil
	}
	v := *n
	return &v
}

// UnmarshalJSON decodes a choices object leniently (the node job and older
// controllers): an absent fetch_dependencies is on, absent booleans of the
// other two are off as before.
func (c *AnalysisChoices) UnmarshalJSON(raw []byte) error {
	var in struct {
		SendSourceToModel     bool  `json:"send_source_to_model"`
		RunBuildScripts       bool  `json:"run_build_scripts"`
		FetchDependencies     *bool `json:"fetch_dependencies"`
		CommentOnPullRequest  bool  `json:"comment_on_pull_request"`
		OmitCommentReportLink bool  `json:"omit_comment_report_link"`
		InlineCommentLimit    *int  `json:"inline_comment_limit"`
		IgnoreRepoSettings    bool  `json:"ignore_repository_settings"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	*c = AnalysisChoices{SendSourceToModel: in.SendSourceToModel, RunBuildScripts: in.RunBuildScripts, FetchDependencies: in.FetchDependencies == nil || *in.FetchDependencies,
		OmitCommentReportLink: in.OmitCommentReportLink, CommentOnPullRequest: in.CommentOnPullRequest, InlineCommentLimit: inlineLimitOf(in.InlineCommentLimit),
		IgnoreRepositorySettings: in.IgnoreRepoSettings}
	return nil
}

// Stored is the form written into the project configuration: the field
// added after the first two is stored only when it differs from its
// default, so a reader that knows only the first two still decodes the
// object.
func (c AnalysisChoices) Stored() map[string]any {
	m := map[string]any{"send_source_to_model": c.SendSourceToModel, "run_build_scripts": c.RunBuildScripts}
	if !c.FetchDependencies {
		m["fetch_dependencies"] = false
	}
	if c.CommentOnPullRequest {
		m["comment_on_pull_request"] = true
	}
	if c.OmitCommentReportLink {
		m["omit_comment_report_link"] = true
	}
	if n := inlineLimitOf(c.InlineCommentLimit); n != nil {
		m["inline_comment_limit"] = *n
	}
	if c.IgnoreRepositorySettings {
		m["ignore_repository_settings"] = true
	}
	return m
}

// DefaultAnalysisChoices apply to a project whose configuration records
// none (registered before registration stored its choices, or through a
// client that sent none for a local folder) and to a node job that carries
// none. A local folder is the user's own code: everything on. Such a Git
// project keeps the earlier default, build scripts off, so a project
// registered before RegistrationAnalysisChoices does not change its runs.
func DefaultAnalysisChoices(kind SourceKind) AnalysisChoices {
	return AnalysisChoices{SendSourceToModel: true, RunBuildScripts: kind != SourceGit, FetchDependencies: true}
}

// RegistrationAnalysisChoices are the choices a project gets when its owner
// registers it without choosing: everything on for both source kinds, so a
// Git repository's build-script analyzers (cargo check, Clippy, cargo doc,
// compile DB generation) run without a settings change (docs/DECISIONS.md
// A157). The service's offer still caps them: a run started by a user who is
// not an administrator runs build scripts only when the administrator's
// switch others_build_scripts is on.
func RegistrationAnalysisChoices(SourceKind) AnalysisChoices {
	return AnalysisChoices{SendSourceToModel: true, RunBuildScripts: true, FetchDependencies: true}
}

// RegistrationNeedsStoredChoices reports whether a registration without
// choices must store RegistrationAnalysisChoices explicitly: when they
// differ from what DefaultAnalysisChoices would read back for a
// configuration that records none. A local folder's configuration keeps
// its bytes.
func RegistrationNeedsStoredChoices(kind SourceKind) bool {
	return RegistrationAnalysisChoices(kind) != DefaultAnalysisChoices(kind)
}

// ErrAnalysisMalformed marks an "analysis" input that is not an object of the
// analysis fields (the API answers it 400, a well-formed object with invalid
// values 422).
var ErrAnalysisMalformed = errors.New("analysis is not an object of the analysis fields")

// AnalysisChoicesPatch changes the choices it names and keeps the others, so
// two people who change different choices of a project at the same time both
// keep their change.
type AnalysisChoicesPatch struct {
	SendSourceToModel        *bool `json:"send_source_to_model"`
	RunBuildScripts          *bool `json:"run_build_scripts"`
	FetchDependencies        *bool `json:"fetch_dependencies"`
	CommentOnPullRequest     *bool `json:"comment_on_pull_request"`
	OmitCommentReportLink    *bool `json:"omit_comment_report_link"`
	InlineCommentLimit       *int  `json:"inline_comment_limit"`
	IgnoreRepositorySettings *bool `json:"ignore_repository_settings"`
}

// Apply returns c with the choices p names.
func (p AnalysisChoicesPatch) Apply(c AnalysisChoices) AnalysisChoices {
	for _, f := range []struct{ to, from *bool }{{&c.SendSourceToModel, p.SendSourceToModel}, {&c.RunBuildScripts, p.RunBuildScripts}, {&c.FetchDependencies, p.FetchDependencies},
		{&c.CommentOnPullRequest, p.CommentOnPullRequest}, {&c.OmitCommentReportLink, p.OmitCommentReportLink}, {&c.IgnoreRepositorySettings, p.IgnoreRepositorySettings}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if p.InlineCommentLimit != nil {
		c.InlineCommentLimit = inlineLimitOf(p.InlineCommentLimit)
	}
	return c
}

// ParseAnalysisChoicesPatch strictly decodes a change of the choices: an
// object of the analysis fields with at least one of them. An input that is
// not such an object is ErrAnalysisMalformed as well as ErrInvalid; one with an
// out-of-range value is only ErrInvalid.
func ParseAnalysisChoicesPatch(raw []byte) (AnalysisChoicesPatch, error) {
	p, err := decodeAnalysis(raw)
	if err == nil && p == (AnalysisChoicesPatch{}) {
		err = fmt.Errorf("%w: %w", ErrAnalysisMalformed, invalidf("no choice to change"))
	}
	return p, err
}

// decodeAnalysis reads the fields an "analysis" object holds, null as absent.
func decodeAnalysis(raw []byte) (AnalysisChoicesPatch, error) {
	var in AnalysisChoicesPatch
	if err := DecodeStrict(raw, &in); err != nil {
		return AnalysisChoicesPatch{}, fmt.Errorf("%w: %w", ErrAnalysisMalformed, err)
	}
	if n := in.InlineCommentLimit; n != nil && (*n < 0 || *n > MaxInlineCommentLimit) {
		return AnalysisChoicesPatch{}, invalidf("analysis.inline_comment_limit must be between 0 and 50")
	}
	return in, nil
}

// ParseAnalysisChoices strictly decodes an "analysis" object;
// send_source_to_model and run_build_scripts are required,
// fetch_dependencies is optional (absent = on), comment_on_pull_request is
// optional (absent = off), inline_comment_limit is optional (absent = the
// default, 0 to MaxInlineCommentLimit), ignore_repository_settings is
// optional (absent = off). An input that is not such an object (not JSON,
// another type, an unknown field, a value of the wrong type) is
// ErrAnalysisMalformed as well as ErrInvalid; a well-formed object with a
// missing or out-of-range value is only ErrInvalid.
func ParseAnalysisChoices(raw []byte) (AnalysisChoices, error) {
	in, err := decodeAnalysis(raw)
	if err != nil {
		return AnalysisChoices{}, err
	}
	if in.SendSourceToModel == nil || in.RunBuildScripts == nil {
		return AnalysisChoices{}, invalidf("analysis needs send_source_to_model and run_build_scripts")
	}
	return in.Apply(AnalysisChoices{FetchDependencies: true}), nil
}

// AnalysisChoicesOf reads the stored "analysis" object of a project
// configuration whose source is of kind; absent (or JSON null) yields the
// defaults of that kind. A stored object that does not decode is treated as
// everything off.
func AnalysisChoicesOf(raw json.RawMessage, kind SourceKind) AnalysisChoices {
	if len(raw) == 0 || string(raw) == "null" {
		return DefaultAnalysisChoices(kind)
	}
	c, err := ParseAnalysisChoices(raw)
	if err != nil {
		return AnalysisChoices{}
	}
	return c
}
