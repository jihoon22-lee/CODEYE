package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func TestCrossBatchReviewIsIndependentAndKeepsIndividualClaims(t *testing.T) {
	for _, variant := range []string{"both", "split", "lost", "partial"} {
		t.Run(variant, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{Batch: 1}, func(c *chat) opencode.Reply {
				msg := c.texts[0]
				effect := strings.Contains(msg, "담당 질문 · 같은 문제의 사용자 영향 대조")
				remedy := strings.Contains(msg, "담당 질문 · 같은 문제의 수정 범위 대조")
				if !effect && !remedy {
					c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
					for _, id := range c.share() {
						c.record("verdicts", object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "검사 전에 먼저 계산한다", "locations": []string{"app/main.py:4"}, "broken_promise": "재고가 늘지 않는다", "user_harm": "재고 증가"})
					}
					return c.finish("done", "", "")
				}
				if effect == remedy || strings.Contains(msg, "검사 전에 먼저 계산한다") || strings.Contains(msg, "confirmed_by_code") {
					t.Errorf("another judgment leaked")
				}
				tools := c.tools()
				slices.Sort(tools)
				if !slices.Equal(tools, []string{"finish", "record", "records"}) {
					t.Errorf("unexpected access: %v", tools)
				}
				if !strings.Contains(msg, "app/main.py:4") {
					t.Error("no common location")
				}
				if variant == "partial" && remedy {
					return c.finish("partial", "대조를 마치지 못했다", "")
				}
				for _, sets := range [][][]int{{{1}}, {{1, 4}}, {{1, 2}, {2, 3}}, {{0, 2}}} {
					if _, failed := c.try("record", object{"list": "groups", "entry": object{"sets": sets}}); !failed {
						t.Error("accepted malformed partition")
					}
				}
				if _, failed := c.try("record", object{"list": "verdicts", "entry": object{"problem_id": "case-0", "verdict": "wrong"}}); !failed {
					t.Error("verdict changed by comparator")
				}
				sets := [][]int{{1, 2, 3}}
				if remedy && variant == "split" {
					sets = [][]int{{3, 2}}
				}
				c.record("groups", object{"sets": sets})
				return c.finish("done", "", "")
			})
			admissions := r.peer()
			if variant == "lost" {
				admissions.decline = stagedoc.ByRemedy
			}
			a := initialCases(r)
			r.run(preliminary())
			if len(admissions.work) != 5 || len(a.initial.first.lists[listVerdicts]) != 3 {
				t.Fatalf("got %d sessions, %d verdicts", len(admissions.work), len(a.initial.first.lists[listVerdicts]))
			}
			for _, job := range admissions.work[3:] {
				if len(job.Predecessors) != 3 || job.Resource != "read" {
					t.Fatalf("dependency mismatch %+v", job)
				}
			}
			want := map[string]int{"both": 1, "split": 2, "lost": 3, "partial": 3}[variant]
			if len(a.initial.requests) != want {
				t.Fatalf("unexpected QA coverage: %d, want %d", len(a.initial.requests), want)
			}
			r.run(stageTask("recheck"))
			if len(a.articles()) != want || len(r.parts["recheck"].Lists["verdicts"]) != 3 {
				t.Fatal("original records or editorial selection changed")
			}
			if (r.parts["judgment"].Status == guide.StatusDone) != (variant == "both" || variant == "split") {
				t.Errorf("incomplete work mislabeled: %v", r.parts["judgment"].Status)
			}
		})
	}
}

