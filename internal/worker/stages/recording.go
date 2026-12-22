package stages

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// The recording tools' names.
const (
	toolRecord  = "record"
	toolRecords = "records"
	toolFinish  = "finish"
)

// Codes of recording calls that were not carried out.
const (
	refuseEntry     = "invalid_entry"
	refuseFinish    = "not_finished"
	refuseStore     = "record_not_stored"
	refuseFinished  = "conversation_finished"
	refuseOutput    = "output_limit"
	refuseArguments = "invalid_arguments"
)

// finishRefusals is how often a finish that leaves something open is sent
// back: a model that forgot goes on, one that insists is taken at its word
// and the platform decides the status.
const finishRefusals = 2

// pen is the recording set of one conversation: what it records goes into
// the stage's book, and finish is its last word.
type pen struct {
	stage *guide.Stage
	hand  *guide.Hand
	// open lists what the records still leave open for this conversation.
	open func() []guide.Gap
	// mask hides secret values in what finish says; the book masks entries.
	mask func(string) string

	mu       sync.Mutex
	said     *guide.Proposal
	sentBack int
	done     chan struct{}
}

func newPen(stage *guide.Stage, hand *guide.Hand, open func() []guide.Gap, mask func(string) string) *pen {
	return &pen{stage: stage, hand: hand, open: open, mask: mask, done: make(chan struct{})}
}

// finished is what the conversation said when it ended the stage, or nil.
func (p *pen) finished() *guide.Proposal {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.said
}

func (p *pen) Definitions() []stagetools.Definition {
	list := map[string]any{"type": "string", "enum": p.stage.Lists, "description": "The list's name."}
	text := func(s string) map[string]any { return map[string]any{"type": "string", "description": s} }
	schema := func(required []string, props map[string]any) json.RawMessage {
		b, err := json.Marshal(map[string]any{"type": "object", "properties": props, "required": required})
		if err != nil {
			panic(err)
		}
		return b
	}
	return []stagetools.Definition{
		{Name: toolRecord, Description: "Record one entry of one list. The same name again replaces the entry.", InputSchema: schema([]string{"list", "entry"}, map[string]any{
			"list":  list,
			"entry": map[string]any{"type": "object", "description": "The entry, in the form given for this stage."}})},
		{Name: toolRecords, Description: "Show what is recorded so far.", InputSchema: schema([]string{}, map[string]any{"list": list})},
		{Name: toolFinish, Description: "End this stage once everything is recorded.", InputSchema: schema([]string{"status"}, map[string]any{
			"status":  map[string]any{"type": "string", "enum": []string{guide.StatusDone, guide.StatusPartial, guide.StatusNotDone, guide.StatusNotApplicable}, "description": "How the stage ended."},
			"reason":  text("Why it is not done. Needed unless status is done."),
			"unblock": text("What the user has to do so that it can be done. Needed for not_done."),
		})},
	}
}

func (p *pen) Call(_ context.Context, name string, args json.RawMessage) stagetools.Result {
	switch name {
	case toolRecord:
		return p.record(args)
	case toolRecords:
		var in struct {
			List string `json:"list"`
		}
		if json.Unmarshal(orEmpty(args), &in) != nil {
			return refusedText(refuseArguments, "list는 글이다")
		}
		b, faults := p.hand.Records(in.List)
		if faults != nil {
			return faultText(faults)
		}
		return stagetools.Result{Text: string(b)}
	case toolFinish:
		return p.finish(args)
	}
	return stagetools.Refused(stagetools.RefuseUnknownTool, name)
}

func orEmpty(args json.RawMessage) json.RawMessage {
	if len(args) == 0 {
		return json.RawMessage(`{}`)
	}
	return args
}

func (p *pen) record(args json.RawMessage) stagetools.Result {
	var in struct {
		List  string          `json:"list"`
		Entry json.RawMessage `json:"entry"`
	}
	if json.Unmarshal(orEmpty(args), &in) != nil || in.List == "" || len(in.Entry) == 0 {
		return refusedText(refuseArguments, "list에 목록 이름, entry에 JSON 객체 하나를 준다")
	}
	out, faults, err := p.hand.Record(in.List, in.Entry)
	text := ""
	switch {
	case err != nil:
		return refusedText(refuseStore, "플랫폼이 기록을 저장하지 못했다. 한 번 더 기록한다")
	case faults != nil:
		return faultText(faults)
	case out.Dropped:
		text = fmt.Sprintf("뺐다. %s에는 이제 %d건이 있다.", in.List, out.Count)
	case out.Replaced:
		text = fmt.Sprintf("바꿔 기록했다. %s %d건.", in.List, out.Count)
	default:
		text = fmt.Sprintf("기록했다. %s %d건.", in.List, out.Count)
	}
	if out.Own {
		text += " 이름, 종류, 확인 방법은 사람이 적은 그대로 두고 위치만 바꿨다."
	}
	if out.Masked {
		text += " 비밀 값으로 보이는 글자는 가렸다."
	}
	return stagetools.Result{Text: text}
}

