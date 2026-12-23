package domain

import (
	"encoding/json"
	"errors"
	"testing"
)

// TC-1881: a patch changes the choices it names and keeps every other; it
// names at least one, and is refused like the whole set is: what is not an
// object of the fields apart from a value out of range.
func TestAnalysisChoicesPatch(t *testing.T) {
	seven := 7
	base := AnalysisChoices{SendSourceToModel: true, RunBuildScripts: true, FetchDependencies: true, CommentOnPullRequest: true, InlineCommentLimit: &seven}
	kept := `"send_source_to_model":true,"run_build_scripts":true,"fetch_dependencies":true,"comment_on_pull_request":true,"inline_comment_limit":7`
	for patch, want := range map[string]string{
		`{"send_source_to_model":false}`:                                   `{"send_source_to_model":false,"run_build_scripts":true,"fetch_dependencies":true,"comment_on_pull_request":true,"inline_comment_limit":7}`,
		`{"run_build_scripts":false}`:                                      `{"send_source_to_model":true,"run_build_scripts":false,"fetch_dependencies":true,"comment_on_pull_request":true,"inline_comment_limit":7}`,
		`{"fetch_dependencies":false}`:                                     `{"send_source_to_model":true,"run_build_scripts":true,"fetch_dependencies":false,"comment_on_pull_request":true,"inline_comment_limit":7}`,
		`{"comment_on_pull_request":false}`:                                `{"send_source_to_model":true,"run_build_scripts":true,"fetch_dependencies":true,"inline_comment_limit":7}`,
		`{"inline_comment_limit":0}`:                                       `{"send_source_to_model":true,"run_build_scripts":true,"fetch_dependencies":true,"comment_on_pull_request":true,"inline_comment_limit":0}`,
		`{"inline_comment_limit":10}`:                                      `{"send_source_to_model":true,"run_build_scripts":true,"fetch_dependencies":true,"comment_on_pull_request":true}`,
		`{"omit_comment_report_link":true}`:                                `{"send_source_to_model":true,"run_build_scripts":true,"fetch_dependencies":true,"comment_on_pull_request":true,"omit_comment_report_link":true,"inline_comment_limit":7}`,
		`{"ignore_repository_settings":true}`:                              `{` + kept + `,"ignore_repository_settings":true}`,
		`{"ignore_repository_settings":true,"run_build_scripts":null}`:     `{` + kept + `,"ignore_repository_settings":true}`,
		`{"ignore_repository_settings":false,"send_source_to_model":true}`: `{` + kept + `}`,
	} {
		p, err := ParseAnalysisChoicesPatch([]byte(patch))
		if err != nil {
			t.Errorf("%s: %v", patch, err)
			continue
		}
		if got, _ := json.Marshal(p.Apply(base)); string(got) != want {
			t.Errorf("%s\n gives %s\n want  %s", patch, got, want)
		}
	}
	for raw, malformed := range map[string]bool{
		`{}`: true, `{"run_build_scripts":null}`: true, `{"run_build_scripts":true,`: true, `[]`: true, `null`: true,
		`{"run_build_scripts":"no"}`: true, `{"run_build_scripts":false,"unknown":1}`: true,
		`{"inline_comment_limit":51}`: false, `{"inline_comment_limit":-1}`: false,
	} {
		if _, err := ParseAnalysisChoicesPatch([]byte(raw)); !errors.Is(err, ErrInvalid) || errors.Is(err, ErrAnalysisMalformed) != malformed {
			t.Errorf("ParseAnalysisChoicesPatch(%s) = %v, want malformed %v", raw, err, malformed)
		}
	}
}
