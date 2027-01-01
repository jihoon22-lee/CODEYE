package stages

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

const (
	// defaultPromptBytes bounds a conversation's first message.
	defaultPromptBytes = 160 << 10
	minPromptBytes     = 96 << 10
	maxPromptBytes     = 1 << 20
	// minFactBytes is what the tool results keep before the earlier stages'
	// lists are shortened.
	minFactBytes = 16 << 10
	// maxEarlierBytes bounds what a conversation is told of the ones before
	// it in the same stage.
	maxEarlierBytes = 48 << 10
)

// promptInput is what one conversation is told.
type promptInput struct {
	peer   bool
	review *refutation
	pack   *guide.Pack
	stage  *guide.Stage
	before *guide.Result
	facts  facts
	share  guide.Share
	// targets is the same set the trial tool requires before it can
	// accept a complete submission. It may include unlinked problems.
	targets map[string]guide.Entry
	// earlier are the lists the stage's earlier conversations recorded.
	earlier map[string][]guide.Entry
	// tools are the names the model sees, and lacking is what it cannot do
	// here with the reason.
	tools   []string
	lacking string
	// restored are the project's files earlier commands changed.
	restored []string
	minutes  int
	limit    int
	mask     func(string) string
}

// prompt writes a conversation's first message in at most limit bytes: the
// guide and the form whole, the tool results and the earlier lists as far as
// they fit, each cut with its count.
func prompt(in promptInput) (string, error) {
	if in.peer && in.share[comparisonClaims] != nil {
		return equivalencePrompt(in)
	}
	if in.peer && in.stage.ID == "summary" {
		return editorialPrompt(in), nil
	}
	common := in.pack.Common
	if in.peer {
		common = in.pack.ReviewCommon
	}
	head := []string{common, in.stage.Text,
		"# 이 단계가 남기는 목록의 양식(JSON schema)\n" + string(in.pack.Form(in.stage.ID)),
		"# 이 대화의 도구\n쓸 수 있는 도구: " + strings.Join(in.tools, ", ") + in.lacking}
	var tail []string
	project, err := json.Marshal(in.before.Project)
	if err != nil {
		return "", err
	}
	tail = append(tail, "# 프로젝트\n"+string(project))
	if len(in.restored) > 0 {
		tail = append(tail, "# 작업 사본\n앞 단계의 명령이 바꾼 원래 파일을 되돌려 놓았다. 다시 필요하면 다시 만든다: "+in.mask(strings.Join(in.restored[:min(len(in.restored), 40)], ", ")))
	}
	var end []string
	if said := earlierText(in.earlier, maxEarlierBytes); said != "" {
		end = append(end, "# 이 단계의 앞 대화가 남긴 기록\n여기에 있는 일은 되풀이하지 않는다. 원인이 같은 문제는 새로 적지 않고 그 id를 problem_ids에 적는다.\n"+said)
	}
	if in.review != nil {
		proposed := in.review.proposed
		if in.peer {
			// Keep the candidate evidence available, without anchoring a new
			// reader on the proposed outcome or its explanation.
			proposed = guide.Entry{"locations": proposed.Strs("locations"), "evidence": proposed.Strs("evidence")}
			if in.review.problem.Str("promise_id") != "" {
				proposed["promise_location"] = in.review.promiseLocation
			}
		}
		end = append(end, "# 대조할 반박 근거\n"+in.mask(jsonLine(proposed))+
			"\n이 판정은 아직 확정되지 않았다. 같은 입력과 경로에서 원래 말한 결과가 생기지 않는지 직접 확인한다. wrong 또는 fixed를 기록할 때 codeye_record의 entry 옆에 comparison을 넣는다. condition과 impact는 원래 문제의 값, path는 호출 경로(다른 파일이면 원래 파일과 추가로 인용한 각 파일의 경로 포함), observed는 그 경로에서 근거로 확인한 결과다. "+reviewCitations+" 반박이 다른 상황만 다루거나 확인하지 못했으면 unconfirmed로 둔다.")
	}
	if in.share != nil {
		var ids, lists []string
		for _, list := range sharedLists(in.share) {
			lists = append(lists, "`"+list+"`: "+in.mask(entriesText(in.share[list])))
			for _, e := range in.share[list] {
				ids = append(ids, e.Str("id"))
			}
		}
		label := "이 대화는 다음만 맡는다: "
		if len(in.targets) > 0 {
			label = "점검 기록(checklist_id) · "
		}
		end = append(end, "# 이 대화의 몫\n"+label+strings.Join(ids, ", ")+"\n"+strings.Join(lists, "\n"))
	}
	if len(in.targets) > 0 {
		ids := slices.Sorted(maps.Keys(in.targets))
		end = append(end, "# 이 대화에서 대조할 실행 조건(codeye_trial)\n실행 대조(problem_id) · "+in.mask(strings.Join(ids, ", ")))
	}
	if in.peer && in.stage.Per == guide.PerProblem && in.review == nil {
		var pairs []string
		group := in.share[in.stage.Each[0]]
		for i, item := range group {
			for _, other := range group[i+1:] {
				if nearby(item, other) {
					pairs = append(pairs, item.Str("id")+" / "+other.Str("id"))
				}
			}
		}
		if len(pairs) > 0 {
			end = append(end, in.pack.Roles["overlap"]+"\n"+in.mask(strings.Join(pairs, "\n")))
		}
	}
	end = append(end, fmt.Sprintf("지금 단계는 \"%s\"이다. 이 단계의 일만 하고, 기록한 다음 codeye_finish로 끝내라. 이 대화의 시간은 %d분이다.", in.stage.Title, in.minutes))

	limit := in.limit
	if limit <= 0 {
		limit = defaultPromptBytes
	}
	fixed := 0
	for _, p := range slices.Concat(head, tail, end) {
		fixed += len(p) + 2
	}
	room := max(limit-fixed, minFactBytes*2)
	found := in.mask(factsText(in.facts, room))
	given, err := givenText(in, room-min(len(found), max(room/2, minFactBytes)))
	if err != nil {
		return "", err
	}
	if len(found)+len(given) > room {
		found = in.mask(factsText(in.facts, max(room-len(given), minFactBytes)))
	}
	parts := head
	if found != "" {
		parts = append(parts, "# 플랫폼이 도구로 먼저 얻은 결과\n"+found)
	}
	parts = append(parts, tail...)
	parts = append(parts, "# 앞 단계가 남긴 결과\n"+given)
	return strings.Join(append(parts, end...), "\n\n"), nil
}

