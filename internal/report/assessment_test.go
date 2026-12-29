package report

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// The new example describes an invented circulation desk. It is built
// from the same stage and command records used in the contract tests.
func assessmentRun(t *testing.T) *stagesRun {
	t.Helper()
	s := newStagesRun(t)
	s.peer, s.judgment = true, true
	s.rows, s.findings, s.lines, s.exclude, s.tests = nil, nil, nil, nil, nil
	s.why = map[string]string{}
	for _, st := range fixtureStages {
		s.parts[st.id] = map[string]any{"status": "done"}
	}
	item := func(id, name, how, at string) any {
		return map[string]any{"id": id, "kind": "feature", "name": name, "how_to_check": how, "location": at}
	}
	s.set("environment", "components", []any{map[string]any{"id": "desk", "path": "app", "kind": "library", "role": "도서 등록과 대출 이력을 관리합니다."}})
	s.set("environment", "languages", []any{map[string]any{"name": "Python", "version": "3.12", "location": "app/loans.py:1"}})
	s.set("documents", "files", []any{map[string]any{"path": "README.md", "result": "read", "note": "대출 규칙과 기간 연장을 읽었습니다."}})
	s.set("documents", "promises", []any{map[string]any{"id": "keep-limit", "location": "README.md:8", "kind": "feature", "text": "동시에 대출할 수 있는 책은 다섯 권입니다."}})
	s.set("checklist", "items", []any{item("borrow", "도서 대출", "한도에 다다른 회원의 추가 대출을 확인합니다.", "app/loans.py:39"), item("extend", "대출 기간 연장", "이미 반납한 책의 연장을 확인합니다.", "app/loans.py:56"), item("sync", "분관 기록 동기화", "분관에서 등록한 내역을 조회합니다.", "app/sync.py:22")})
	ps := []any{}
	vs := []any{}
	checks := []any{}
	paragraphs := []stagedoc.Note{
		{ProblemID: "loan-limit", Source: "app/loans.py:39", Topic: "도서 대출", Heading: "한도를 채운 회원도 책을 더 빌릴 수 있습니다", Impact: "다른 회원이 기다리는 책을 빌리지 못할 수 있습니다.", Cause: "이미 대출한 수량이 한도보다 클 때만 중단합니다. 한도와 같을 때는 다음 대출을 저장합니다.", Action: "새로 빌릴 책까지 합산한 뒤 한도를 넘으면 저장을 중단하세요.", Verify: "한도 직전의 대출은 받아들이고 한도를 채운 뒤의 신청은 거절하는지 확인하세요."},
		{ProblemID: "extend-closed", Source: "app/loans.py:56", Topic: "기간 연장", Heading: "반납한 책의 대출 기한이 다시 바뀝니다", Impact: "회원과 사서가 보는 반납 이력이 달라질 수 있습니다.", Cause: "기간을 저장하는 시점에 반납 여부를 다시 읽지 않습니다.", Action: "대출 상태를 저장 직전에 확인하고 반납한 책의 이력은 유지하세요.", Verify: "연장 화면을 연 다음 책을 반납하고 이전 화면에서 연장을 시도해 보세요."},
	}
	for i, row := range [][]string{
		{"loan-limit", "borrow", "app/loans.py:39", "한도 초과 대출", "이미 5권을 빌린 회원이 대출을 요청합니다.", "더 빌릴 수 없는 책까지 대출됩니다.", "추가할 권수를 포함해 한도를 대조합니다.", "critical", "reproduced", "더 빌릴 수 없습니다."},
		{"extend-closed", "extend", "app/loans.py:56", "반납 뒤 기간 연장", "연장 화면을 연 뒤 책을 반납합니다.", "이전 대출의 기한이 변경됩니다.", "현재 상태를 읽은 뒤 연장합니다.", "high", "confirmed_by_code", "반납한 기록은 바뀌지 않습니다."},
		{"branch-delay", "sync", "app/sync.py:22", "분관의 대출 내역이 늦게 표시될 가능성", "분관에서 등록한 직후 본관에서 조회합니다.", "다른 회원의 대출 내역을 놓칠 수 있습니다.", "분관의 반영 시각을 대조합니다.", "high", "unconfirmed", "분관 연결이 없어 최신 상태를 확인하지 못했습니다."},
	} {
		p := map[string]any{"id": row[0], "checklist_id": row[1], "locations": []any{row[2]}, "title": row[3], "condition": row[4], "impact": row[5], "fix": row[6], "severity": row[7], "result_item": "error", "occurs": "usual"}
		v := map[string]any{"problem_id": row[0], "locations": []any{row[2]}, "verdict": row[8], "occurs": "usual", "reason": row[9]}
		if i < 2 {
			v["broken_promise"] = row[9]
			if i == 0 {
				v["reason"] = "이미 한도만큼 대출한 회원의 신청을 받아들여 대출 권수가 늘었습니다."
			} else {
				v["reason"] = "기간을 갱신할 때 반납 여부를 다시 확인하지 않습니다."
			}
			v["user_harm"] = row[5]
		}
		if i == 0 {
			v["evidence"] = []any{"C2", "C3"}
		}
		ps = append(ps, p)
		vs = append(vs, v)
		checks = append(checks, map[string]any{"checklist_id": row[1], "focus": "errors", "files": []any{strings.Split(row[2], ":")[0]}, "result": "problem", "note": row[4], "problem_ids": []any{row[0]}})
	}
	s.set("code_review", "problems", ps)
	s.set("code_review", "checks", checks)
	s.set("conformance", "checks", []any{map[string]any{"promise_id": "keep-limit", "result": "different", "locations": []any{"app/loans.py:39"}, "note": "한도를 채워도 대출됩니다.", "problem_ids": []any{"loan-limit"}}})
	s.set("recheck", "verdicts", vs)
	s.set("test", "checks", []any{map[string]any{"checklist_id": "borrow", "origin": "new", "result": "fail", "evidence": []any{"C2", "C3"}, "test_path": "checks/limit.py", "note": "한도를 초과해도 승인됩니다.", "problem_ids": []any{"loan-limit"}}})
	s.set("build", "steps", []any{map[string]any{"command_id": "C1", "result": "pass", "action": "필요한 파일을 불러옵니다."}})
	s.set("app", "status", "partial")
	s.set("app", "reason", "분관 연결이 없어 기록 동기화를 확인하지 못했습니다.")
	s.set("load", "status", "not_applicable")
	s.set("load", "reason", "독립적으로 실행하는 서버가 없습니다.")
	s.set("summary", "priorities", []any{map[string]any{"order": 1, "problem_id": "extend-closed", "reason": "다른 순서로 제안한 값은 반영하지 않습니다."}})
	zero := 0
	s.commands = []fixtureCommand{{ID: "C1", Stage: "build", Kind: "shell", Purpose: "시작 확인", Command: "python3 -c 'import app'", State: "exited", ExitCode: &zero, Output: 8}, {ID: "C2", Stage: "test", Kind: "shell", Command: "python3 checks/limit.py 4", Purpose: "남은 한도 확인", State: "exited", ExitCode: &zero, Output: 20}, {ID: "C3", Stage: "test", Kind: "shell", Command: "python3 checks/limit.py 5", Purpose: "한도에 도달한 뒤 대출", State: "exited", ExitCode: &zero, Output: 20}}
	s.amend = func(d *stagedoc.Document) {
		c := &d.Conversations[0]
		switch d.Stage {
		case "test":
			c.Role, c.WorkKey = "functional", "test.functional.1"
			c.Trials = []stagedoc.Trial{{ProblemID: "loan-limit", Condition: "이미 5권을 빌린 회원이 대출을 요청합니다.", Expected: "승인되지 않고 대출 5권 유지", Actual: "승인되어 6권으로 늘어남", Control: "대출 4권 상태에서 한 권 신청", ControlExpected: "승인되어 5권이 됨", ControlActual: "승인되어 5권이 됨", Normal: "C2", Experiment: "C3", PlannedAt: c.StartedAt}}
		case "code_review":
			c.Role, c.WorkKey = "trace", "code_review.trace.1"
			other := *c
			other.Role, other.WorkKey, other.Number = "counterexample", "code_review.counterexample.2", 2
			d.Conversations = append(d.Conversations, other)
			d.Reviews = []stagedoc.Review{{Subject: "borrow", Role: "trace", Result: "clear", Note: "한도에 여유가 있을 때 신청할 수 있습니다."}, {Subject: "borrow", Role: "counterexample", Result: "problem", Note: "한도를 이미 채운 경우에도 신청이 받아들여집니다.", Problems: []string{"loan-limit"}}}
		case "summary":
			c.Role, c.WorkKey = "editor", "summary.editor.1"
			c.Share = []string{"loan-limit", "extend-closed"}
			c.Finish = &stagedoc.Finish{Status: "done"}
			c.Editorial = &stagedoc.Editorial{Lead: &stagedoc.Lead{Heading: "대출 한도와 반납 뒤 기록을 확인해 주세요", Body: "한도를 채운 회원이 책을 더 빌릴 수 있습니다. 이미 반납한 책도 이전 화면에서 기한을 바꿀 수 있어 대출 기록이 달라질 수 있습니다. 분관에서 입력한 내역이 언제 반영되는지는 연결을 준비한 뒤 다시 확인해 주세요.", Subjects: slices.Clone(c.Share)}, Notes: paragraphs}
		}
	}
	return s
}

