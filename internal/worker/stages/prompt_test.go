package stages

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

// TC-1711: a prompt holds the guide and the form whole within its limit. The
// tool results and the earlier lists give way from their ends, each with how
// much of it is shown.
func TestPromptKeepsToItsLimit(t *testing.T) {
	p := testGuide(t)
	st := p.Stage("conformance")
	before := &guide.Result{Project: guide.Project{Name: "shop", Revision: "unknown"}, Stages: map[string]*guide.StageResult{}}
	for _, id := range []string{"environment", "documents", "structure", "checklist"} {
		before.Stages[id] = p.NewStageResult(id)
		before.Stages[id].Status = "done"
	}
	before.Stages["environment"].Status, before.Stages["environment"].Reason, before.Stages["environment"].Unblock = "not_done", "이유 하나", "푸는 법 하나"
	for i := range 900 {
		before.Stages["checklist"].Lists["items"] = append(before.Stages["checklist"].Lists["items"], guide.Entry{"id": fmt.Sprintf("item-%03d", i), "name": strings.Repeat("이름", 40)})
	}
	var lines []string
	for i := range 3000 {
		lines = append(lines, fmt.Sprintf("line-%04d %s", i, strings.Repeat("x", 60)))
	}
	f := facts{Sections: []section{{"긴 결과", lines}, {"짧은 결과", []string{"하나뿐인 줄"}}}}
	share := guide.Share{"documents.promises": {{"id": "p-one", "text": "맡은 약속"}, {"id": "p-two", "text": "맡은 약속"}}}
	in := promptInput{pack: p, stage: st, before: before, facts: f, share: share, earlier: map[string][]guide.Entry{"problems": {{"id": "doc-found-before"}}, "checks": {}}, tools: []string{"codeye_read_file", "codeye_record"},
		lacking: "\n명령 도구가 없다: 허가가 없다", restored: []string{"app/main.py"}, minutes: 30, limit: 128 << 10, mask: func(s string) string { return strings.ReplaceAll(s, "line-0001", "[REDACTED]") }}
	text, err := prompt(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(text) > in.limit+4<<10 {
		t.Errorf("%d bytes for a limit of %d", len(text), in.limit)
	}
	for _, want := range []string{p.Common, st.Text, string(p.Form(st.ID)), "codeye_read_file, codeye_record\n명령 도구가 없다", "하나뿐인 줄", "line-0000", "[REDACTED]", "3000줄 가운데 앞 ",
		`"reason":"이유 하나"`, `"unblock":"푸는 법 하나"`, "item-000", "checklist.items은 900개 가운데 앞 ", "이 대화는 다음만 맡는다: p-one, p-two\n", "맡은 약속", "`problems`: [{\"id\":\"doc-found-before\"}]", "되돌려 놓았다", "app/main.py", "이 대화의 시간은 30분이다"} {
		if !strings.Contains(text, want) {
			t.Errorf("the prompt has no %.60q", want)
		}
	}
	if strings.Contains(text, "line-0001") || strings.Contains(text, "line-2999") || strings.Contains(text, "item-899") {
		t.Error("what was cut or masked is there")
	}

	in.facts, in.share, in.earlier, in.lacking, in.restored, in.limit = facts{}, nil, nil, "", nil, 0
	before.Stages["checklist"].Lists["items"] = before.Stages["checklist"].Lists["items"][:2]
	if text, err = prompt(in); err != nil {
		t.Fatal(err)
	}
	for _, not := range []string{"도구로 먼저 얻은 결과", "이 대화의 몫\n", "# 이 단계의 앞 대화", "되돌려", "길이 때문에", "명령 도구가 없다"} {
		if strings.Contains(text, not) {
			t.Errorf("the prompt speaks of %q", not)
		}
	}
}

// TC-1757: a later conversation of a stage is told what the earlier ones
// recorded. The oldest entries go when that is too long; problems never do.
func TestEarlierConversationsAreHandedOver(t *testing.T) {
	lists := map[string][]guide.Entry{"suites": {{"command_id": "C1"}}, "problems": {{"id": "test-one"}, {"id": "test-two"}}, "none": {}}
	for i := range 200 {
		lists["checks"] = append(lists["checks"], guide.Entry{"checklist_id": fmt.Sprintf("item-%03d", i), "note": strings.Repeat("본 것", 20)})
	}
	text := earlierText(lists, 8<<10)
	for _, want := range []string{"`suites`: [{\"command_id\":\"C1\"}]", "test-one", "test-two", "item-199", "길이 때문에 200개 가운데 뒤 "} {
		if !strings.Contains(text, want) {
			t.Errorf("nothing of %q", want)
		}
	}
	if len(text) > 9<<10 || strings.Contains(text, "item-000") || strings.Contains(text, "`none`") {
		t.Errorf("%d bytes: %.300s", len(text), text)
	}
	if len(lists["checks"]) != 200 {
		t.Error("the records themselves were cut")
	}
	if got := earlierText(map[string][]guide.Entry{"checks": {}}, 8<<10); got != "" {
		t.Errorf("nothing recorded gives %q", got)
	}
}