func TestMatchingSuggestionKeepsIndependentUseReview(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := editorialCases(r, 3)
	a.before.Stages["environment"] = &guide.StageResult{Status: "done"}
	ps := a.before.Stages["code_review"].Lists[listProblems]
	ps[0]["result_item"] = guide.ItemImprovement
	vs := a.before.Stages["recheck"].Lists
	x := stagedoc.Cause{ProblemID: "case-0", Location: "app/main.py:4", Signature: "same"}
	y := x
	y.ProblemID = "case-1"
	done := &stagedoc.Finish{Status: guide.StatusDone}
	pair := []string{x.ProblemID, y.ProblemID}
	first := stagedoc.Conversation{Number: 1, Role: "verdict", Finish: done, Share: []string{"case-0", "case-1", "case-2"}, Causes: []stagedoc.Cause{x, y}}
	out := outcome{lists: vs, talks: []stagedoc.Conversation{first}}
	rows := a.comparisonRows(out)
	if len(rows) != 2 || rows[0].Str("id") != "case-0" || rows[1].Str("id") != "case-1" {
		t.Fatalf("unexpected scope %v", rows)
	}
	for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
		out.talks = append(out.talks, stagedoc.Conversation{Number: len(out.talks) + 1, Role: role, Share: pair, Finish: done, Equivalence: &stagedoc.Equivalence{Groups: [][]string{pair}}})
	}
	pending, checks := a.useCases(out)
	if pending["case-0"] != "" || pending["case-1"] != "case-1" || len(checks) != 2 {
		t.Fatalf("usage lost: %v", pending)
	}
	a.initial = a.assess(out)
	articles := a.articles()
	if len(articles) != 2 || articles[0].Str("id") != "case-1" || len(vs[listVerdicts]) != 3 {
		t.Fatalf("wrong editorial selection: %v", articles)
	}
	vs[listVerdicts][0]["user_harm"] = "다른 사용자 영향"
	if len(a.comparisonRows(out)) != 0 {
		t.Fatal("compared different effects")
	}
	a.initial = a.assess(out)
	if len(a.articles()) != 3 {
		t.Fatal("separate suggestion lost")
	}
}

func TestSharedCauseSeeksIndependentReadings(t *testing.T) {
	r := newRig(t, testBase(), Limits{Batch: 4}, func(c *chat) opencode.Reply {
		prompt := c.texts[0]
		if strings.Contains(prompt, "대조만 맡는다") {
			if strings.Contains(prompt, "먼저 계산한다") || strings.Contains(prompt, "case-0") || strings.Contains(prompt, "제외할 제목") {
				t.Error("judgment or unassigned claim leaked")
			}
			c.record("groups", object{"sets": [][]int{{1, 2}}})
			return c.finish("done", "", "")
		}
		c.use("read_file", object{"path": "app/main.py", "start_line": 1, "end_line": 5})
		for _, id := range c.share() {
			v := object{"problem_id": id, "verdict": "confirmed_by_code", "occurs": "usual", "reason": "먼저 계산한다", "locations": []string{"app/main.py:4"}, "broken_promise": "재고가 늘지 않는다", "user_harm": "재고 증가"}
			if id == "case-2" {
				c.record("verdicts", v)
				continue
			}
			c.use("record", object{"list": "verdicts", "entry": v, "common_cause": object{"location": "app/main.py:4", "cause": "수량 검사 순서", "trigger": "음수 수량 처리", "effect": "수량이 증가함"}})
		}
		return c.finish("done", "", "")
	})
	j := r.peer()
	a := initialCases(r)
	ps := a.before.Stages["code_review"].Lists["problems"]
	ps[0]["title"], ps[1]["title"] = "음수 주문을 먼저 계산합니다", "주문하면 재고를 늘립니다"
	ps[0]["severity"] = "critical"
	ps[2]["title"] = "제외할 제목"
	r.run(preliminary())
	c := a.initial.first.talks
	if len(j.work) != 3 || len(c) != 3 || len(c[0].Share) != 3 || len(c[0].Causes) != 2 {
		t.Fatalf("received %d jobs, %d conversations", len(j.work), len(c))
	}
	for _, i := range []int{1, 2} {
		if j.work[i].Resource != "read" || len(j.work[i].Predecessors) != 1 || len(c[i].Share) != 2 || c[i].Equivalence == nil {
			t.Fatalf("unexpected comparison %+v", c[i])
		}
	}
	if c[1].Role != stagedoc.ByEffect || c[2].Role != stagedoc.ByRemedy || c[1].Share[0] != c[2].Share[1] {
		t.Fatal("missing independent roles or reversed order")
	}
	r.run(stageTask("recheck"))
	if len(r.parts["recheck"].Lists[listVerdicts]) != 3 || len(a.articles()) != 2 || a.initial.representatives["case-1"] != "case-0" {
		t.Fatal("lost a verdict, changed priority or combined an unsigned claim")
	}
}

