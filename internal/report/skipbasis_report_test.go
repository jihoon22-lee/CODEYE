package report

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/skipbasis"
)

// A report the builder writes for an analysis whose every task succeeded but
// that had no model review (the common default without a configured model)
// is partial; its limitations repeat for the same inputs, so it is a basis
// a scheduled run with the same inputs may skip on. The same run with a
// required tool record that never arrived is not.
func TestBuiltPartialReportIsASkipBasis(t *testing.T) {
	asked := func(r Report) (bool, string) {
		t.Helper()
		body, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return skipbasis.Report(r.Status, body)
	}

	f := newFixture(t, goVet(t))
	got := build(t, f.in, DefaultRegistry())
	if got.Status != StatusPartial {
		t.Fatalf("status %s, want partial without model review", got.Status)
	}
	if ok, why := asked(got); !ok {
		t.Fatalf("partial report without model review is no basis: %s; limitations %v", why, got.Limitations)
	}

	f = newFixture(t, goVet(t))
	delete(f.in.Bodies, f.docArt)
	got = build(t, f.in, DefaultRegistry())
	if ok, why := asked(got); ok || why != "limitation:"+LimArtifactMissing {
		t.Fatalf("missing required record: %v %q; limitations %v", ok, why, got.Limitations)
	}
}

// allDone is a run whose stages are done or do not apply.
func allDone(t *testing.T) *stagesRun {
	t.Helper()
	s := newStagesRun(t)
	s.why = map[string]string{}
	for _, st := range fixtureStages {
		if p := s.parts[st.id]; p["status"] != "not_applicable" {
			p["status"] = "done"
			delete(p, "reason")
			delete(p, "unblock")
		}
	}
	return s
}

func (s *stagesRun) undone(stage, status, why, condition string) {
	s.set(stage, "status", status)
	s.set(stage, "reason", "까닭")
	s.set(stage, "unblock", "다시 분석한다")
	s.why[stage] = why
	if condition != "" {
		s.condition[stage] = condition
	}
}

// basis is the report of the run as a later schedule reads it; change alters
// what the builder gets.
func (s *stagesRun) basis(t *testing.T, change func(s *stagesRun)) (Report, []byte) {
	t.Helper()
	s.input(t)
	if change != nil {
		change(s)
	}
	r := build(t, s.in, mustRegistry(t))
	// The fixture keeps no text of some lines its problems cite.
	r.Limitations = slices.DeleteFunc(r.Limitations, func(l string) bool { return l == LimReviewExcerptsMissing })
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return r, body
}

// The report of an analysis by stages is a basis when each stage ended as its
// model said or for want of what the settings withhold, and none when one was
// cut off or left no record: every task succeeded and no limitation says so
// (TC-1822, TC-1823, TC-1824). One whose stages were all done is none either
// when screens were looked at without pictures because the model's server was
// away for a while (TC-1825).
func TestStagesReportAsASkipBasis(t *testing.T) {
	undone := (*stagesRun).undone
	for _, c := range []struct {
		name   string
		change func(s *stagesRun)
		why    string
	}{
		{"every stage done", func(*stagesRun) {}, ""},
		{"every stage done, without the pictures the model's server refuses", func(s *stagesRun) {
			s.limits = map[string][]string{"app": {"stage_held_without_pictures:model_request_refused"}}
		}, ""},
		{"every stage done, without pictures after the server was away", func(s *stagesRun) {
			s.limits = map[string][]string{"app": {"stage_held_without_pictures:model_unavailable"}}
		}, "limitation:stage_held_without_pictures"},
		{"ended in part by the model", func(s *stagesRun) { undone(s, "app", "partial", guide.WhyModel, "") }, ""},
		{"only problems over the limit left", func(s *stagesRun) { undone(s, "recheck", "partial", guide.WhyOverLimit, "") }, ""},
		{"only tests that could not be run left", func(s *stagesRun) { undone(s, "test", "partial", guide.WhyNotRun, "") }, ""},
		{"not allowed to run the project", func(s *stagesRun) {
			undone(s, "app", "not_done", "repository_code_not_allowed", "repository_code_not_allowed")
			s.limits = map[string][]string{"code_review": {"stage_held_without_commands"}}
		}, ""},
		{"cut off", func(s *stagesRun) { undone(s, "app", "partial", guide.WhyCut, "") }, "stage:app:" + guide.WhyCut},
		{"left open", func(s *stagesRun) { undone(s, "recheck", "partial", guide.WhyIncomplete, "") }, "stage:recheck:" + guide.WhyIncomplete},
		{"no record", func(s *stagesRun) { s.noRecord["load"] = true }, "limitation:" + LimArtifactMissing},
	} {
		s := allDone(t)
		// The platform's own test run of the fixture failed, which is a gap
		// of its own.
		s.tests = nil
		c.change(s)
		r, body := s.basis(t, nil)
		if (r.Status == StatusCompleted) != strings.HasPrefix(c.name, "every stage done") {
			t.Errorf("%s: the report is %s", c.name, r.Status)
		}
		if ok, why := skipbasis.Report(r.Status, body); ok != (c.why == "") || why != c.why {
			t.Errorf("%s: %v %q, want %q; limitations %v", c.name, ok, why, c.why, r.Limitations)
		}
	}
}

