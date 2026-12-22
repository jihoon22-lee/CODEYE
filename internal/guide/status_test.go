package guide

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func finish(status, reason, unblock string) *Proposal { return &Proposal{status, reason, unblock} }

// TC-1695 (TC-1659): the platform decides the status; what the model said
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
		"problems over the limit": {"recheck", Records{Lists: lists("recheck"), Filled: 2, Fill: "다시 따지는 수를 넘었다", Turns: []Turn{{Finish: finish("done", "", "")}}},
			StatusPartial, WhyIncomplete, "다시 따지는 수를 넘었다", false},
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
	for _, id := range []string{"test", "app", "load", "environment", "recheck"} {
		if p.judged(p.Stage(id)) {
			t.Errorf("%s is not settled by its records", id)
		}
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
	if _, _, once := sizes("app", ""); !once {
		t.Error("the app stage is one conversation")
	}
	if got, _, once := sizes("test", ""); once || !slices.Equal(got, []int{6, 1}) {
		t.Errorf("tests in batches of %v", got)
	}
	// The same stage, handed out in batches by the guide.
	if got, _, once := sizes("app", PerChecklistBatch, "checklist.items"); once || !slices.Equal(got, []int{6, 1}) {
		t.Errorf("the app in batches of %v", got)
	}
	got, over, _ := sizes("recheck", "")
	if !slices.Equal(got, []int{1, 1, 1}) || over != len(p.toRecheck(r))-3 {
		t.Errorf("recheck %v, %d over", got, over)
	}
	severity := -1
	for _, e := range p.toRecheck(r) {
		n := slices.Index(severities, e.Str("severity"))
		if n < severity || !Rechecked(e.Str("result_item")) {
			t.Errorf("%s out of order or not argued again", e.Str("id"))
		}
		severity = n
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
	if got := gapText(p.Missing(p.Stage("static_analysis"), r, lists, nil, []string{"F1", "F2"})); got != "판단하지 않은 도구 결과: F2" {
		t.Errorf("%q", got)
	}
	long := Gap{"x", strings.Split(strings.Repeat("a,", 11)+"a", ",")}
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
