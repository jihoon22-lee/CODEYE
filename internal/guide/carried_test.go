package guide

import (
	"slices"
	"strings"
	"testing"
)

// carry is a problem an earlier analysis found, in app/loans.py unless set
// says otherwise. Its code changed: a fix can be in app/loans.py.
func carry(t *testing.T, id, item, severity string, set, verdict Entry) Carried {
	t.Helper()
	e := clone(t, Entry{"id": id, "result_item": item, "severity": severity, "occurs": OccursUsual, "title": "제목 " + id, "condition": "x", "impact": "x", "fix": "x", "locations": []any{"app/loans.py:60-71"}}, set)
	return Carried{Entry: e, Verdict: verdict, Again: true, Fix: func(p string) bool { return p == "app/loans.py" }}
}

// argued is a verdict on a problem that harms a user, set over it.
func argued(t *testing.T, verdict string, set Entry) Entry {
	t.Helper()
	return clone(t, Entry{"verdict": verdict, "reason": "x", "occurs": OccursUsual, "broken_promise": "", "user_harm": "x"}, set)
}

func names(l []Entry) string { return strings.Join(fields(l, "id"), " ") }

// TC-1919: what an earlier analysis left to argue again is argued with what
// this one found, the severe ones first and a new one before an old one that
// is as severe, and the improvements last. An old one is as severe, and of the
// kind, that the last verdict says. One whose verdict stands is handed to
// nobody, and the limit counts both.
func TestCarriedProblemsAreArguedWithTheNewOnes(t *testing.T) {
	p, r := pack(t), example(t)
	r.Stages = map[string]*StageResult{"test": {Lists: map[string][]Entry{listProblems: {
		{"id": "new-low", "result_item": "error", "severity": "low"}, {"id": "new-better", "result_item": "improvement", "severity": "medium"},
		{"id": "new-high", "result_item": "error", "severity": "high"}, {"id": "new-medium", "result_item": "error", "severity": "medium"}}}}}
	settled := carry(t, "old-settled", "error", "critical", nil, argued(t, VerdictReproduced, nil))
	settled.Again = false
	hidden := settled
	hidden.Entry, hidden.Hidden = clone(t, settled.Entry, Entry{"id": "old-hidden"}), true
	r.Earlier.Problems = []Carried{settled,
		carry(t, "old-lowered", "error", "critical", nil, argued(t, VerdictReproduced, Entry{"severity": "low", "occurs": OccursRare})),
		carry(t, "old-harmless", "error", "medium", nil, argued(t, VerdictReproduced, Entry{"user_harm": ""})),
		carry(t, "old-high", "vulnerability", "high", nil, argued(t, VerdictByCode, nil)),
		carry(t, "old-open", "error", "medium", nil, nil), hidden}
	st := p.Stage("recheck")
	order := func(limit int) (string, string) {
		shares, over, once := p.Shares(st, r, 6, limit)
		if once {
			t.Error("the recheck is one conversation")
		}
		var out []string
		for _, s := range shares {
			out = append(out, s.ids()...)
		}
		return strings.Join(out, " "), names(over)
	}
	if got, over := order(100); got != "new-high old-high new-medium old-open new-low old-lowered new-better old-harmless" || over != "" {
		t.Errorf("argued %q, over %q", got, over)
	}
	if got, over := order(4); got != "new-high old-high new-medium old-open" || over != "new-low old-lowered new-better old-harmless" {
		t.Errorf("argued %q, over %q", got, over)
	}
	shares, _, _ := p.Shares(st, r, 6, 100)
	if e := shares[5][st.Each[0]][0]; e.Str("severity") != "low" || e.Str("occurs") != OccursRare || e.Str("condition") != "x" || r.Earlier.Problems[1].Entry.Str("severity") != "critical" {
		t.Errorf("handed out as %v", e)
	}
	if e := shares[7][st.Each[0]][0]; e.Str("result_item") != ItemImprovement || r.Earlier.Problems[2].Entry.Str("result_item") != "error" {
		t.Errorf("handed out as %v", e)
	}

	// Each is left open until it has a verdict, and that is of this analysis.
	share := shares[1]
	if g := p.Missing(st, r, nil, share, nil); len(g) != 1 || !slices.Equal(g[0].Names, []string{"old-high"}) {
		t.Errorf("%v", g)
	}
	verdicts := map[string][]Entry{listVerdicts: {{"problem_id": "old-high", "verdict": VerdictFixed}}}
	if g := p.Missing(st, r, verdicts, share, nil); len(g) != 0 || p.Rest(st, r, verdicts, share) != nil {
		t.Errorf("%v", g)
	}
	if g := p.Missing(st, r, verdicts, nil, nil); len(g) != 1 || !slices.Equal(g[0].Names, []string{"new-high", "new-medium", "old-open", "new-low", "old-lowered", "new-better", "old-harmless"}) {
		t.Errorf("%v", g)
	}
}