func TestAssessmentKeepsScopeOnEditingFailure(t *testing.T) {
	for _, mode := range []string{"missing", "partial", "wrong-anchor"} {
		t.Run(mode, func(t *testing.T) {
			s := assessmentRun(t)
			setup := s.amend
			s.amend = func(d *stagedoc.Document) {
				setup(d)
				if d.Stage != "summary" {
					return
				}
				c := &d.Conversations[0]
				switch mode {
				case "missing":
					c.Editorial = nil
				case "partial":
					c.Editorial.Notes = c.Editorial.Notes[:1]
				case "wrong-anchor":
					c.Editorial.Notes[1].Source = c.Editorial.Notes[0].Source
				}
			}
			r := s.build(t)
			x := r.Analysis.Assessment
			if err := ValidateStored(r); err != nil {
				t.Fatal(err)
			}
			if len(x.Cases) != 3 || len(x.Investigate) != 1 || len(x.Actions) != 2 || x.Cases[1].Text != nil || len(x.Cases[0].Trials) != 1 {
				t.Error("a missing paragraph changed the facts")
			}
			if mode == "missing" {
				if x.Editing != "fallback" || r.Analysis.Overview != "" || x.Cases[0].Text != nil {
					t.Error("invented lead")
				}
			} else if x.Editing != "partial" || x.Cases[0].Text == nil {
				t.Error("lost unrelated editorial work")
			}
		})
	}
}