// TC-1867: tests that could not be run make no schedule analyse again that
// skipped while the stage was called done: whatever else the report says, it
// is a basis exactly when the same report with that stage done is one.
func TestTestsNotRunAreABasisWhereDoneOnesAre(t *testing.T) {
	unsupported := func(key, stage, reason string) func(s *stagesRun) {
		return func(s *stagesRun) {
			s.in.Tasks = append(s.in.Tasks, TaskFacts{ID: "0195f3a0-0000-7000-8000-00000000ffff", Key: key, Stage: stage, Status: "unsupported", Reason: &reason, ExecutionOrdinal: 1})
		}
	}
	// The records of the analyzers: ruff's is required, opengrep's is not.
	record := func(s *stagesRun, tool string) int {
		n := slices.Index([]string{"ruff", "gitleaks", "opengrep"}, tool)
		return slices.IndexFunc(s.in.Artifacts, func(a ArtifactRef) bool {
			if a.Role == "observations" {
				n--
			}
			return n < 0
		})
	}
	for _, c := range []struct {
		name string
		// whole: with the test stage done the report is a completed one.
		whole bool
		// run changes what the stages recorded, change what the builder gets.
		run, change func(s *stagesRun)
	}{
		{"nothing else", true, nil, nil},
		{"the platform's own run of the tests failed", true, func(s *stagesRun) { s.tests = newStagesRun(t).tests }, nil},
		{"pictures the model's server refuses", true, func(s *stagesRun) { s.limits["app"] = []string{"stage_held_without_pictures:model_request_refused"} }, nil},
		{"pictures while the server was away", true, func(s *stagesRun) { s.limits["app"] = []string{"stage_held_without_pictures:model_unavailable"} }, nil},
		{"another stage the model ended in part", false, func(s *stagesRun) { s.undone("load", "partial", guide.WhyModel, "") }, nil},
		{"another stage cut off", false, func(s *stagesRun) { s.undone("load", "partial", guide.WhyCut, "") }, nil},
		{"no analyzer for the source", false, func(s *stagesRun) { s.rows = nil }, nil},
		{"a language without an analyzer", false, nil, unsupported("pack-gap.php", "static_analysis", "analyzer_pack_missing")},
		{"dependency modules over a limit", false, nil, unsupported("deps.go.omitted", "build", "dependency_module_limit_exceeded")},
		{"test modules over a limit", false, nil, unsupported("test.go.omitted", "test", "test_module_limit_exceeded")},
		{"analyzer modules over a limit", false, nil, unsupported("govet.omitted", "static_analysis", "analyzer_module_limit_exceeded")},
		{"a required task that failed", false, func(s *stagesRun) { s.status["app"] = "failed" }, nil},
		{"an analyzer's record that did not arrive", false, nil, func(s *stagesRun) { delete(s.in.Bodies, s.in.Artifacts[record(s, "ruff")].ID) }},
		{"an analyzer's record that was refused", false, nil, func(s *stagesRun) {
			i := record(s, "opengrep")
			s.replaceBody(t, i, bytes.Replace(s.in.Bodies[s.in.Artifacts[i].ID], []byte(`"task_key":"opengrep"`), []byte(`"task_key":"another"`), 1))
		}},
	} {
		for _, limitation := range []string{"", "opencode_version_untested", "stage_held_without_commands"} {
			ask := func(notRun bool) (Report, string) {
				s := allDone(t)
				s.tests, s.limits = nil, map[string][]string{}
				if limitation != "" {
					s.limits["code_review"] = []string{limitation}
				}
				if c.run != nil {
					c.run(s)
				}
				if notRun {
					s.undone("test", "partial", guide.WhyNotRun, "")
				}
				r, body := s.basis(t, c.change)
				ok, why := skipbasis.Report(r.Status, body)
				if ok != (why == "") {
					t.Errorf("%s: %v %q", c.name, ok, why)
				}
				return r, why
			}
			done, want := ask(false)
			r, got := ask(true)
			if (done.Status == StatusCompleted) != c.whole || r.Status != StatusPartial {
				t.Errorf("%s: the reports are %s and %s; limitations %v", c.name, done.Status, r.Status, done.Limitations)
			}
			if got != want {
				t.Errorf("%s with %q: %q, and %q while the stage was done; limitations %v", c.name, limitation, got, want, r.Limitations)
			}
		}
	}
}
