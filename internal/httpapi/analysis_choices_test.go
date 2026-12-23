package httpapi

import (
	"encoding/json"
	"testing"
)

// TC-1881: PATCH changes the choices it names and keeps the others, so what
// two people change from the same screen is all kept. PUT still replaces the
// whole set for its callers.
func TestAnalysisChoicesChangedByName(t *testing.T) {
	e := newEnv(t)
	f := e.nodeFixture()
	project := "/api/v1/projects/" + f.projectID
	check := func(r resp, revision int, want string) {
		t.Helper()
		got, _ := json.Marshal(r.body["analysis"])
		if string(got) != want || r.body["revision"] != float64(revision) || r.body["source"].(map[string]any)["source_root_id"] != f.root.ID {
			t.Fatalf("want revision %d of %s, got %s", revision, want, r.raw)
		}
	}
	patch := func(body any) resp { return e.do("PATCH", project+"/analysis", body, f.user.o()).want(t, 200, "") }
	check(patch(map[string]any{"run_build_scripts": false}), 2, `{"fetch_dependencies":true,"run_build_scripts":false,"send_source_to_model":true}`)
	check(patch(map[string]any{"fetch_dependencies": false}), 3, `{"fetch_dependencies":false,"run_build_scripts":false,"send_source_to_model":true}`)
	check(patch(map[string]any{"comment_on_pull_request": true, "inline_comment_limit": 0, "ignore_repository_settings": true}), 4,
		`{"comment_on_pull_request":true,"fetch_dependencies":false,"ignore_repository_settings":true,"inline_comment_limit":0,"run_build_scripts":false,"send_source_to_model":true}`)
	for _, bad := range []string{`{}`, `[]`, `{"run_build_scripts":true,`, `{"run_build_scripts":null}`, `{"run_build_scripts":"yes"}`, `{"run_build_scripts":true,"unknown":1}`} {
		e.do("PATCH", project+"/analysis", bad, f.user.o()).want(t, 400, "INVALID_REQUEST")
	}
	e.do("PATCH", project+"/analysis", map[string]int{"inline_comment_limit": 51}, f.user.o()).want(t, 422, "VALIDATION_FAILED")
	check(e.do("GET", project, nil, f.user.o()).want(t, 200, ""), 4,
		`{"comment_on_pull_request":true,"fetch_dependencies":false,"ignore_repository_settings":true,"inline_comment_limit":0,"run_build_scripts":false,"send_source_to_model":true}`)

	check(e.do("PUT", project+"/analysis", map[string]bool{"send_source_to_model": true, "run_build_scripts": true}, f.user.o()).want(t, 200, ""), 5,
		`{"fetch_dependencies":true,"run_build_scripts":true,"send_source_to_model":true}`)
}