// TC-1919: a new verdict that says nothing of how severe the problem is keeps
// what the last one said, not what the stage that found it did.
func TestSeverityOfACarriedProblemStays(t *testing.T) {
	b, h, r := bookAt(t, "recheck", nil)
	r.Earlier.Problems = []Carried{carry(t, "old-lowered", "error", "high", nil, argued(t, VerdictReproduced, Entry{"severity": "low"})),
		carry(t, "old-as-found", "error", "high", nil, argued(t, VerdictReproduced, nil))}
	record := func(id string, set Entry) Entry {
		t.Helper()
		e := clone(t, argued(t, VerdictByCode, Entry{"problem_id": id, "locations": []any{"app/loans.py:61"}}), set)
		if _, faults, err := h.Record(listVerdicts, raw(t, e)); err != nil || faults != nil {
			t.Fatalf("%s: %s %v", id, texts(faults), err)
		}
		l := b.Lists()[listVerdicts]
		return l[slices.IndexFunc(l, func(e Entry) bool { return e.Str("problem_id") == id })]
	}
	if e := record("old-lowered", nil); e.Str("severity") != "low" {
		t.Errorf("%v", e)
	}
	if e := record("old-lowered", Entry{"severity": "medium"}); e.Str("severity") != "medium" {
		t.Errorf("%v", e)
	}
	if e := record("old-as-found", nil); e["severity"] != nil {
		t.Errorf("%v", e)
	}
	if e := record("review-create-loan-double-lend", nil); e["severity"] != nil {
		t.Errorf("%v", e)
	}
}

// TC-1920: only a problem of an earlier analysis can be fixed, and only when
// its code changed. A line in a changed file shows it, or a command that ran
// to its end; without either nothing is confirmed.
func TestFixedNeedsAChangeAndAProof(t *testing.T) {
	unchanged := carry(t, "old-unchanged", "error", "high", nil, argued(t, VerdictUnconfirmed, nil))
	unchanged.Fix = nil
	verdict := func(id string, set Entry) Entry {
		return clone(t, Entry{"problem_id": id, "verdict": VerdictFixed, "occurs": OccursNone, "reason": "이제 거절한다", "locations": []any{"app/loans.py:61"}}, set)
	}
	for name, c := range map[string]struct {
		entry Entry
		want  string
	}{
		"a changed line":                      {verdict("old-changed", nil), ""},
		"a changed line among others":         {verdict("old-changed", Entry{"locations": []any{"app/db.py:3", "app/loans.py:61"}}), ""},
		"a command that ended well":           {verdict("old-changed", Entry{"locations": nil, "evidence": []any{"C901"}}), ""},
		"a command that ended with an error":  {verdict("old-changed", Entry{"locations": nil, "evidence": []any{"C900"}}), ""},
		"an unchanged line and a command":     {verdict("old-changed", Entry{"locations": []any{"app/db.py:3"}, "evidence": []any{"C901"}}), ""},
		"nothing at all":                      {verdict("old-changed", Entry{"locations": nil}), "locations, evidence"},
		"a line of a file that is as it was":  {verdict("old-changed", Entry{"locations": []any{"app/db.py:3"}}), "locations: 고쳐졌다는 근거가 모자란다"},
		"a command that was ended":            {verdict("old-changed", Entry{"locations": nil, "evidence": []any{"C902"}}), "고쳐졌다는 근거가 모자란다"},
		"a command of the last analysis only": {verdict("old-changed", Entry{"evidence": []any{"C999"}}), "evidence[0]: C999은 명령 기록에 없다"},
		"code that did not change":            {verdict("old-unchanged", nil), "verdict: 지난 분석 뒤 이 문제에 걸린 코드가 바뀌지 않았으니"},
		"a problem of this analysis":          {verdict("review-create-loan-double-lend", nil), "verdict: 이번 분석에서 찾은 문제다"},
		"a problem nobody found":              {verdict("ghost", nil), "problem_id: 문제 목록에 없는"},
		"not confirmed needs no proof":        {verdict("old-changed", Entry{"verdict": VerdictUnconfirmed, "locations": nil}), ""},
	} {
		b, h, r := bookAt(t, "recheck", nil)
		r.Earlier.Problems = []Carried{carry(t, "old-changed", "error", "high", nil, nil), unchanged}
		command(b, "C900", 1)
		command(b, "C901", 0)
		old := b.world.Command
		b.world.Command = func(id string) (Command, bool) {
			if id == "C902" {
				return Command{ID: id, Stage: "recheck", Kind: "shell", Finished: true}, true
			}
			return old(id)
		}
		_, faults, err := h.Record(listVerdicts, raw(t, c.entry))
		if err != nil || (faults == nil) != (c.want == "") || !strings.Contains(texts(faults), c.want) {
			t.Errorf("%s: %q does not say %q (%v)", name, texts(faults), c.want, err)
		}
	}
}