func (p *pen) finish(args json.RawMessage) stagetools.Result {
	var in guide.Proposal
	if json.Unmarshal(orEmpty(args), &in) != nil {
		return refusedText(refuseArguments, "status, reason, unblock은 글이다")
	}
	in.Status, in.Reason, in.Unblock = strings.TrimSpace(in.Status), p.sentence(in.Reason), p.sentence(in.Unblock)
	switch {
	case !guide.ValidStatus(in.Status):
		return refusedText(refuseFinish, "status는 done, partial, not_done, not_applicable 가운데 하나다")
	case in.Status != guide.StatusDone && in.Reason == "":
		return refusedText(refuseFinish, "reason에 막은 것의 이름과 못 한 일을 적는다")
	case in.Status == guide.StatusNotDone && in.Unblock == "":
		return refusedText(refuseFinish, "unblock에 사용자가 할 일을 적는다")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.said != nil {
		return stagetools.Result{Text: "이미 끝냈다. 더 할 일이 없다."}
	}
	if in.Status == guide.StatusDone && p.sentBack < finishRefusals {
		if gaps := p.open(); len(gaps) > 0 {
			p.sentBack++
			lines := []string{"done으로 끝내기에는 남은 것이 있다."}
			for _, g := range gaps {
				lines = append(lines, "- "+g.String())
			}
			lines = append(lines, "마저 하고 기록한 다음 다시 끝낸다. 할 수 없으면 partial과 이유로 끝낸다.")
			return refusedText(refuseFinish, strings.Join(lines, "\n"))
		}
	}
	p.said = &in
	close(p.done)
	return stagetools.Result{Text: "단계를 끝냈다. 더 할 일이 없다."}
}

// sentence is a text of a finish: trimmed, with secret values masked.
func (p *pen) sentence(s string) string {
	return p.mask(strings.ToValidUTF8(strings.TrimSpace(s), "\uFFFD"))
}

// refusedText is a refusal whose explanation the model reads as it stands.
func refusedText(code, text string) stagetools.Result {
	r := stagetools.Refused(code, "")
	r.Text += "\n" + text
	return r
}

func faultText(faults []guide.Fault) stagetools.Result {
	lines := []string{"기록하지 않았다. 다음을 고쳐 다시 기록한다."}
	for _, f := range faults {
		lines = append(lines, "- "+f.String())
	}
	return refusedText(refuseEntry, strings.Join(lines, "\n"))
}

// meter bounds one conversation: how much its tools hand out, and how long
// it has left. The recording tools go on answering when the rest is used up.
type meter struct {
	limit    int64
	deadline time.Time
	over     func() bool
	now      func() time.Time

	mu     sync.Mutex
	served int64
	// readBack is what the recording tools answered.
	readBack int64
	warned   int
}

// extend moves the time limit back, for time the conversation did not have.
func (m *meter) extend(to time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deadline, m.warned = to, 0
}

// reread counts what the recording tools answer. Only a long answer, the
// records read back, is refused past the limit.
func (m *meter) reread(n int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.readBack+n > recordsBytes && n > 4<<10 {
		return false
	}
	m.readBack += n
	return true
}

// timeNotes are the moments, before the time limit, a tool result says so.
var timeNotes = []time.Duration{10 * time.Minute, 3 * time.Minute}

// take counts n bytes, or reports that they are too many.
func (m *meter) take(n int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.served+n > m.limit {
		return false
	}
	m.served += n
	return true
}

func (m *meter) used() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.served >= m.limit
}

// note is the time left, said once at each of timeNotes.
func (m *meter) note() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	left := m.deadline.Sub(m.now())
	due := m.warned
	for due < len(timeNotes) && left <= timeNotes[due] {
		due++
	}
	if due == m.warned {
		return ""
	}
	m.warned = due
	return fmt.Sprintf("\n\n(남은 시간 %d분. 중요한 것부터 기록하고 시간 안에 finish로 끝낸다.)", max(int(left.Minutes()), 1))
}

// metered puts a set under a conversation's meter.
type metered struct {
	stagetools.Toolset
	meter *meter
	// recording tools are not stopped by the output limit.
	recording bool
}

func (s metered) Call(ctx context.Context, name string, args json.RawMessage) stagetools.Result {
	if !s.recording {
		switch {
		case s.meter.over():
			return refusedText(refuseFinished, "이미 단계를 끝냈다. 더 할 일이 없다.")
		case s.meter.used():
			return outputUsed()
		}
	}
	r := s.Toolset.Call(ctx, name, args)
	r.Text += s.meter.note()
	size := int64(len(r.Text))
	for _, i := range r.Images {
		size += int64(len(i.Data))*4/3 + 4
	}
	if s.recording {
		if !s.meter.reread(size) {
			return outputUsed()
		}
		return r
	}
	if !s.meter.take(size) {
		// The picture is the large part, and it is saved all the same.
		if len(r.Images) > 0 && s.meter.take(int64(len(r.Text))) {
			r.Images = nil
			r.Text += "\n\n(이 대화가 받을 수 있는 양을 넘어 그림은 보여 주지 않는다. 화면은 저장했다.)"
			return r
		}
		return outputUsed()
	}
	return r
}

func outputUsed() stagetools.Result {
	return refusedText(refuseOutput, "이 대화가 받을 수 있는 양을 다 썼다. 확인한 것을 기록하고 finish로 끝낸다.")
}

// refusedCalls counts the refused calls of each tool.
func refusedCalls(calls []stagetools.CallRecord, tool string) int {
	return len(slices.DeleteFunc(slices.Clone(calls), func(c stagetools.CallRecord) bool { return c.Tool != tool || c.Refusal == "" }))
}