func TestSharedCauseKeepsPendingClaimsSeparateUntilQA(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := editorialCases(r, 3)
	lists := a.before.Stages["recheck"].Lists
	vs := lists[listVerdicts]
	vs[0]["verdict"], vs[1]["verdict"] = "unconfirmed", "unconfirmed"
	vs[0]["severity"], vs[1]["severity"] = "medium", "high"
	x := stagedoc.Cause{ProblemID: "case-0", Location: "app/main.py:4", Signature: "same"}
	y := x
	y.ProblemID = "case-1"
	done := &stagedoc.Finish{Status: guide.StatusDone}
	first := stagedoc.Conversation{Role: "verdict", Number: 1, Share: []string{"case-0", "case-1", "case-2"}, Causes: []stagedoc.Cause{x, y}, Finish: done}
	out := outcome{lists: lists, talks: []stagedoc.Conversation{first}}
	rows := a.comparisonRows(out)
	if len(rows) != 2 || rows[0].Str("id") != x.ProblemID || rows[1].Str("id") != y.ProblemID {
		t.Fatalf("wrong comparison scope: %+v", rows)
	}
	for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
		pair := []string{x.ProblemID, y.ProblemID}
		out.talks = append(out.talks, stagedoc.Conversation{Role: role, Share: pair, Finish: done, Equivalence: &stagedoc.Equivalence{Groups: [][]string{pair}}})
	}
	match := func() bool {
		heads := stagedoc.Representatives(out.talks, a.reviewedClaims(vs))
		return heads[x.ProblemID] == y.ProblemID && heads[y.ProblemID] == y.ProblemID
	}
	if match() || len(a.assess(out).requests) != 3 {
		t.Fatal("deferred claims lost independent QA")
	}
	vs[0]["verdict"] = guide.VerdictReproduced
	if match() {
		t.Fatal("one observation resolved two claims")
	}
	vs[1]["verdict"] = guide.VerdictReproduced
	if !match() {
		t.Fatal("concordant observations failed to select the higher-priority representative")
	}
	vs[1]["locations"] = []any{"app/main.py:3"}
	if match() {
		t.Fatal("changed implementation accepted")
	}
	vs[1]["locations"] = []any{"app/main.py:4"}
	out.talks[2].Equivalence.Groups = [][]string{}
	if match() {
		t.Fatal("split vote ignored")
	}
}

func TestSharedCauseRequiresCompatibleReceipts(t *testing.T) {
	for _, variant := range []string{"changed", "repeated", "differentLine", "document", "noDecision", "wrong", "fixed", "improvement", "outside", "incomplete", "discarded", "unassigned", "separate", "conflicting"} {
		t.Run(variant, func(t *testing.T) {
			r := newRig(t, testBase(), Limits{}, nil)
			r.peer()
			a := editorialCases(r, 2)
			ps, vs := a.before.Stages["code_review"].Lists[listProblems], a.before.Stages["recheck"].Lists[listVerdicts]
			vs[1]["verdict"] = "unconfirmed"
			x := stagedoc.Cause{ProblemID: "case-0", Location: "app/main.py:4", Signature: "same"}
			y := x
			y.ProblemID = "case-1"
			c := stagedoc.Conversation{Number: 1, Role: "verdict", Share: []string{x.ProblemID, y.ProblemID}, Finish: &stagedoc.Finish{Status: guide.StatusDone}}
			var extra []stagedoc.Conversation
			switch variant {
			case "changed":
				y.Signature = "other"
			case "repeated":
				y = x
			case "differentLine":
				vs[1]["locations"] = []any{"app/main.py:2"}
			case "document":
				x.Location, y.Location = "README.md:4", "README.md:4"
				for i := range ps {
					ps[i]["locations"], vs[i]["locations"] = []any{x.Location}, []any{x.Location}
				}
			case "noDecision":
				delete(vs[1], "verdict")
			case "wrong", "fixed":
				vs[1]["verdict"] = variant
			case "improvement":
				ps[1]["result_item"] = guide.ItemImprovement
			case "outside":
				a.change = &change{}
			case "incomplete":
				c.Finish.Status = guide.StatusPartial
			case "discarded":
				c.Discarded = true
			case "unassigned":
				c.Share = c.Share[:1]
			case "separate", "conflicting":
				other := c
				other.Number = 2
				z := y
				if variant == "conflicting" {
					z.Signature = "another claim"
				} else {
					c.Share, other.Share = c.Share[:1], c.Share[1:]
					y = x
				}
				other.Causes = []stagedoc.Cause{z}
				extra = append(extra, other)
			}
			c.Causes = []stagedoc.Cause{x, y}
			out := outcome{lists: a.before.Stages["recheck"].Lists, talks: append([]stagedoc.Conversation{c}, extra...)}
			if rows := a.comparisonRows(out); len(rows) != 0 {
				t.Fatalf("unrelated or unverified claims selected: %v", rows)
			}
		})
	}
}

