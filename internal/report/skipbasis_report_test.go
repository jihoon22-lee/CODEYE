package report

import (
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

// The report of an analysis by stages is a basis when each stage ended as its
// model said or for want of what the settings withhold, and none when one was
// cut off or left no record: every task succeeded and no limitation says so
// (TC-1822, TC-1823, TC-1824). One whose stages were all done is none either
// when screens were looked at without pictures because the model's server was
// away for a while (TC-1825).
func TestStagesReportAsASkipBasis(t *testing.T) {
	// ended is a run whose stages are done but for what change does to them.
	ended := func(change func(s *stagesRun)) Report {
		t.Helper()
		s := newStagesRun(t)
		// The platform's own test run of the fixture failed, which is a gap
		// of its own.
		s.why, s.tests = map[string]string{}, nil
		for _, st := range fixtureStages {
			if p := s.parts[st.id]; p["status"] != "not_applicable" {
				p["status"] = "done"
				delete(p, "reason")
				delete(p, "unblock")
			}
		}
		change(s)
		return s.build(t)
	}
	undone := func(s *stagesRun, stage, status, why, condition string) {
		s.set(stage, "status", status)
		s.set(stage, "reason", "까닭")
		s.set(stage, "unblock", "다시 분석한다")
		s.why[stage] = why
		if condition != "" {
			s.condition[stage] = condition
		}
	}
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
		{"not allowed to run the project", func(s *stagesRun) {
			undone(s, "app", "not_done", "repository_code_not_allowed", "repository_code_not_allowed")
			s.limits = map[string][]string{"code_review": {"stage_held_without_commands"}}
		}, ""},
		{"cut off", func(s *stagesRun) { undone(s, "app", "partial", guide.WhyCut, "") }, "stage:app:" + guide.WhyCut},
		{"left open", func(s *stagesRun) { undone(s, "recheck", "partial", guide.WhyIncomplete, "") }, "stage:recheck:" + guide.WhyIncomplete},
		{"no record", func(s *stagesRun) { s.noRecord["load"] = true }, "limitation:" + LimArtifactMissing},
	} {
		r := ended(c.change)
		// The fixture keeps no text of some lines its problems cite.
		r.Limitations = slices.DeleteFunc(r.Limitations, func(l string) bool { return l == LimReviewExcerptsMissing })
		body, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if (r.Status == StatusCompleted) != strings.HasPrefix(c.name, "every stage done") {
			t.Errorf("%s: the report is %s", c.name, r.Status)
		}
		if ok, why := skipbasis.Report(r.Status, body); ok != (c.why == "") || why != c.why {
			t.Errorf("%s: %v %q, want %q; limitations %v", c.name, ok, why, c.why, r.Limitations)
		}
	}
}