// TC-1921: a problem of an earlier analysis is known to every stage. Its id
// names it in a check and is taken for a new problem. A new one of the same
// kind in the same place is asked about once in a conversation and taken when
// it is recorded again.
func TestCarriedProblemIsNotRecordedAgain(t *testing.T) {
	r0 := example(t)
	r0.Earlier.Problems = []Carried{carry(t, "old-renew-reserved", "error", "medium", Entry{"checklist_id": "create-loan"}, argued(t, VerdictReproduced, Entry{"locations": []any{"app/db.py:12-14"}})),
		carry(t, "old-renew-twice", "error", "low", nil, nil),
		carry(t, "old-harmless", "error", "low", Entry{"locations": []any{"app/books.py:20"}}, argued(t, VerdictByCode, Entry{"user_harm": ""})),
		carry(t, "old-screen-empty", "error", "medium", Entry{"locations": nil, "checklist_id": "list-books"}, nil)}
	p := pack(t)
	open := func(stage string) (*Book, *Hand) {
		b := p.NewBook(p.Stage(stage), r0, exampleWorld(t, r0))
		return b, b.Hand(nil)
	}
	problem := func(id string, set Entry) Entry {
		return clone(t, Entry{"id": id, "result_item": "error", "severity": "low", "occurs": OccursUsual, "title": "x", "condition": "x", "impact": "x", "fix": "x", "locations": []any{"app/loans.py:70-80"}}, set)
	}
	b, h := open("code_review")
	refused := func(h *Hand, e Entry, want ...string) {
		t.Helper()
		_, faults, err := h.Record(listProblems, raw(t, e))
		if err != nil || faults == nil {
			t.Errorf("%s was taken (%v)", e.Str("id"), err)
		}
		for _, w := range want {
			if !strings.Contains(texts(faults), w) {
				t.Errorf("%q does not say %q", texts(faults), w)
			}
		}
	}
	taken := func(h *Hand, list string, e Entry) {
		t.Helper()
		if _, faults, err := h.Record(list, raw(t, e)); err != nil || faults != nil {
			t.Errorf("%s: %s %v", mustText(e), texts(faults), err)
		}
	}
	refused(h, problem("old-renew-reserved", nil), "id: 지난 분석에서 찾은 문제의 id다", "problem_ids")
	refused(h, problem("review-renew", nil), "같은 곳에 같은 종류로", "old-renew-reserved(제목 old-renew-reserved), old-renew-twice(제목 old-renew-twice)", "그대로 다시 기록한다")
	taken(h, listProblems, problem("review-renew", nil))
	taken(h, listProblems, problem("review-renew", Entry{"title": "고쳐 적는다"}))
	taken(h, listProblems, problem("review-renew-too", nil)) // asked about in this conversation already
	taken(h, listChecks, Entry{"checklist_id": "create-loan", "focus": "errors", "result": "problem", "files": []any{"app/loans.py"}, "problem_ids": []any{"old-renew-reserved"}, "note": "x"})

	// Another conversation is asked for itself: by the place the recheck gave
	// it too, not by another kind, another place or the place next to it.
	other := b.Hand(nil)
	for name, set := range map[string]Entry{"kind": {"result_item": "improvement"}, "file": {"locations": []any{"app/cli.py:50"}}, "line": {"locations": []any{"app/loans.py:72-80"}}, "none": {"locations": nil, "evidence": []any{"C8"}}} {
		taken(other, listProblems, problem("review-other-"+name, set))
	}
	refused(other, problem("review-db", Entry{"locations": []any{"app/cli.py:50", "app/db.py:14"}}), "old-renew-reserved(")
	refused(other, problem("review-renew-once-more", nil), "old-renew-twice(")
	refused(other, problem("review-renew-once-more", Entry{"locations": []any{"app/ghost.py:1"}}), "프로젝트에 없는 파일")
	// The last verdict made an improvement of one: it is met again as either.
	for _, item := range []string{ItemImprovement, "error"} {
		refused(b.Hand(nil), problem("review-books", Entry{"result_item": item, "locations": []any{"app/books.py:20"}}), "old-harmless(")
	}
	taken(b.Hand(nil), listProblems, problem("review-books-doc", Entry{"result_item": "doc_gap", "locations": []any{"app/books.py:20"}}))

	// Without a place the checklist item stands for it.
	_, h = open("app")
	refused(h, problem("app-list", Entry{"locations": nil, "evidence": []any{"C8"}, "checklist_id": "list-books"}), "old-screen-empty(")
	taken(h, listProblems, problem("app-list", Entry{"locations": nil, "evidence": []any{"C8"}, "checklist_id": "list-books"}))
	taken(h, listProblems, problem("app-loan", Entry{"locations": nil, "evidence": []any{"C8"}, "checklist_id": "create-loan"}))
	taken(h, listProblems, problem("app-books", Entry{"locations": []any{"app/books.py:30"}, "checklist_id": "list-books"}))
}