func TestMatchBatchesPreserveCompleteConditionsAndTheirIndexes(t *testing.T) {
	var inputs []guide.Entry
	for n := range 119 {
		inputs = append(inputs, guide.Entry{"id": string(rune('가' + n)), "condition": strings.Repeat("같은 경로 ", 55) + string(rune('가'+n)), "impact": "항목마다 다른 결과"})
	}
	jobs := comparisonJobs(inputs, minPromptBytes)
	if len(jobs) != 2 || len(jobs[0].shares) < 2 || len(jobs[0].shares) != len(jobs[1].shares) {
		t.Fatal("both readers require the same bounded assignments")
	}
	offset := 0
	for i, part := range jobs[0].shares {
		keys := shareIDs(part)
		ids := shareIDs(jobs[1].shares[i])
		slices.Reverse(ids)
		if !slices.Equal(keys, ids) || len(keys) > 100 || len(keys) < 2 {
			t.Fatal("assignment changed")
		}
		for _, entry := range part[comparisonClaims] {
			if entry.Str("condition") != inputs[offset].Str("condition") {
				t.Error("lost distinguishing suffix")
			}
			offset++
		}
	}
	if offset != len(inputs) {
		t.Fatal("lost a batch")
	}
}

func TestUnsignedMatchRequiresSeparateBatchesAndConfirmedEvidence(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := editorialCases(r, 3)
	share := func(number int, ids ...string) stagedoc.Conversation {
		return stagedoc.Conversation{Number: number, Share: ids, Role: "verdict", Finish: &stagedoc.Finish{Status: "done"}}
	}
	out := outcome{lists: a.before.Stages["recheck"].Lists, talks: []stagedoc.Conversation{share(1, "case-0", "case-1", "case-2")}}
	if len(a.comparisonRows(out)) != 0 {
		t.Error("unnecessary second judgment")
	}
	out.talks = []stagedoc.Conversation{share(1, "case-0", "case-1"), share(2, "case-2")}
	if len(a.comparisonRows(out)) != 3 {
		t.Error("overlapping batches were missed")
	}
	out.lists[listVerdicts][2]["verdict"] = "unconfirmed"
	if len(a.comparisonRows(out)) > 0 {
		t.Error("pending claim grouped")
	}
}

