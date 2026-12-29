package stages

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

const (
	detailAssignments = "report.details"
	leadSources       = "report.sources"
)

// A limited assignment can annotate a sealed record. It gets no
// execution, filesystem or verdict-writing tools.
type annotationSheet interface {
	definitions() []stagetools.Definition
	submit(string, json.RawMessage) stagetools.Result
	gaps() []guide.Gap
	save(*stagedoc.Conversation)
}

// Editors get the confirmed inputs of their assignment and no file or
// execution tools. The submission interface has no verdict or order field.
type editorialSheet struct {
	mu    sync.Mutex
	chief bool
	share guide.Share
	mask  func(string) string
	draft stagedoc.Editorial
}

func (e *editorialSheet) definitions() []stagetools.Definition {
	var lists []string
	if len(e.share[detailAssignments]) > 0 {
		lists = append(lists, "notes")
	}
	if e.chief {
		lists = append(lists, "lead")
	}
	return annotationTools(lists, "Write one assigned paragraph, in the exact format supplied. Correcting the same key replaces just that paragraph.", map[string]any{"type": "object"})
}

func annotationTools(lists []string, instruction string, entry map[string]any) []stagetools.Definition {
	schema := func(value map[string]any, required ...string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"type": "object", "properties": value, "required": append([]string{}, required...), "additionalProperties": false})
		return raw
	}
	return []stagetools.Definition{
		{Name: toolRecord, Description: instruction, InputSchema: schema(map[string]any{
			"list": map[string]any{"type": "string", "enum": lists}, "entry": entry,
		}, "list", "entry")},
		{Name: toolRecords, Description: "Read this session's annotations.", InputSchema: schema(map[string]any{})},
		{Name: toolFinish, Description: "Close this assignment.", InputSchema: schema(map[string]any{"status": map[string]any{"type": "string", "enum": []string{"done", "partial", "not_done"}}, "reason": map[string]any{"type": "string"}, "unblock": map[string]any{"type": "string"}}, "status")},
	}
}

func (e *editorialSheet) invalid(what string) stagetools.Result {
	return refusedText(refuseEntry, what+" 이 문단만 다시 쓴다. 숫자·판정·등급과 코드 인용은 양식에서 넣는다. 확인한 내용만 짧게 적는다.")
}
func (e *editorialSheet) submit(name string, args json.RawMessage) stagetools.Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	if name == toolRecords {
		return stagetools.Result{Text: jsonLine(e.draft)}
	}
	var in struct {
		List  string          `json:"list"`
		Entry json.RawMessage `json:"entry"`
	}
	if name != toolRecord || domain.DecodeStrict(args, &in) != nil || len(in.Entry) == 0 {
		return refusedText(refuseArguments, "list와 entry를 보낸다")
	}
	switch in.List {
	case "lead":
		var h stagedoc.Lead
		if !e.chief || domain.DecodeStrict(in.Entry, &h) != nil || !h.Valid() || !e.safe(h.Heading, h.Body) {
			return e.invalid("전체 소견 양식과 문장을 확인한다.")
		}
		wanted := shareIDs(e.share)
		if !slices.Equal(h.Subjects, wanted) {
			return e.invalid("subjects에 배정된 문제 id를 이 순서대로 전부 적는다. " + jsonLine(wanted))
		}
		e.draft.Lead = &h
	case "notes":
		if len(e.share[detailAssignments]) == 0 {
			return refusedText(refuseEntry, "상세 원고는 이미 작성됐다. 이 대화에는 lead 한 개만 배정됐다. lead를 기록했다면 바로 codeye_finish로 끝낸다.")
		}
		var n stagedoc.Note
		if domain.DecodeStrict(in.Entry, &n) != nil || !n.Valid() || !e.safe(n.Topic, n.Heading, n.Impact, n.Cause, n.Action, n.Verify) {
			return e.invalid("상세 설명의 필수 문장과 자료 형식을 확인한다.")
		}
		assigned := slices.ContainsFunc(e.share[detailAssignments], func(item guide.Entry) bool { return item.Str("id") == n.ProblemID && item.Str("source") == n.Source })
		if !assigned {
			return e.invalid("report.details에서 받은 problem_id와 그 문제의 source를 그대로 적는다.")
		}
		i := slices.IndexFunc(e.draft.Notes, func(v stagedoc.Note) bool { return v.ProblemID == n.ProblemID })
		if i < 0 {
			e.draft.Notes = append(e.draft.Notes, n)
		} else {
			e.draft.Notes[i] = n
		}
	default:
		return e.invalid("배정된 목록만 작성한다.")
	}
	return stagetools.Result{Text: "기록했다."}
}

func (e *editorialSheet) safe(lines ...string) bool {
	for _, s := range lines {
		if e.mask(s) != s {
			return false
		}
	}
	return true
}

func (e *editorialSheet) gaps() []guide.Gap {
	e.mu.Lock()
	defer e.mu.Unlock()
	var missing []string
	if e.chief && e.draft.Lead == nil {
		missing = append(missing, "lead")
	}
	for _, q := range e.share[detailAssignments] {
		id := q.Str("id")
		if !slices.ContainsFunc(e.draft.Notes, func(n stagedoc.Note) bool { return n.ProblemID == id }) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return []guide.Gap{{What: "원고가 필요한 항목", Names: missing}}
}

func (e *editorialSheet) save(c *stagedoc.Conversation) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c.Discarded || c.Finish == nil || c.Finish.Status != guide.StatusDone && c.Finish.Status != guide.StatusPartial {
		return
	}
	if e.draft.Lead == nil && len(e.draft.Notes) == 0 {
		return
	}
	c.Editorial = &e.draft
	c.Records = len(e.draft.Notes)
	if e.draft.Lead != nil {
		c.Records++
	}
}

func editorialPrompt(in promptInput) string {
	parts := []string{in.pack.Roles["common"], in.stage.Text, in.pack.Roles["writing"], "사용할 도구 · " + strings.Join(in.tools, ", ")}
	if len(in.share[detailAssignments]) > 0 {
		parts = append(parts, in.pack.Roles["paragraph"], "# 맡은 상세 원고 report.details\n"+in.mask(entriesText(in.share[detailAssignments])))
	}
	if len(in.share[detailAssignments]) == 0 {
		parts = append(parts, "# 이 대화에서 제출할 문단은 lead 한 개뿐이다. 자료를 읽고 전체 소견을 한 번 기록한 뒤 바로 codeye_finish로 마친다.")
	}
	if len(in.share[leadSources]) > 0 {
		parts = append(parts, "# 전체 소견에 연결할 다른 자료 report.sources\n"+in.mask(entriesText(in.share[leadSources])))
	}
	if basis := factsText(in.facts, max(in.limit/3, minFactBytes)); basis != "" {
		parts = append(parts, "# 전달받은 기록\n"+in.mask(basis))
	}
	ids := shareIDs(in.share)
	if ids == nil {
		ids = []string{}
	}
	parts = append(parts, "# 이 대화의 몫\n이 대화는 다음만 맡는다: "+strings.Join(ids, ", ")+"\n연결할 문제 목록 · "+jsonLine(ids),
		fmt.Sprintf("지금 단계는 \"%s\"이다. 이 단계의 일만 하고, 기록한 다음 codeye_finish로 끝내라. 이 대화의 시간은 %d분이다.", in.stage.Title, in.minutes))
	return strings.Join(parts, "\n\n")
}