func mustText(e Entry) string { return e.Str("id") + e.Str("checklist_id") }

// TC-1923: the summary chooses among the problems of an earlier analysis too,
// as this recheck left them or else the last one. One that is fixed now is
// none to see first, nor one a person put aside.
func TestCarriedProblemsAreCandidates(t *testing.T) {
	p := pack(t)
	r := resultOf([]Entry{{"id": "new-medium", "result_item": "error", "severity": "medium", "occurs": OccursUsual}}, []Entry{
		argued(t, VerdictReproduced, Entry{"problem_id": "new-medium"}), argued(t, VerdictByCode, Entry{"problem_id": "old-open", "severity": "low"}),
		{"problem_id": "old-fixed", "verdict": VerdictFixed, "occurs": OccursNone}, {"problem_id": "old-wrong", "verdict": VerdictWrong, "occurs": OccursNone}})
	hidden := carry(t, "old-hidden", "error", "critical", nil, argued(t, VerdictReproduced, nil))
	hidden.Hidden = true
	r.Earlier.Problems = []Carried{hidden}
	for id, verdict := range map[string]Entry{"old-high": argued(t, VerdictReproduced, Entry{"severity": "high"}), "old-open": argued(t, VerdictUnconfirmed, nil), "old-left-open": argued(t, VerdictUnconfirmed, nil),
		"old-rare": argued(t, VerdictReproduced, Entry{"occurs": OccursRare}), "old-fixed": argued(t, VerdictReproduced, nil), "old-wrong": argued(t, VerdictReproduced, nil), "old-never-argued": nil} {
		r.Earlier.Problems = append(r.Earlier.Problems, carry(t, id, "error", "medium", nil, verdict))
	}
	var got []string
	for _, c := range p.Candidates(r, nil) {
		got = append(got, c.Problem.Str("id")+" "+c.Severity)
	}
	if want := []string{"old-high high", "new-medium medium", "old-open low"}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}