func sharedLists(s guide.Share) []string {
	var out []string
	for list := range s {
		out = append(out, list)
	}
	slices.Sort(out)
	return out
}

func entriesText(l []guide.Entry) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(l)
	return strings.TrimSpace(b.String())
}

// earlierText is what the earlier conversations of a stage recorded, in at
// most room bytes. The oldest entries of the longest list go first, and that
// is said; problems stay whole, because a later conversation names them.
func earlierText(lists map[string][]guide.Entry, room int) string {
	var names []string
	text, left := map[string]string{}, map[string][]guide.Entry{}
	total := 0
	for name, l := range lists {
		if len(l) > 0 {
			names = append(names, name)
			left[name], text[name] = l, entriesText(l)
			total += len(text[name])
		}
	}
	slices.Sort(names)
	for total > room {
		big := ""
		for _, name := range names {
			if name != listProblems && len(left[name]) > 0 && (big == "" || len(text[name]) > len(text[big])) {
				big = name
			}
		}
		if big == "" {
			break
		}
		total -= len(text[big])
		left[big] = left[big][max(len(left[big])/8, 1):]
		text[big] = entriesText(left[big])
		total += len(text[big])
	}
	var out []string
	for _, name := range names {
		line := "`" + name + "`: " + text[name]
		if n := len(lists[name]); len(left[name]) < n {
			line += fmt.Sprintf(" (길이 때문에 %d개 가운데 뒤 %d개만 싣는다)", n, len(left[name]))
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// factsText writes the tool results in at most room bytes: the section with
// the most text gives up its last lines first.
func factsText(f facts, room int) string {
	if len(f.Sections) == 0 {
		return ""
	}
	size := make([]int, len(f.Sections))
	keep := make([]int, len(f.Sections))
	total := 0
	for i, s := range f.Sections {
		keep[i] = len(s.Lines)
		size[i] = len(s.Title) + 100
		for _, l := range s.Lines {
			size[i] += len(l) + 1
		}
		total += size[i]
	}
	for total > room {
		big := 0
		for i := range size {
			if size[i] > size[big] {
				big = i
			}
		}
		if keep[big] == 0 {
			break
		}
		drop := max(keep[big]/8, 1)
		for range drop {
			keep[big]--
			n := len(f.Sections[big].Lines[keep[big]]) + 1
			size[big] -= n
			total -= n
		}
	}
	var out []string
	for i, s := range f.Sections {
		text := "## " + s.Title + "\n" + strings.Join(s.Lines[:keep[i]], "\n")
		if keep[i] < len(s.Lines) {
			text += fmt.Sprintf("\n(길이 때문에 %d줄 가운데 앞 %d줄만 싣는다)", len(s.Lines), keep[i])
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}

// givenText is what the earlier stages left, in at most room bytes: the
// longest list loses its last entries first, and that is said.
func givenText(in promptInput, room int) (string, error) {
	r := &guide.Result{Project: in.before.Project, Stages: map[string]*guide.StageResult{}}
	full := map[string]int{}
	size := map[string]int{}
	for id, s := range in.before.Stages {
		c := *s
		c.Lists = map[string][]guide.Entry{}
		for name, l := range s.Lists {
			c.Lists[name] = l
			if key := id + "." + name; slices.Contains(in.stage.Receives, key) {
				full[key] = len(l)
				size[key] = len(entriesText(l))
			}
		}
		r.Stages[id] = &c
	}
	for {
		b, err := in.pack.Given(in.stage, r, nil)
		if err != nil {
			return "", err
		}
		if len(b) <= room {
			return string(b) + cutNote(r, full), nil
		}
		big := ""
		for key, n := range size {
			if n > 2 && (big == "" || n > size[big] || n == size[big] && key < big) {
				big = key
			}
		}
		if big == "" {
			return string(b) + cutNote(r, full), nil
		}
		stage, list, _ := strings.Cut(big, ".")
		l := r.Stages[stage].Lists[list]
		l = l[:len(l)-max(len(l)/8, 1)]
		r.Stages[stage].Lists[list] = l
		size[big] = len(entriesText(l))
	}
}

func cutNote(r *guide.Result, full map[string]int) string {
	var out []string
	for key, n := range full {
		if left := len(r.List(key)); left < n {
			out = append(out, fmt.Sprintf("%s은 %d개 가운데 앞 %d개", key, n, left))
		}
	}
	if len(out) == 0 {
		return ""
	}
	slices.Sort(out)
	return "\n(길이 때문에 일부만 싣는다: " + strings.Join(out, ", ") + ")"
}

const goOnText = "아직 끝나지 않았다. 남은 일을 하고 기록한 다음 codeye_finish로 끝내라. 못 한 일은 이유와 함께 남긴다."
