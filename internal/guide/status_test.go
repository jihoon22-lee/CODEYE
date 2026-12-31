package guide

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/skipbasis"
)

func finish(status, reason, unblock string) *Proposal { return &Proposal{status, reason, unblock} }

// TC-1695 (TC-1659, TC-1824): the platform decides the status; what the model said
// can lower it but not raise it above its records.
func TestStatusComesFromTheRecords(t *testing.T) {
	p := pack(t)
	r := example(t)
	lists := func(stage string) map[string][]Entry { return r.Stages[stage].Lists }
	empty := func(stage string) map[string][]Entry { return p.NewStageResult(stage).Lists }
	for name, c := range map[string]struct {
		stage   string
		records Records
		status  string
		why     string
		reason  string
		changed bool
	}{
		"done and covered": {"documents", Records{Lists: lists("documents"), Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusDone, WhyModel, "", false},
		"done without a record": {"structure", Records{Lists: empty("structure"), Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusNotDone, WhyNoRecords, "남긴 기록이 없다", true},
		"tests done without a command": {"test", Records{Lists: lists("test"), Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusNotDone, WhyNoCommand, "끝까지 돌아간 명령이 하나도 없다", true},
		"code review done without a command": {"code_review", Records{Lists: lists("code_review"), Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusDone, WhyModel, "", false},
		"done with an item left": {"test", Records{Lists: map[string][]Entry{"suites": lists("test")["suites"], "checks": lists("test")["checks"][:3], "problems": lists("test")["problems"]}, Commands: 4, Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusPartial, WhyIncomplete, "결과가 없는 점검 항목: ", true},
		"the model says less than it did": {"environment", Records{Lists: lists("environment"), Turns: []Turn{{Finish: finish("partial", "legacy 폴더를 읽지 못했다", "")}}},
			StatusPartial, WhyModel, "legacy 폴더를 읽지 못했다", false},
		"cut off with records": {"environment", Records{Lists: lists("environment"), Turns: []Turn{{Cut: "정한 시간 30분이 지났다"}}},
			StatusPartial, WhyCut, "정한 시간 30분이 지났다", false},
		"cut off with nothing": {"structure", Records{Lists: empty("structure"), Turns: []Turn{{Cut: "정한 시간 30분이 지났다"}}},
			StatusNotDone, WhyCut, "정한 시간 30분이 지났다", false},
		"not applicable against the environment": {"app", Records{Lists: empty("app"), Turns: []Turn{{Finish: finish("not_applicable", "화면이 없다", "")}}},
			StatusNotDone, WhyApplies, "해당한다고 했다", true},
		"not applicable in a project with code": {"code_review", Records{Lists: empty("code_review"), Turns: []Turn{{Finish: finish("not_applicable", "볼 것이 없다", "")}}},
			StatusNotDone, WhyApplies, "이 프로젝트에 해당한다", true},
		"not applicable to what a run looks at": {"code_review", Records{Lists: empty("code_review"), Narrowed: true, Turns: []Turn{{Finish: finish("not_applicable", "바뀐 코드가 없다", "")}}},
			StatusNotApplicable, WhyModel, "바뀐 코드가 없다", false},
		"no documents": {"documents", Records{Lists: empty("documents"), Turns: []Turn{{Finish: finish("not_applicable", "README가 없다", "")}}},
			StatusNotApplicable, WhyModel, "README가 없다", false},
		"problems over the limit": {"recheck", Records{Lists: lists("recheck"), Filled: 2, OverLimit: 2, Fill: "다시 따지는 수를 넘었다", Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusPartial, WhyOverLimit, "다시 따지는 수를 넘었다", false},
		"problems over the limit and one without a verdict": {"recheck", Records{Lists: lists("recheck"), Filled: 2, OverLimit: 1, Fill: "다시 따지는 수를 넘었다", Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusPartial, WhyIncomplete, "다시 따지는 수를 넘었다", false},
		"problems over the limit and a conversation done in part": {"recheck", Records{Lists: lists("recheck"), Filled: 2, OverLimit: 2, Fill: "다시 따지는 수를 넘었다", Turns: []Turn{{Finish: finish("partial", "앱을 띄우지 못했다", "")}}},
			StatusPartial, WhyIncomplete, "앱을 띄우지 못했다", false},
		"nothing handed out": {"recheck", Records{Lists: empty("recheck")}, StatusNotApplicable, WhyModel, "맡길 것이 없다", false},
	} {
		s := p.Settle(p.Stage(c.stage), r, c.records)
		if s.Status != c.status || s.Why != c.why || !strings.Contains(s.Reason, c.reason) || (len(s.Changes) > 0) != c.changed {
			t.Errorf("%s: %+v", name, s)
		}
		if s.Status == StatusNotDone && s.Unblock == "" || s.Status != StatusDone && s.Reason == "" || s.Status == StatusDone && s.Reason+s.Unblock != "" {
			t.Errorf("%s: a status the form refuses: %+v", name, s)
		}
		part := &StageResult{Status: s.Status, Reason: s.Reason, Unblock: s.Unblock, Lists: c.records.Lists}
		b, err := p.EncodeStage(c.stage, part)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.DecodeStage(c.stage, b); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TC-1696: the conversations of a stage are put together; one that said
// nothing at the end counts as finished when its share is covered.
func TestStatusOfManyConversations(t *testing.T) {
	p := pack(t)
	r := example(t)
	s := p.Stage("code_review")
	items := r.List("checklist.items")
	half := len(items) / 2
	first, second := Share{"checklist.items": items[:half]}, Share{"checklist.items": items[half:]}
	done := finish("done", "", "")
	all := Records{Lists: r.Stages[s.ID].Lists}

	all.Turns = []Turn{{Share: first, Finish: done}, {Share: second, Cut: "모델이 끊겼다"}}
	if got := p.Settle(s, r, all); got.Status != StatusDone {
		t.Errorf("both shares are covered: %+v", got)
	}
	part := Records{Lists: map[string][]Entry{"problems": all.Lists["problems"]}, Turns: all.Turns}
	covered := fieldSet(first["checklist.items"], "id")
	for _, e := range all.Lists[listChecks] {
		if covered[e.Str("checklist_id")] {
			part.Lists[listChecks] = append(part.Lists[listChecks], e)
		}
	}
	got := p.Settle(s, r, part)
	if got.Status != StatusPartial || got.Why != WhyCut || !strings.Contains(got.Reason, "대화 2개 가운데 1개가 끝맺지 못했다. 모델이 끊겼다") {
		t.Errorf("the second share is open: %+v", got)
	}
	part.Turns = []Turn{{Share: first, Finish: done}, {Share: second, Finish: finish("not_done", "코드를 열지 못했다", "읽기를 켠다")}}
	if got = p.Settle(s, r, part); got.Status != StatusPartial || got.Reason != "코드를 열지 못했다" || got.Unblock != "읽기를 켠다" {
		t.Errorf("one conversation could not: %+v", got)
	}
}

// TC-1810: a stage whose every share has a result is done, also when a
// conversation called it done in part; one check not tried keeps its word.
func TestJudgedStageIsDoneByItsRecords(t *testing.T) {
	p := pack(t)
	r := example(t)
	part := finish("partial", "약속 둘이 일부만 맞는다", "")
	for id, list := range map[string]string{"conformance": "documents.promises", "code_review": "checklist.items"} {
		s := p.Stage(id)
		all := r.List(list)
		half := len(all) / 2
		turns := []Turn{{Share: Share{list: all[:half]}, Finish: finish("done", "", "")}, {Share: Share{list: all[half:]}, Finish: part}}
		got := p.Settle(s, r, Records{Lists: r.Stages[id].Lists, Turns: turns})
		if got.Status != StatusDone || got.Reason != "" || len(got.Changes) != 1 || !strings.Contains(got.Changes[0], part.Reason) {
			t.Errorf("%s: everything has a result: %+v", id, got)
		}
		lists := map[string][]Entry{"problems": r.Stages[id].Lists["problems"]}
		for i, e := range r.Stages[id].Lists[listChecks] {
			if e = maps.Clone(e); i == len(r.Stages[id].Lists[listChecks])-1 {
				e["result"] = resultNotTried
			}
			lists[listChecks] = append(lists[listChecks], e)
		}
		if got = p.Settle(s, r, Records{Lists: lists, Turns: turns}); got.Status != StatusPartial || got.Why != WhyModel || got.Reason != part.Reason {
			t.Errorf("%s: one was not tried: %+v", id, got)
		}
		turns[1].Finish = finish("not_done", "코드를 열지 못했다", "읽기를 켠다")
		if got = p.Settle(s, r, Records{Lists: r.Stages[id].Lists, Turns: turns}); got.Status != StatusPartial {
			t.Errorf("%s: a conversation that could not: %+v", id, got)
		}
	}
	// Elsewhere the records do not say whether everything was done.
	for _, id := range []string{"load", "environment", "recheck"} {
		if p.judged(p.Stage(id)) {
			t.Errorf("%s is not settled by its records", id)
		}
	}
}

// TC-1865, TC-1867: the test and the app stage are settled by their records.
// old is what the same records gave while a conversation's word decided: a
// status a schedule could skip on is never replaced by one it cannot.
func TestTestsAndAppAreSettledByTheirRecords(t *testing.T) {
	p := pack(t)
	item := func(id, kind string) Entry { return Entry{"id": id, "kind": kind} }
	one, two, three := item("one", "api"), item("two", "screen"), item("three", "api")
	// Risky code is tried where a page or an API reaches it, and has no
	// record otherwise.
	risky := item("risky", "risky_code")
	r := &Result{Stages: map[string]*StageResult{"checklist": {Lists: map[string][]Entry{"items": {one, two, three, risky}}}}}
	first, second := Share{"checklist.items": {one, two}}, Share{"checklist.items": {three, risky}}
	// ended is a conversation of a share; runs are the numbers of the test
	// runs it recorded.
	ended := func(share Share, status string, runs ...string) Turn {
		turn := Turn{Share: share, Runs: runs}
		switch status {
		case "cut":
			turn.Cut = "모델이 끊겼다"
		case StatusDone:
			turn.Finish = finish(status, "", "")
		default:
			turn.Finish = finish(status, "까닭", "할 일")
		}
		return turn
	}
	run := func(id, name, result string) Entry { return Entry{"command_id": id, "name": name, "result": result} }
	notRun := run("C7", "pytest", "could_not_run")
	type settled struct{ status, why string }
	const partial, done = StatusPartial, StatusDone
	reported := settled{partial, WhyModel}
	whole := settled{done, WhyModel}
	for _, c := range []struct {
		name  string
		stage string
		// checks are the items with a result; one after "-" was not tried.
		checks   string
		suites   []Entry
		turns    []Turn
		old, now settled
		reason   string
	}{
		{"everything tried, called partial", "test", "one=fail two three risky", nil, []Turn{ended(first, partial), ended(second, done)}, reported, whole, ""},
		{"no item has a test, called partial", "test", "one=no_test two=no_test three=no_test risky=no_test", nil, []Turn{ended(first, partial), ended(second, partial)}, reported, whole, ""},
		{"an item left, called partial", "test", "one two three", nil, []Turn{ended(first, done), ended(second, partial)}, reported, reported, "까닭"},
		{"an item left, called done", "test", "one two three", nil, []Turn{ended(first, done), ended(second, done)}, settled{partial, WhyIncomplete}, settled{partial, WhyIncomplete}, "결과가 없는 점검 항목: risky"},
		{"an item left by one, another called partial", "test", "one two three", nil, []Turn{ended(first, partial), ended(second, done)}, reported, reported, "결과가 없는 점검 항목: risky"},
		{"cut off with an item left", "test", "one two three", nil, []Turn{ended(first, partial), ended(second, "cut")}, settled{partial, WhyCut}, settled{partial, WhyCut}, "대화 2개 가운데 1개가 끝맺지 못했다. 모델이 끊겼다"},

		{"tests that could not be run, called done", "test", "one two three risky", []Entry{notRun}, []Turn{ended(first, done, "C7"), ended(second, done)}, whole, settled{partial, WhyNotRun}, "돌리지 못한 테스트: pytest"},
		{"tests that could not be run, called partial", "test", "one two three risky", []Entry{notRun}, []Turn{ended(first, partial, "C7"), ended(second, done)}, reported, reported, "까닭"},
		{"tests that could not be run, called partial by another", "test", "one two three risky", []Entry{notRun}, []Turn{ended(first, done, "C7"), ended(second, partial)}, reported, reported, "돌리지 못한 테스트: pytest"},
		{"tests that could not be run, a covered conversation cut", "test", "one two three risky", []Entry{notRun}, []Turn{ended(first, "cut", "C7"), ended(second, done)}, whole, settled{partial, WhyNotRun}, "돌리지 못한 테스트: pytest"},
		{"tests that could not be run and an item left", "test", "one two three", []Entry{notRun}, []Turn{ended(first, done, "C7"), ended(second, done)}, settled{partial, WhyIncomplete}, settled{partial, WhyIncomplete}, "결과가 없는 점검 항목: risky. 돌리지 못한 테스트: pytest"},

		{"run later under the same name, called done", "test", "one two three risky", []Entry{notRun, run("C34", " pytest ", "fail")}, []Turn{ended(first, done, "C7", "C34"), ended(second, done)}, whole, whole, ""},
		{"run later under the same name, called partial", "test", "one two three risky", []Entry{notRun, run("C34", "pytest", "pass")}, []Turn{ended(first, partial, "C7", "C34"), ended(second, done)}, reported, whole, ""},
		{"run later by another conversation", "test", "one two three risky", []Entry{notRun, run("C34", "pytest", "pass")}, []Turn{ended(first, partial, "C7"), ended(second, done, "C34")}, reported, whole, ""},
		{"run later under another name", "test", "one two three risky", []Entry{notRun, run("C34", "pytest -x", "pass")}, []Turn{ended(first, done, "C7", "C34"), ended(second, done)}, whole, settled{partial, WhyNotRun}, "돌리지 못한 테스트: pytest"},
		{"run before it could not be", "test", "one two three risky", []Entry{run("C34", "pytest", "could_not_run"), run("C7", "pytest", "pass")}, []Turn{ended(first, done, "C7", "C34"), ended(second, done)}, whole, settled{partial, WhyNotRun}, "돌리지 못한 테스트: pytest"},
		{"tried twice in vain", "test", "one two three risky", []Entry{notRun, run("C34", "pytest", "could_not_run")}, []Turn{ended(first, done, "C7", "C34"), ended(second, done)}, whole, settled{partial, WhyNotRun}, "돌리지 못한 테스트: pytest"},

		{"everything used, called partial", "app", "one=fail two three", nil, []Turn{ended(first, partial), ended(second, partial)}, reported, whole, ""},
		{"something not tried, called partial", "app", "one -two three", nil, []Turn{ended(first, partial), ended(second, done)}, reported, reported, "까닭"},
		{"something not tried, called done", "app", "one -two three", nil, []Turn{ended(first, done), ended(second, done)}, settled{partial, WhyIncomplete}, settled{partial, WhyIncomplete}, "해 보지 못한 것: use-two"},
		{"something not tried by one, another called partial", "app", "one -two three", nil, []Turn{ended(first, done), ended(second, partial)}, reported, reported, "해 보지 못한 것: use-two"},
		{"nothing at all could be done by one", "app", "one two", nil, []Turn{ended(first, done), ended(second, StatusNotDone)}, reported, reported, "까닭"},
	} {
		t.Run(c.name, func(t *testing.T) {
			lists := map[string][]Entry{"problems": nil, listChecks: nil}
			for _, id := range strings.Fields(c.checks) {
				id, result, ok := strings.Cut(id, "=")
				if !ok {
					result = "pass"
				}
				if rest, skipped := strings.CutPrefix(id, "-"); skipped {
					id, result = rest, resultNotTried
				}
				lists[listChecks] = append(lists[listChecks], Entry{"id": "use-" + id, "checklist_id": id, "result": result})
			}
			if c.stage == "test" {
				lists["suites"] = c.suites
			}
			got := p.Settle(p.Stage(c.stage), r, Records{Lists: lists, Turns: c.turns, Commands: 1})
			if (settled{got.Status, got.Why}) != c.now || got.Status == done && got.Reason != "" || !strings.HasPrefix(got.Reason, c.reason) {
				t.Errorf("%+v, want %v because %q", got, c.now, c.reason)
			}
			stands := func(s settled) bool {
				ok, _ := skipbasis.Report("partial", fmt.Appendf(nil, `{"status":"partial","coverage":{"test_status":"not_run"},"analysis":{"stages":[{"id":%q,"status":%q,"decided_by":%q}]}}`, c.stage, s.status, s.why))
				return ok
			}
			if stands(c.old) && !stands(c.now) {
				t.Errorf("a schedule skipped on %v and does not on %v", c.old, c.now)
			}
			// What a conversation said of a part it covered stays in the record.
			for _, turn := range c.turns {
				if f := turn.Finish; f != nil && f.Status == partial && !strings.Contains(got.Reason+strings.Join(got.Changes, " "), f.Reason) {
					t.Errorf("the reason %q is gone: %+v", f.Reason, got)
				}
			}
		})
	}
}

// TC-1696: how a stage is split comes from stages.json alone.
func TestSharesFollowTheGuide(t *testing.T) {
	p := pack(t)
	r := example(t)
	sizes := func(id, per string, each ...string) (out []int, over int, once bool) {
		s := *p.Stage(id)
		if per != "" {
			s.Per, s.Each = per, each
		}
		shares, left, once := p.Shares(&s, r, 6, 3)
		for _, sh := range shares {
			out = append(out, len(sh.ids()))
		}
		return out, len(left), once
	}
	if got, _, _ := sizes("code_review", ""); !slices.Equal(got, []int{6, 1}) {
		t.Errorf("code review in batches of %v", got)
	}
	if _, _, once := sizes("load", ""); !once {
		t.Error("the load stage is one conversation")
	}
	if got, _, once := sizes("test", ""); once || !slices.Equal(got, []int{6, 1}) {
		t.Errorf("tests in batches of %v", got)
	}
	// The same stage, handed out in batches by the guide.
	if got, _, once := sizes("load", PerChecklistBatch, "checklist.items"); once || !slices.Equal(got, []int{6, 1}) {
		t.Errorf("load in batches of %v", got)
	}
	got, over, _ := sizes("recheck", "")
	if !slices.Equal(got, []int{1, 1, 1}) || over != len(p.JudgmentCandidates(r))-3 {
		t.Errorf("recheck %v, %d over", got, over)
	}
	if got, want := len(p.JudgmentCandidates(r)), len(p.Problems(r)); got != want {
		t.Errorf("%d of %d problems are argued again", got, want)
	}
}

// TC-1907: every problem is argued again, the improvements after all the
// others and the severe ones first in each part, so that a limit leaves out
// the slight improvements first.
func TestImprovementsAreArguedAgainLast(t *testing.T) {
	p := pack(t)
	var problems []Entry
	for _, x := range []string{"improvement medium a", "error low b", "vulnerability medium c", "doc_gap high d", "improvement low e", "improvement medium f", "error medium g", "error critical h"} {
		f := strings.Fields(x)
		problems = append(problems, Entry{"id": f[2], "result_item": f[0], "severity": f[1]})
	}
	r := resultOf(problems, nil)
	if got := strings.Join(fields(p.JudgmentCandidates(r), "id"), ""); got != "hdcgbafe" {
		t.Errorf("argued again in the order %s", got)
	}
	shares, over, _ := p.Shares(p.Stage("recheck"), r, 6, 6)
	var got []string
	for _, s := range shares {
		got = append(got, strings.Join(s.ids(), "+"))
	}
	if strings.Join(got, "") != "hdcgba" || strings.Join(fields(over, "id"), "") != "fe" {
		t.Errorf("a limit of 6 takes %v and leaves %v", got, fields(over, "id"))
	}
	if gaps := p.Missing(p.Stage("recheck"), r, map[string][]Entry{"verdicts": {{"problem_id": "h"}}}, nil, nil); len(gaps) != 1 || strings.Join(gaps[0].Names, "") != "dcgbafe" {
		t.Errorf("left open: %+v", gaps)
	}
}

// TC-1814: the app stage takes ten items at a time, whatever the platform's
// own number is. A piece of risky code goes along with the items next to it:
// it fills no conversation and makes none, unless there is nothing else.
func TestAppIsUsedTenItemsAtATime(t *testing.T) {
	p := pack(t)
	s := p.Stage("app")
	list := func(kinds string) *Result {
		r := &Result{Stages: map[string]*StageResult{"checklist": {Lists: map[string][]Entry{"items": nil}}}}
		for i, k := range kinds {
			r.Stages["checklist"].Lists["items"] = append(r.Stages["checklist"].Lists["items"], Entry{"id": fmt.Sprintf("%c%d", k, i), "kind": map[rune]string{'u': "screen", 'r': "risky_code"}[k]})
		}
		return r
	}
	u := strings.Repeat("u", 10)
	for kinds, want := range map[string][]int{
		"": nil, "uuu": {3}, u: {10}, u + "u": {10, 1}, u + "rrr": {13}, "rr" + u + "ru": {13, 1},
		u + u + u + u + u + u: {10, 10, 10, 10, 10, 10}, strings.Repeat("r", 12): {10, 2},
	} {
		shares, over, once := p.Shares(s, list(kinds), 6, 3)
		var got []int
		var ids []string
		for _, sh := range shares {
			got, ids = append(got, len(sh.ids())), append(ids, sh.ids()...)
		}
		if once || len(over) > 0 || !slices.Equal(got, want) || !slices.Equal(ids, fields(list(kinds).List("checklist.items"), "id")) {
			t.Errorf("%q in batches of %v: %v", kinds, got, ids)
		}
	}
}

// TC-1815: a conversation answers for its own share. What another one could
// not try is not open in it, and the whole stage still is done in part.
func TestShareOfTheAppAnswersForItself(t *testing.T) {
	p := pack(t)
	r := example(t)
	s := p.Stage("app")
	items := r.List("checklist.items")
	first, second := Share{"checklist.items": items[:1]}, Share{"checklist.items": items[1:2]}
	id, other := items[0].Str("id"), items[1].Str("id")
	lists := map[string][]Entry{listChecks: {{"id": "x", "checklist_id": id, "result": resultNotTried, "note": "원격 저장소가 없다"}, {"id": "y", "checklist_id": other, "result": "pass"}}}
	gaps := p.Missing(s, r, lists, first, nil)
	if len(gaps) != 1 || gaps[0].String() != "해 보지 못한 것: x" || gaps[0].Skipped["x"] != "원격 저장소가 없다" {
		t.Errorf("%+v", gaps)
	}
	if gaps = p.Missing(s, r, lists, second, nil); len(gaps) != 0 {
		t.Errorf("%+v", gaps)
	}
	done := finish("done", "", "")
	// The second conversation was cut, but its share is covered.
	turns := []Turn{{Share: first, Finish: finish("partial", "원격이 없다", "")}, {Share: second, Cut: "모델이 끊겼다"}}
	r.Stages["checklist"].Lists["items"] = items[:2]
	if got := p.Settle(s, r, Records{Lists: lists, Turns: turns, Commands: 1}); got.Status != StatusPartial || got.Reason != "원격이 없다" {
		t.Errorf("%+v", got)
	}
	turns[0].Finish, turns[1].Finish = done, done
	if got := p.Settle(s, r, Records{Lists: lists, Turns: turns, Commands: 1}); got.Status != StatusPartial || got.Why != WhyIncomplete || got.Reason != "해 보지 못한 것: x" {
		t.Errorf("%+v", got)
	}
}

// TC-1827: what a cut conversation leaves to the next one is what has no
// result or was not tried, and what no record names. A covered share leaves
// nothing.
func TestRestOfAShare(t *testing.T) {
	p := pack(t)
	r := example(t)
	item := func(id, kind string) Entry { return Entry{"id": id, "kind": kind} }
	ids := func(s Share) string {
		var out []string
		for _, l := range s {
			out = append(out, fields(l, "id")...)
		}
		return strings.Join(out, " ")
	}
	items := Share{"checklist.items": {item("a", "screen"), item("b", "screen"), item("c", "api"), item("d", "risky_code"), item("e", "risky_code")}}
	named := func(id, result string, more Entry) Entry {
		e := Entry{"id": "use-" + id, "result": result}
		maps.Copy(e, more)
		return e
	}
	app := map[string][]Entry{listChecks: {named("a", "pass", Entry{"checklist_id": "a"}), named("b", resultNotTried, Entry{"checklist_id": "b"}), named("d", "fail", Entry{"checklist_id": "d"})}}
	if got := ids(p.Rest(p.Stage("app"), r, app, items)); got != "b c e" {
		t.Errorf("app: %s", got)
	}
	app[listChecks] = append(app[listChecks][:1], named("b", "pass", Entry{"checklist_id": "b"}), named("c", "fail", Entry{"checklist_id": "c"}))
	if got := p.Rest(p.Stage("app"), r, app, items); got != nil {
		t.Errorf("a covered share leaves %v", got)
	}
	one := Entry{"checklist_id": "a", "focus": "errors", "result": "clear"}
	if got := ids(p.Rest(p.Stage("code_review"), r, map[string][]Entry{listChecks: {one}}, Share{"checklist.items": {item("a", "api")}})); got != "a" {
		t.Errorf("an item seen for one of its focuses: %s", got)
	}
	problem := Share{"code_review.problems": {{"id": "p"}}}
	if got := ids(p.Rest(p.Stage("recheck"), r, nil, problem)); got != "p" {
		t.Errorf("recheck: %s", got)
	}
	if got := p.Rest(p.Stage("recheck"), r, map[string][]Entry{"verdicts": {{"problem_id": "p", "verdict": "wrong"}}}, problem); got != nil {
		t.Errorf("a judged problem is left: %v", got)
	}
}

// TC-1816: which results were called not tried, and why, is known beside
// what has no result at all. The words a report gives do not change.
func TestMissingTellsTheUntriedApart(t *testing.T) {
	p := pack(t)
	r := example(t)
	item, promise := r.List("checklist.items")[0].Str("id"), r.List("documents.promises")[0].Str("id")
	for id, c := range map[string]struct {
		skips []string
		list  string
		entry Entry
		what  string
		name  string
	}{
		"code_review": {[]string{listChecks}, listChecks, Entry{"checklist_id": item, "focus": "errors"}, "보지 않은 것", item + "(errors)"},
		"conformance": {[]string{listChecks}, listChecks, Entry{"promise_id": promise}, "대조하지 않은 약속", promise},
		"app":         {[]string{listChecks}, listChecks, Entry{"id": "x", "checklist_id": item}, "해 보지 못한 것", "x"},
		"load":        {[]string{"concurrent_checks", "restart_checks"}, "restart_checks", Entry{"id": "x"}, "해 보지 못한 것", "x"},
		"test":        {}, "recheck": {}, "environment": {},
	} {
		s := p.Stage(id)
		if !slices.Equal(s.Skips, c.skips) {
			t.Errorf("%s may leave out in %v", id, s.Skips)
		}
		if c.list == "" {
			continue
		}
		c.entry["result"], c.entry["note"] = resultNotTried, "까닭"
		gaps := p.Missing(s, r, map[string][]Entry{c.list: {c.entry}}, nil, nil)
		i := slices.IndexFunc(gaps, func(g Gap) bool { return g.What == c.what })
		if i < 0 || !slices.Contains(gaps[i].Names, c.name) || !maps.Equal(gaps[i].Skipped, map[string]string{c.name: "까닭"}) || strings.Contains(p.gapText(gaps), "까닭") {
			t.Errorf("%s: %+v", id, gaps)
		}
	}
}

// TC-1821: the screens a conversation used and kept no picture of are named.
// The status does not depend on them.
func TestUnseenScreensAreNamed(t *testing.T) {
	p := pack(t)
	s := p.Stage("app")
	list := func(id, kind string) Entry { return Entry{"id": id, "kind": kind} }
	share := Share{"checklist.items": {list("seen", "screen"), list("twice", "screen"), list("unseen", "screen"), list("untried", "screen"), list("open", "screen"), list("list", "api")}}
	lists := map[string][]Entry{listChecks: {
		{"id": "a", "checklist_id": "seen", "result": "pass", "screenshot": "seen"},
		{"id": "b", "checklist_id": "twice", "result": "pass"}, {"id": "c", "checklist_id": "twice", "result": "fail", "screenshot": "twice"},
		{"id": "d", "checklist_id": "unseen", "result": "pass"}, {"id": "e", "checklist_id": "untried", "result": "not_tried"},
		{"id": "f", "checklist_id": "list", "result": "pass"}, {"id": "g", "checklist_id": "elsewhere", "result": "pass"},
	}}
	for _, c := range []struct {
		kinds []string
		want  []string
	}{{[]string{"web_app"}, []string{"unseen"}}, {[]string{"api_server"}, []string{"unseen"}}, {[]string{"desktop_app", "web_app"}, []string{"unseen"}}, {[]string{"desktop_app", "cli"}, nil}} {
		before := &Result{Stages: map[string]*StageResult{"environment": {Lists: map[string][]Entry{"components": nil}}}}
		for _, k := range c.kinds {
			before.Stages["environment"].Lists["components"] = append(before.Stages["environment"].Lists["components"], Entry{"id": k, "kind": k})
		}
		if got := p.Unseen(s, before, lists, share); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v", c.kinds, got)
		}
		if got := p.Unseen(p.Stage("test"), before, lists, share); got != nil {
			t.Errorf("the tests keep no pictures: %v", got)
		}
	}
	for _, g := range p.Missing(s, &Result{}, lists, share, nil) {
		if slices.Contains(g.Names, "unseen") {
			t.Errorf("%+v", g)
		}
	}
}

// TC-1695: what a stage would still have to do is said by name, and the
// example, which its own checker passes, lacks nothing where it says done.
func TestMissingNamesWhatIsLeft(t *testing.T) {
	p := pack(t)
	r := example(t)
	for i := range p.Stages {
		s := &p.Stages[i]
		if gaps := p.Missing(s, r, r.Stages[s.ID].Lists, nil, nil); r.Stages[s.ID].Status == StatusDone && len(gaps) > 0 {
			t.Errorf("%s is done with %v left", s.ID, gaps)
		}
		if gaps := p.Missing(s, r, p.NewStageResult(s.ID).Lists, nil, nil); len(gaps) == 0 {
			t.Errorf("%s with no record lacks nothing", s.ID)
		}
	}
	lists := map[string][]Entry{"tools": r.List("static_analysis.tools"), "judgements": {{"id": "a", "finding_ids": []any{"F1"}}}}
	if gaps := p.Missing(p.Stage("static_analysis"), r, lists, nil, []string{"F1", "F2"}); len(gaps) != 1 || gaps[0].String() != "판단하지 않은 도구 결과: F2" {
		t.Errorf("%v", gaps)
	}
	long := Gap{What: "x", Names: strings.Split(strings.Repeat("a,", 11)+"a", ",")}
	if got := long.String(); !strings.HasSuffix(got, " 밖 4개") {
		t.Errorf("%q", got)
	}
}

// TC-1657 (part): all thirteen stages of an analysis that could do nothing
// still make a result the checker passes.
func TestResultOfAnAnalysisThatCouldDoNothing(t *testing.T) {
	p := pack(t)
	r := &Result{Project: Project{Name: "x", Revision: "unknown"}, Stages: map[string]*StageResult{}}
	for i := range p.Stages {
		part := p.NewStageResult(p.Stages[i].ID)
		part.Status, part.Reason, part.Unblock = StatusNotDone, "분석에 쓸 모델이 없다", "모델을 연결한다"
		r.Stages[p.Stages[i].ID] = part
	}
	checkResult(t, r, []string{}...)
}

// TC-1692: a stage gets every earlier status with its reason, the lists it
// receives whole and its share of the lists handed out, and nothing else.
func TestGivenHoldsWhatTheGuideNames(t *testing.T) {
	p := pack(t)
	r := example(t)
	s := p.Stage("code_review")
	items := r.List("checklist.items")[2:4]
	b, err := p.Given(s, r, Share{"checklist.items": items})
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{`"environment":{"title":"환경 파악","status":"done"`, `"components":[`, `"test":{`, items[0].Str("id")} {
		if !strings.Contains(text, want) {
			t.Errorf("nothing of %s", want)
		}
	}
	for _, not := range []string{`"languages"`, `"conformance"`, `"suites"`, `"id":"` + r.List("checklist.items")[0].Str("id") + `"`} {
		if strings.Contains(text, not) {
			t.Errorf("%s is not for this conversation", not)
		}
	}
	if strings.Index(text, `"environment"`) > strings.Index(text, `"documents"`) {
		t.Error("stages out of order")
	}
	r.Stages["build"].Status, r.Stages["build"].Reason, r.Stages["build"].Unblock = StatusNotDone, "PostgreSQL이 없다", "설치한다"
	if b, _ = p.Given(p.Stage("summary"), r, nil); !strings.Contains(string(b), `"build":{"title":"빌드·실행 준비","status":"not_done","reason":"PostgreSQL이 없다","unblock":"설치한다"`) {
		t.Errorf("the reason of an earlier stage is missing: %.400s", b)
	}
}
