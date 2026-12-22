package httpapi

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// TC-1719: what the analysis stages saved is read by the report's
// artifact_id. Command output is text and a screen a picture, whatever is in
// them; any other artifact of the run, and any artifact of another run, is
// not there.
func TestAnalysisFiles(t *testing.T) {
	e := newEnv(t)
	output := []byte("<script>alert(1)</script>\n결과 \xff\n")
	screen := append([]byte("\x89PNG\r\n\x1a\n"), 1, 2, 3)
	ids := map[string]string{}
	a := e.drive(nil, driveOpts{taskStatus: "succeeded", files: func(put func(role, media string, body []byte) string) {
		ids["output"] = put("other", stagedoc.MediaOutput, output)
		ids["screen"] = put("other", stagedoc.MediaScreen, screen)
		ids["page"] = put("other", "text/html", []byte("<p>page</p>"))
		ids["stdout"] = put("stdout", stagedoc.MediaOutput, []byte("a tool's own output"))
	}})
	e.publishRun(a)
	u := a.f.user.o()
	at := func(run, id string) string { return "/api/v1/runs/" + run + "/analysis-files/" + id }

	got := e.do("GET", at(a.runID, ids["output"]), nil, u).want(t, 200, "")
	if string(got.raw) != string(output) || got.header.Get("Content-Type") != "text/plain; charset=utf-8" || got.header.Get("X-Content-Type-Options") != "nosniff" ||
		got.header.Get("Cache-Control") != "private, no-store" || got.header.Get("ETag") != `"`+domain.Digest(output)+`"` {
		t.Fatalf("output %v %q", got.header, got.raw)
	}
	got = e.do("GET", at(a.runID, ids["screen"]), nil, u).want(t, 200, "")
	if string(got.raw) != string(screen) || got.header.Get("Content-Type") != "image/png" {
		t.Fatalf("screen %v", got.header)
	}
	for name, id := range map[string]string{"other media type": ids["page"], "tool output": ids["stdout"], "result manifest": a.resultManifestID, "unknown": domain.NewID(), "not an ID": "x"} {
		if r := e.do("GET", at(a.runID, id), nil, u); r.status != 404 || r.code() != "NOT_FOUND" {
			t.Errorf("%s: %d %s", name, r.status, r.raw)
		}
	}
	// The same file asked of another run the user may read.
	other := e.do("POST", "/api/v1/projects/"+a.f.projectID+"/runs", map[string]any{"profile": "deep-review", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}},
		opts{cookie: a.f.user.cookie, csrf: a.f.user.csrf, idem: domain.NewID()}).want(t, 202, "").body["id"].(string)
	e.do("GET", at(other, ids["output"]), nil, u).want(t, 404, "NOT_FOUND")
	e.do("GET", at(a.runID, ids["output"])+"?download=1", nil, u).want(t, 400, "INVALID_REQUEST")
	e.do("GET", at(a.runID, ids["output"]), nil, e.newUser().o()).want(t, 404, "NOT_FOUND")

	// Changed bytes are not sent as if they were what the stage saved.
	sha := domain.Digest(screen)
	file := filepath.Join(e.artifacts, "sha256", sha[:2], sha)
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append([]byte("\x89PNG\r\n\x1a\n"), 3, 2, 1), 0o600); err != nil {
		t.Fatal(err)
	}
	e.do("GET", at(a.runID, ids["screen"]), nil, u).want(t, 500, "INTERNAL")

	// The retention sweep removes them with the other raw evidence.
	e.backdate()
	e.srv.retention.Mode = postgres.RetentionApply
	e.srv.controllerSweep(context.Background())
	e.do("GET", at(a.runID, ids["output"]), nil, u).want(t, 410, "RAW_EVIDENCE_REMOVED")
	e.do("GET", at(a.runID, ids["output"]), nil, e.newUser().o()).want(t, 404, "NOT_FOUND")
}
