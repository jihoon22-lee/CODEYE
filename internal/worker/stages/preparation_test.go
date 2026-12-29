package stages

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func TestExistingSuitesUseBasicChecksAndKeepTheirOrigin(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	jobs := r.peer()
	files := maps.Clone(testProject)
	files["pyproject.toml"] = "[project]\n"
	files["app/uv.lock"] = "version = 1\n"
	files["other/uv.lock"] = "version = 2\n"
	r.project(files)
	spec, err := r.h.Plan(t.Context(), r.job)
	if err != nil {
		t.Fatal(err)
	}
	index := func(key string) int {
		return slices.IndexFunc(spec, func(item analysis.TaskSpec) bool { return item.Key == key })
	}
	i := index("test.python")
	if i <= index("stage.build") || i >= index("stage.static_analysis") || spec[i].Stage != domain.StageStaticAnalysis {
		t.Fatalf("suite position %d", i)
	}
	r.run(stageTask("environment"))
	r.run(stageTask("build"))
	p := r.docs["build"].Preparation
	if p == nil || len(p.Units) != 1 {
		t.Fatalf("preparation %+v", p)
	}
	u := p.Units[0]
	if u.State != "started" || u.Root != "app" || len(u.Manifests) != 2 || len(u.Manifests["pyproject.toml"]) != 64 || u.Manifests["app/uv.lock"] != domain.Digest([]byte(files["app/uv.lock"])) || len(u.Commands) != 2 {
		t.Fatalf("unit %+v", u)
	}
	r.run(spec[i])
	if j := jobs.work[len(jobs.work)-1]; j.Role != "tool" || j.Resource != "test" || j.ConnectionSHA256 != "" {
		t.Fatal(j)
	}
	a := r.h.attempt(r.job)
	putTask(t, a.tools, "test.python", domain.StageStaticAnalysis, domain.TaskFailed, "tests_failed", resultdoc.MediaType, resultdoc.Document{Runner: "pytest", Counts: resultdoc.Counts{Passed: 3, Failed: 1, Skipped: 2}})
	r.run(stageTask("static_analysis"))
	text := r.model.of("static_analysis")[0].texts[0]
	if !strings.Contains(text, "pytest 통과 3, 실패 1, 건너뜀 2") || !strings.Contains(text, "app/uv.lock") || strings.Contains(text, "other/uv.lock") || strings.Contains(text, "원문과 조항") {
		t.Errorf("unexpected handoff: %s", text[max(0, len(text)-640):])
	}
	for _, id := range []string{"code_review", "conformance"} {
		text := factsText(a.tools.of(id), minFactBytes)
		if !strings.Contains(text, "pytest 통과 3, 실패 1, 건너뜀 2") || strings.Contains(text, "다시 돌린다") {
			t.Errorf("%s did not receive the existing run independently: %q", id, text)
		}
	}
	for _, tool := range a.tools.tools(nil) {
		if tool.Str("name") == "test" {
			t.Error("suite counted as analyzer")
		}
	}
	if r.docs["static_analysis"].PreparationID != p.ID || len(r.asked) != 1 {
		t.Errorf("workspace not reused: %d", len(r.asked))
	}
	doc := r.docs["build"]
	doc.Preparation.Units[0].Commands = []string{"C999"}
	if _, err := stagedoc.Encode(doc); err == nil {
		t.Fatal("missing execution allowed")
	}
}
func TestPreparationRequiresActualEvidence(t *testing.T) {
	runs := map[string]stagedoc.Command{"C1": {State: "exited", ExitCode: ptr(0)}, "C2": {State: "exited", ExitCode: ptr(1)}, "C3": {State: "stopped"}, "C4": {Ready: true}}
	for _, tc := range []struct {
		commands []string
		state    string
	}{
		{nil, "unverified"}, {[]string{"C1"}, "executed"}, {[]string{"C1", "C2"}, "failed"}, {[]string{"C1", "C3"}, "unverified"}, {[]string{"C4"}, "started"}, {[]string{"C2", "C4"}, "failed"},
	} {
		if got := stagedoc.PreparedState(tc.commands, runs); got != tc.state {
			t.Errorf("%v: %s", tc.commands, got)
		}
	}
}