func TestTrialReadersSeeTheSuggestionOnlyAfterReproduction(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := editorialCases(r, 3)
	issues := a.before.Stages["code_review"].Lists
	issues[listProblems][0]["result_item"] = guide.ItemImprovement
	a.before.Stages["app"] = &guide.StageResult{Lists: map[string][]guide.Entry{listProblems: issues[listProblems][2:]}}
	issues[listProblems] = issues[listProblems][:2]
	verdicts := a.before.Stages["recheck"].Lists[listVerdicts]
	pair := func(left, right string) []stagedoc.Conversation {
		return []stagedoc.Conversation{{Role: "verdict", Share: []string{left, right}, Finish: &stagedoc.Finish{Status: guide.StatusDone},
			Causes: []stagedoc.Cause{
				{ProblemID: left, Location: "app/main.py:4", Signature: left},
				{ProblemID: right, Location: "app/main.py:4", Signature: left},
			}}}
	}
	a.initial = &assessment{first: outcome{talks: pair("case-0", "case-1")}, original: map[string]bool{"case-0": true, "case-1": true}}
	late := outcome{talks: pair("case-1", "case-2")}
	for _, state := range []string{guide.VerdictByCode, guide.VerdictReproduced} {
		verdicts[1]["verdict"], verdicts[2]["verdict"] = state, state
		claims := a.reviewedClaims(verdicts)
		rows := a.trialComparisons(nil, claims, late)
		want := []string{"case-1", "case-2"}
		if state == guide.VerdictReproduced {
			want = []string{"case-0", "case-1", "case-2"}
		}
		var ids []string
		for _, row := range rows {
			ids = append(ids, row.Str("id"))
			if row.Str("verdict") != "" || row.Str("result_item") != "" {
				t.Error("verdict or category leaked to a comparison reader")
			}
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("%s: compared %v, want %v", state, ids, want)
		}
	}
	claims := a.reviewedClaims(verdicts)
	room := a.limits.PromptBytes
	issues[listProblems][0]["title"] = strings.Repeat("a", room)
	rows := a.trialComparisons(nil, claims, late)
	if len(rows) != 2 || rows[0].Str("id") != "case-1" || rows[1].Str("id") != "case-2" || len(comparisonJobs(rows, room)) != 2 {
		t.Fatal("oversized suggestion displaced the original comparison")
	}
}

func TestTrialComparisonsRevisitOnlyIntactCodeDecisions(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, nil)
	r.peer()
	a := editorialCases(r, 5)
	problems := a.before.Stages["code_review"].Lists[listProblems]
	decisions := a.before.Stages["recheck"].Lists[listVerdicts]
	for i := 3; i < 5; i++ {
		problems[i]["locations"] = []any{"app/main.py:8"}
		decisions[i]["locations"] = []any{"app/main.py:8"}
	}
	ids := []string{"case-0", "case-1", "case-2"}
	a.initial = &assessment{original: map[string]bool{}, first: outcome{lists: map[string][]guide.Entry{listVerdicts: decisions[:4]}}}
	for i := range 5 {
		a.initial.original[problems[i].Str("id")] = true
	}
	for _, role := range []string{stagedoc.ByEffect, stagedoc.ByRemedy} {
		a.initial.first.talks = append(a.initial.first.talks, stagedoc.Conversation{Role: role, Share: ids, Finish: &stagedoc.Finish{Status: "done"}, Equivalence: &stagedoc.Equivalence{Groups: [][]string{ids}}})
	}
	after := slices.Clone(decisions)
	after[2] = guide.Entry{"problem_id": "case-2", "verdict": guide.VerdictUnconfirmed}
	post := outcome{lists: map[string][]guide.Entry{listVerdicts: after}}
	check := func(want ...string) {
		t.Helper()
		claims := a.reviewedClaims(after)
		first := stagedoc.CodeRepresentatives(a.initial.first.talks, claims, nil)
		rows := a.trialComparisons(first, claims, post)
		var got []string
		for _, row := range rows {
			got = append(got, row.Str("id"))
			if row.Str("verdict") != "" || row.Str("reason") != "" {
				t.Fatal("disclosed an earlier judgment")
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if len(want) > 0 {
			jobs := comparisonJobs(rows, a.limits.PromptBytes)
			if len(jobs) != 2 || len(jobs[0].shares) != 1 || len(jobs[1].shares) != 1 {
				t.Fatal("expected one assignment per reader")
			}
			back := shareIDs(jobs[1].shares[0])
			slices.Reverse(back)
			if !slices.Equal(back, want) {
				t.Fatal("readers saw different groups")
			}
		}
	}
	check("case-0", "case-1")
	after[2] = decisions[2]
	check()
	after[2] = guide.Entry{"problem_id": "case-2", "verdict": guide.VerdictUnconfirmed}
	delete(a.initial.original, "case-4")
	check("case-0", "case-1", "case-3", "case-4")
	problems[0]["title"] = strings.Repeat("x", a.limits.PromptBytes)
	check("case-3", "case-4")
}