func TestAssessmentRejectsBrokenReferences(t *testing.T) {
	b, err := Marshal(assessmentRun(t).build(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*Assessment){
		"incorrect form":         func(x *Assessment) { x.Revision.ReportVersion = "foreign" },
		"different guide":        func(x *Assessment) { x.Revision.GuideSHA256 = strings.Repeat("a", 64) },
		"reordered summary":      func(x *Assessment) { slices.Reverse(x.Actions) },
		"missing high impact":    func(x *Assessment) { x.Actions = x.Actions[1:] },
		"uncertainty hidden":     func(x *Assessment) { x.Investigate = x.Investigate[:0] },
		"wrong phase status":     func(x *Assessment) { x.Phases[0].Status = "partial" },
		"missing source":         func(x *Assessment) { x.Sources[0] = "other" },
		"duplicate detail":       func(x *Assessment) { x.Cases[1] = x.Cases[0] },
		"dangling reference":     func(x *Assessment) { x.Cases[0].Text.EvidenceID = x.Cases[1].Text.EvidenceID },
		"unsupported grade":      func(x *Assessment) { x.Cases[0].Text.Impact = "심각도 변경" },
		"unsupported numbers":    func(x *Assessment) { x.Heading = "해결된 문제 42건" },
		"partial counterexample": func(x *Assessment) { x.Cases[0].Dissent = x.Cases[0].Dissent[:1] },
		"changed observation":    func(x *Assessment) { x.Cases[0].Trials[0].ControlActual = "다른 결과" },
		"no test":                func(x *Assessment) { x.Cases[0].Trials = nil },
		"single command":         func(x *Assessment) { x.Cases[0].Trials[0].Normal = x.Cases[0].Trials[0].Experiment },
	} {
		t.Run(name, func(t *testing.T) {
			r, err := Unmarshal(b)
			if err != nil {
				t.Fatal(err)
			}
			edit(r.Analysis.Assessment)
			if err = ValidateStored(r); err == nil {
				t.Error("accepted inconsistent saved assessment")
			}
		})
	}
}

func TestPendingCheckUsesACompleteComparison(t *testing.T) {
	q := CaseTrial{Normal: "C2", Experiment: "C3", Expected: "원래 기대", Actual: "차이", ControlExpected: "정상", ControlActual: "다른 결과"}
	fixed := q
	fixed.ControlActual = fixed.ControlExpected
	matched := fixed
	matched.Actual = matched.Expected
	for _, tc := range []struct {
		name   string
		trials []CaseTrial
		want   string
	}{
		{"missing", nil, "usage"},
		{"plan", []CaseTrial{{Condition: "기간 변경"}}, "trial"},
		{"failed control", []CaseTrial{q}, "control"},
		{"expected result", []CaseTrial{q, matched}, "match"},
		{"retry", []CaseTrial{q, fixed}, "difference"},
		{"multiple observations", []CaseTrial{matched, fixed, q}, "difference"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := AssessmentCase{Trials: tc.trials}
			if key := followUpKey(row, true); key != tc.want {
				t.Errorf("%s, want %s", key, tc.want)
			}
			if key := followUpKey(row, false); key != "record" {
				t.Error("inferred a result from withheld text")
			}
		})
	}
	if followUpKey(AssessmentCase{Dissent: []CaseOpinion{{Result: "clear"}, {Result: "problem"}}}, true) != "dispute" {
		t.Error("unresolved difference")
	}
}

