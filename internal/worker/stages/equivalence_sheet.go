package stages

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

const comparisonClaims = "recheck.matches"

type equivalenceSheet struct {
	mu       sync.Mutex
	ids      []string
	groups   *stagedoc.Equivalence
	response string
}

func (e *equivalenceSheet) definitions() []stagetools.Definition {
	member := map[string]any{"type": "integer", "minimum": 1, "maximum": len(e.ids)}
	group := map[string]any{"type": "array", "items": member, "minItems": 2, "uniqueItems": true}
	return annotationTools([]string{"groups"}, "Record all matching groups once using the row numbers in this assignment.", map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"sets"},
		"properties": map[string]any{"sets": map[string]any{"type": "array", "items": group}},
	})
}

func (e *equivalenceSheet) submit(name string, args json.RawMessage) stagetools.Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	if name == toolRecords {
		if e.response == "" {
			return stagetools.Result{Text: "기록 전"}
		}
		return stagetools.Result{Text: e.response}
	}
	if e.groups != nil {
		return refusedText(refuseEntry, "이미 비교 결과를 저장했다. codeye_finish로 끝낸다.")
	}
	var in struct {
		List  string `json:"list"`
		Entry struct {
			Sets [][]int `json:"sets"`
		} `json:"entry"`
	}
	if name != toolRecord || domain.DecodeStrict(args, &in) != nil || in.List != "groups" || in.Entry.Sets == nil {
		return refusedText(refuseArguments, "list=groups와 entry의 sets 배열에 같은 항목의 번호 묶음만 적는다. 묶음이 없으면 빈 배열이다.")
	}
	out := stagedoc.Equivalence{Groups: [][]string{}}
	for _, g := range in.Entry.Sets {
		var ids []string
		for _, n := range g {
			if n < 1 || n > len(e.ids) {
				return refusedText(refuseEntry, "배정에 없는 번호다. 받은 번호만 쓴다.")
			}
			ids = append(ids, e.ids[n-1])
		}
		out.Groups = append(out.Groups, ids)
	}
	if !out.Valid(e.ids) {
		return refusedText(refuseEntry, "번호를 겹쳐 쓰지 않고 서로 같은 항목이 둘 이상인 묶음만 적는다.")
	}
	e.groups = &out
	e.response = jsonLine(in.Entry)
	return stagetools.Result{Text: "비교 결과를 저장했다. codeye_finish로 끝낸다."}
}

func (e *equivalenceSheet) gaps() []guide.Gap {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.groups != nil {
		return nil
	}
	return []guide.Gap{{What: "대조를 마친 묶음이나 빈 목록", Names: []string{"groups"}}}
}

func (e *equivalenceSheet) save(c *stagedoc.Conversation) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.groups != nil && c.Finish != nil && c.Finish.Status == guide.StatusDone && !c.Discarded && c.Ended == "" {
		c.Equivalence = e.groups
		c.Records = 1
	}
}

func comparisonLine(n int, row guide.Entry) string {
	return jsonLine([]any{n, row.Str("locations"), row.Str("title"), row.Str("condition"), row.Str("impact")})
}

func equivalencePrompt(in promptInput) (string, error) {
	parts := []string{in.pack.Roles["common"], in.stage.Text, in.pack.Roles["equivalence"], "사용할 도구 · " + strings.Join(in.tools, ", ")}
	for i, row := range in.share[comparisonClaims] {
		parts = append(parts, in.mask(comparisonLine(i+1, row)))
	}
	parts = append(parts, fmt.Sprintf("지금 단계는 \"%s\"이다. 대조만 맡는다. 이 대화의 시간은 %d분이다.", in.stage.Title, in.minutes))
	answer := strings.Join(parts, "\n")
	if in.limit > 0 && len(answer) > in.limit {
		return "", fmt.Errorf("comparison exceeds prompt limit")
	}
	return answer, nil
}