func TestPendingSummaryLeavesTheVerdictForTheDetail(t *testing.T) {
	r := assessmentRun(t).build(t)
	why := "첫 판단과 독립 검토에 남긴 긴 사유"
	pending := r.Analysis.Assessment.Investigate[0]
	for _, f := range r.Findings {
		if f.ID == pending {
			f.Problem.VerdictReason = why
		}
	}
	for _, version := range []string{"46", BuilderVersion} {
		r.Builder.Version = version
		page := Project(r, true)
		h, err := RenderHTMLAt(page, "0", Korean, DetailFull)
		if err != nil {
			t.Fatal(err)
		}
		for format, text := range map[string]string{"markdown": strings.ReplaceAll(string(RenderMarkdownAt(page, "0", Korean, DetailFull)), "\\", ""), "html": parsePage(t, string(h)).textContent()} {
			_, body, ok := strings.Cut(text, "먼저 확인할 사항")
			first, detail, ok2 := strings.Cut(body, "분석 범위")
			if !ok || !ok2 || !strings.Contains(detail, why) {
				t.Fatalf("%s builder %s: missing report sections or full reason", format, version)
			}
			if strings.Contains(first, why) != (version == "46") || strings.Contains(first, Korean.Label("assessment.follow.usage")) != (version == BuilderVersion) {
				t.Errorf("%s builder %s: %s", format, version, first)
			}
		}
	}
}

func TestAssessmentExports(t *testing.T) {
	r := assessmentRun(t).build(t)
	x := r.Analysis.Assessment
	for _, detail := range []string{DetailFull, DetailSummary} {
		for _, code := range []bool{true, false} {
			p := Project(r, code)
			h, err := RenderHTMLAt(p, "0", Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			root := parsePage(t, string(h))
			for _, n := range root.all(func(n *pageNode) bool { return n.tag == "a" && strings.HasPrefix(n.attrs["href"], "#") }) {
				if id := n.attrs["href"][1:]; root.byID(id) == nil {
					t.Errorf("no unique target %q", id)
				}
			}
			for format, text := range map[string]string{"markdown": strings.ReplaceAll(string(RenderMarkdownAt(p, "0", Korean, detail)), "\\", ""), "html": root.textContent()} {
				for _, s := range []string{"요약 결과", "상세 결과", "먼저 확인할 사항", "우선 조치", "프로젝트 이해", "실행 QA", "보고서 작성"} {
					if !strings.Contains(text, s) {
						t.Errorf("%s %s: missing %s", format, detail, s)
					}
				}
				for _, s := range []string{x.Heading, x.Cases[0].Text.Verify, x.Cases[0].Trials[0].ControlActual, x.Cases[0].Dissent[1].Note} {
					if strings.Contains(text, s) != code {
						t.Errorf("%s %s code=%v: wrong inclusion of %q", format, detail, code, s)
					}
				}
			}
		}
	}
}

func TestAssessmentSummaryOnlyQuotesControlledEvidence(t *testing.T) {
	r := assessmentRun(t).build(t)
	c := &r.Analysis.Assessment.Cases[0]
	f := r.finding(t, c.FindingID)
	ok := c.Trials[0]
	mismatch := ok
	mismatch.ControlActual = "다른 정상 관측"
	uncited := ok
	uncited.Actual = "판정이 인용하지 않은 관측"
	uncited.Normal = "C999"
	for label, v := range map[string]CaseTrial{"control mismatch": mismatch, "not cited": uncited, "not run": {}} {
		if v.supportsReproduction(f, true) {
			t.Errorf("%s is not evidence", label)
		}
	}
	if !ok.supportsReproduction(f, true) {
		t.Fatal("missing controlled reproduction")
	}
	c.Trials = []CaseTrial{mismatch, uncited, ok}
	for _, detail := range []string{DetailSummary, DetailFull} {
		text := string(RenderMarkdownAt(r, "0", Korean, detail))
		for _, val := range []string{mismatch.ControlActual, uncited.Actual} {
			if strings.Contains(text, mdText(val)) != (detail == DetailFull) {
				t.Errorf("%s included the wrong trials", detail)
			}
		}
		if !strings.Contains(text, mdText(ok.ControlActual)) || !strings.Contains(text, mdText(ok.Actual)) {
			t.Fatalf("%s lost the cited pair", detail)
		}
	}
	redacted := string(RenderMarkdownAt(Project(r, false), "0", Korean, DetailSummary))
	if strings.Contains(redacted, mdText(ok.Actual)) || !strings.Contains(redacted, mdCode(ok.Normal)) || !strings.Contains(redacted, mdCode(ok.Experiment)) {
		t.Fatal("code-free command references or observations differ")
	}
}

func TestAssessmentSummaryPreservesFoldedQuestionsAndEvidence(t *testing.T) {
	s := assessmentRun(t)
	p := s.entry(t, "code_review", "problems", "id", "branch-delay")
	p["severity"], p["occurs"] = "medium", "rare"
	s.entry(t, "recheck", "verdicts", "problem_id", "branch-delay")["occurs"] = "rare"
	r := s.build(t)
	if x := r.Analysis.Results.Error; x.Folded != 1 || x.Unconfirmed != 0 || len(r.Analysis.Assessment.Investigate) != 0 {
		t.Fatalf("want an unresolved question only in the folded list: %+v", x)
	}
	if r.Summary.Areas.Gaps == 0 {
		t.Fatal("expected gaps alongside the stage records")
	}
	for _, code := range []bool{true, false} {
		projected := Project(r, code)
		original, err := json.Marshal(projected)
		if err != nil {
			t.Fatal(err)
		}
		for _, detail := range []string{DetailSummary, DetailFull} {
			md := string(RenderMarkdownAt(projected, "0", Korean, detail))
			html, err := RenderHTMLAt(projected, "0", Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			checkTableWidths(t, md)
			checkInPageLinks(t, html)
			root := parsePage(t, string(html))
			for _, c := range projected.Analysis.Assessment.Cases {
				if root.byID(c.FindingID) == nil {
					t.Errorf("%s code=%v: missing or repeated %s", detail, code, c.FindingID)
				}
			}
			for _, text := range []string{strings.ReplaceAll(md, "\\", ""), root.textContent()} {
				for _, want := range []string{"미확인 1건 포함", "확인이 더 필요한 항목 1건", tf(Korean, "assessment.gap_count", r.Summary.Areas.Gaps), Korean.Label("assessment.level.broken")} {
					if !strings.Contains(text, want) {
						t.Errorf("%s code=%v: missing %q", detail, code, want)
					}
				}
			}
			for _, id := range []string{SectionStages, SectionChecklist, SectionResults, SectionGaps} {
				want := detail == DetailFull || id == SectionResults || id == SectionGaps
				if (root.byID(id) != nil) != want {
					t.Errorf("%s: unexpected presence of %s", detail, id)
				}
			}
		}
		after, err := json.Marshal(projected)
		if err != nil || !bytes.Equal(original, after) {
			t.Fatal("rendering mutated the stored projection")
		}
	}
}

func TestAssessmentExample(t *testing.T) {
	r := assessmentRun(t).build(t)
	a := r.Analysis.Assessment
	if a == nil || a.Editing != "complete" || len(a.Phases) != 6 || len(a.Cases) != 3 || len(a.Cases[0].Dissent) != 2 || len(a.Cases[0].Trials) != 1 || !slices.Equal(a.Actions, []string{"problem_loan-limit", "problem_extend-closed"}) || !slices.Equal(a.Investigate, []string{"problem_branch-delay"}) {
		t.Fatalf("unexpected projection: %+v", a)
	}
	got, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	const path = "../../examples/report-assessment.json"
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
		if err = os.WriteFile(path, got, 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(want, got) {
		t.Fatal("refresh the assessment example", err)
	}
	if _, err = Unmarshal(got); err != nil {
		t.Fatal(err)
	}
	for _, code := range []bool{true, false} {
		x := Project(r, code)
		if err = ValidateStored(x); err != nil {
			t.Fatalf("projection %t: %v", code, err)
		}
		b, _ := json.Marshal(x)
		if bytes.Contains(b, []byte(a.Heading)) != code || bytes.Contains(b, []byte("승인되어 6권으로 늘어남")) != code {
			t.Fatalf("projection leaked or dropped editor/QA content, code %t", code)
		}
	}
}
