package guide

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

const (
	// maxEntryBytes bounds one entry: a record is a few sentences.
	maxEntryBytes = 16 << 10
	// maxListEntries bounds a list of a stage the form sets no bound for.
	maxListEntries = 1000
)

// Files are the files of the snapshot: what a location may point at.
type Files interface {
	// Lines is how many lines a file has.
	Lines(path string) (int, bool)
	// Dir reports a directory that holds files.
	Dir(path string) bool
}

// Command is what the rules ask of one numbered command.
type Command struct {
	ID    string
	Stage string
	Kind  string
	// Line is the command as it was given.
	Line string
	// NotStarted: the command never ran.
	NotStarted bool
	// Finished: it ended by itself. ExitCode is nil when a signal ended it.
	Finished bool
	ExitCode *int
	// Ready: an app or a database that answered.
	Ready bool
}

func (c Command) passed() bool {
	return c.Ready || c.Finished && c.ExitCode != nil && *c.ExitCode == 0
}

// World is what the records of one stage are checked against, beyond the
// form. A nil function knows nothing: every reference to it is refused.
type World struct {
	Files Files
	// Made reports a file the analysis made in the working copy.
	Made func(path string) bool
	// Command finds a numbered command of the attempt, Output its output.
	Command func(id string) (Command, bool)
	Output  func(id string) string
	// Screen is the name a saved screen is kept under, by the name the model
	// gave or saw; "" for none. The record keeps that name.
	Screen func(name string) string
	// Findings are the ids of the tool results the stage was handed.
	Findings map[string]bool
	// Outside reports a problem beside the change of a pull request, nil
	// where all of the project is analyzed.
	Outside func(problem Entry) bool
	// Mask hides the secret values the caller knows of in a text; what looks
	// like a credential is masked without it. An entry with one of them
	// outside its texts is refused.
	Mask func(string) string
}

func (w World) masked(s string) string {
	if w.Mask != nil {
		s = w.Mask(s)
	}
	return string(credshape.Mask([]byte(s)))
}

// Share is what one conversation is responsible for: entries of the lists
// that are handed out, by "stage.list".
type Share map[string][]Entry

func (s Share) ids() []string {
	var out []string
	for _, list := range sortedKeys(s) {
		for _, e := range s[list] {
			out = append(out, e.Str("id"))
		}
	}
	return out
}

// Book holds the records of one stage while its conversations write them.
type Book struct {
	pack   *Pack
	stage  *Stage
	before *Result
	world  World

	mu    sync.Mutex
	lists map[string][]kept
	// preset are the entries the stage started with, by list and key.
	preset map[string]map[string]bool
	// start is what the project keeps of one of the lists (saved.go).
	start Start
	// reworded are the entries, by list and key, that were asked for without
	// the words of the form.
	reworded map[string]bool
	hands    int
	saved    func(map[string][]Entry) error
}

// kept is an entry with the conversation that wrote it (0: the platform).
type kept struct {
	entry Entry
	hand  int
}

// NewBook opens the records of stage. before is the result of the stages
// before it.
func (p *Pack) NewBook(stage *Stage, before *Result, w World) *Book {
	return &Book{pack: p, stage: stage, before: before, world: w, lists: map[string][]kept{}, preset: map[string]map[string]bool{}, reworded: map[string]bool{}}
}

// OnRecord calls save with every list after each accepted record, before the
// model hears that it was accepted: what a model recorded outlives its
// session.
func (b *Book) OnRecord(save func(map[string][]Entry) error) { b.saved = save }

// Preset puts entries in a list before a conversation starts: the checklist
// of an earlier analysis. An entry that no longer fits the form is left out
// and counted.
func (b *Book) Preset(list string, entries []Entry) (left int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.preset[list] == nil {
		b.preset[list] = map[string]bool{}
	}
	for _, e := range entries {
		e, _, faults := b.masked(list, e)
		if len(faults) > 0 || len(b.pack.form.walk(map[string]any(e), b.pack.form.lists[b.stage.ID][list], "", "")) > 0 {
			left++
			continue
		}
		key := e.key(b.stage.Records[list])
		if !b.preset[list][key] {
			b.preset[list][key] = true
			b.lists[list] = append(b.lists[list], kept{entry: e})
		}
	}
	return left
}

// A saved record does not reduce a reader's own allowance on a repeat
// analysis. The merged result remains bounded by the wire schema.
func (b *Book) limit(list string, submission bool) int {
	n := b.pack.form.mostOf(b.stage.ID, list)
	if b.pack.combined && b.stage.ID == "documents" && list == "promises" {
		cap := b.pack.form.stage("documents").Properties.parts[list].MaxItems
		if cap != nil {
			if submission {
				return min(*cap, n+len(b.preset[list]))
			}
			return *cap
		}
	}
	return n
}

// Put writes an entry of the platform's own, replacing one of the same name. A
// list takes no more of them than the form allows either.
func (b *Book) Put(list string, e Entry) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, _, faults := b.masked(list, e)
	if len(faults) == 0 {
		faults = b.pack.form.walk(map[string]any(e), b.pack.form.lists[b.stage.ID][list], "", "")
	}
	if len(faults) > 0 {
		return fmt.Errorf("%s.%s: %s", b.stage.ID, list, faults[0])
	}
	keys := b.stage.Records[list]
	if most := b.limit(list, false); len(b.lists[list]) >= most && !slices.ContainsFunc(b.lists[list], func(k kept) bool { return k.entry.key(keys) == e.key(keys) }) {
		return fmt.Errorf("%s.%s takes no more than %d entries", b.stage.ID, list, most)
	}
	b.keep(list, e, 0)
	return nil
}

// masked is an entry with the secrets in its texts hidden, before anything
// else is done with it. A secret anywhere else, in a name, a path or a place,
// cannot be cut out of it: the entry is refused, and the refusal does not
// repeat the value.
func (b *Book) masked(list string, e Entry) (Entry, bool, []Fault) {
	n := b.pack.form.lists[b.stage.ID][list]
	var faults []Fault
	for _, field := range b.pack.form.strays(map[string]any(e), n, "", func(s string) bool { return b.world.masked(s) != s }) {
		faults = append(faults, Fault{field, "비밀번호나 키의 값처럼 보이는 글자가 있다. 값은 빼고 이름과 위치만 적는다"})
	}
	if faults != nil {
		return nil, false, faults
	}
	changed := false
	v := b.pack.form.mapTexts(map[string]any(e), n, func(s string) string {
		m := b.world.masked(s)
		changed = changed || m != s
		return m
	})
	return Entry(v.(map[string]any)), changed, nil
}

func (b *Book) keep(list string, e Entry, hand int) (replaced bool) {
	key := e.key(b.stage.Records[list])
	for i, k := range b.lists[list] {
		if k.entry.key(b.stage.Records[list]) == key {
			b.lists[list][i] = kept{e, hand}
			return true
		}
	}
	b.lists[list] = append(b.lists[list], kept{e, hand})
	return false
}

// Lists are the records so far, in the order they were first written.
func (b *Book) Lists() map[string][]Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.all()
}

func (b *Book) all() map[string][]Entry {
	out := map[string][]Entry{}
	for _, name := range b.stage.Lists {
		out[name] = []Entry{}
		for _, k := range b.lists[name] {
			out[name] = append(out[name], k.entry)
		}
	}
	return out
}

// Submitted returns only records still attributed to a conversation.
// A preset, an automatic fallback or a discarded write is not an opinion.
func (b *Book) Submitted(list string) []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	var entries []Entry
	for _, k := range b.lists[list] {
		if k.hand > 0 {
			entries = append(entries, k.entry)
		}
	}
	return entries
}

// Hand is the pen of one conversation.
type Hand struct {
	book  *Book
	n     int
	share Share
	// begin are the lists as the conversation found them.
	begin map[string][]kept
	// asked are the problems of an earlier analysis it was asked about.
	asked map[string]bool
	// trialConditions fixes the input of a newly recorded problem once
	// this conversation has planned an experiment for it.
	trialConditions map[string]string
}

// Hand opens the records to a new conversation. A nil share means the stage
// is one conversation.
func (b *Book) Hand(share Share) *Hand {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hands++
	return &Hand{book: b, n: b.hands, share: share, begin: b.copyLists(), asked: map[string]bool{}}
}

// BindTrialCondition checks and binds the condition under the same lock as
// Record. A concurrent edit may have changed the problem during planning.
func (h *Hand) BindTrialCondition(id, condition string) bool {
	b := h.book
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, row := range b.lists[listProblems] {
		if row.entry.Str("id") != id {
			continue
		}
		if row.entry.Str("result_item") == ItemImprovement || strings.Join(strings.Fields(row.entry.Str("condition")), " ") != condition {
			return false
		}
		if h.trialConditions == nil {
			h.trialConditions = map[string]string{}
		}
		h.trialConditions[id] = condition
		return true
	}
	return false
}

func (b *Book) copyLists() map[string][]kept {
	out := map[string][]kept{}
	for name, l := range b.lists {
		out[name] = slices.Clone(l)
	}
	return out
}

// Discard takes back everything the conversation recorded: one that ended in
// a way its results may not be used leaves the lists as it found them. The
// conversations of a stage run one after another, so nothing else is lost.
func (h *Hand) Discard() error {
	b := h.book
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lists = h.begin
	h.begin = b.copyLists()
	if b.saved == nil {
		return nil
	}
	return b.saved(b.all())
}

// Outcome is an accepted record.
type Outcome struct {
	Replaced bool
	// Dropped: the entry took one back that this analysis itself had put in
	// the list, and is not kept.
	Dropped bool
	// Masked: a secret in one of its texts was hidden.
	Masked bool
	// Own: words of the entry stay as a person wrote them.
	Own bool
	// Words are the words of the form in a text the reader of the report
	// gets as it stands. The entry is kept with them, and they are told of
	// once: the text is to be recorded again without them.
	Words []Word
	// Count is how many entries the list has now.
	Count int
}

// Record checks one entry and keeps it. Faults say what to change; the entry
// is then not kept.
func (h *Hand) Record(list string, raw json.RawMessage) (Outcome, []Fault, error) {
	b := h.book
	b.mu.Lock()
	defer b.mu.Unlock()
	keys, ok := b.stage.Records[list]
	if !ok {
		return Outcome{}, []Fault{{"list", "이 단계의 목록이 아니다. 쓸 수 있는 목록: " + strings.Join(b.stage.Lists, ", ")}}, nil
	}
	entry, faults := readEntry(raw)
	if faults != nil {
		return Outcome{}, faults, nil
	}
	own := b.owned(list, entry)
	entry, masked, faults := b.masked(list, entry)
	if faults != nil {
		return Outcome{}, faults, nil
	}
	if faults = b.pack.form.walk(map[string]any(entry), b.pack.form.lists[b.stage.ID][list], "", ""); len(faults) > 0 {
		return Outcome{}, faults, nil
	}
	key := entry.key(keys)
	at := slices.IndexFunc(b.lists[list], func(k kept) bool { return k.entry.key(keys) == key })
	if at >= 0 && b.lists[list][at].hand != h.n && !b.preset[list][key] {
		return Outcome{}, []Fault{{keys[0], "다른 대화가 이미 쓴 이름이다. 같은 문제면 그 id를 problem_ids에 적고, 다른 것이면 새 이름으로 기록한다"}}, nil
	}
	if list == listProblems {
		if condition, bound := h.trialConditions[entry.Str("id")]; bound && strings.Join(strings.Fields(entry.Str("condition")), " ") != condition {
			return Outcome{}, []Fault{{"condition", "실행을 계획한 문제의 발생 조건은 바꿀 수 없다. 다른 조건은 새 id로 기록하고 별도로 대조한다"}}, nil
		}
	}
	if most := b.limit(list, true); at < 0 && len(b.lists[list]) >= most {
		return Outcome{}, []Fault{{"list", fmt.Sprintf("이 목록은 %d개까지다. 같은 대상의 기록에 합쳐 그 id로 다시 기록한다", most)}}, nil
	}
	if faults = b.barred(list, entry.Str("id"), at >= 0); len(faults) > 0 {
		return Outcome{}, faults, nil
	}
	if faults = h.relations(list, entry); len(faults) > 0 {
		return Outcome{}, faults, nil
	}
	if s := entry.Str("screenshot"); s != "" {
		entry["screenshot"] = b.world.masked(b.world.Screen(s))
	}
	if list == listVerdicts {
		b.ownSeverity(entry)
	}
	previous := b.copyLists()
	out := Outcome{Masked: masked, Own: own}
	if from := counterpart[list]; list == "removed" && !b.preset[from][entry.key(b.stage.Records[from])] {
		// Nothing was removed since an earlier analysis: the model takes an
		// entry of its own back.
		out.Dropped = true
	} else {
		out.Replaced = b.keep(list, entry, h.n)
	}
	b.settleRemoved(list, entry)
	out.Count = len(b.lists[list])
	if b.saved != nil {
		if err := b.saved(b.all()); err != nil {
			b.lists = previous
			return Outcome{}, nil, err
		}
	}
	if field, name := summaryTexts[list], list+" "+key; field != "" && !b.reworded[name] {
		out.Words = b.formWords(entry.Str(field))
		b.reworded[name] = len(out.Words) > 0
	}
	return out, nil, nil
}

// counterpart pairs the lists an entry is in one of: the checklist with what
// was taken out of it, and what is in the way with what was cleared.
var counterpart = map[string]string{"removed": "items", "items": "removed", "blockers": "cleared", "cleared": "blockers"}

// settleRemoved keeps such lists apart: what is removed leaves the checklist,
// and what is recorded again is not removed.
func (b *Book) settleRemoved(list string, e Entry) {
	other := counterpart[list]
	if _, ok := b.stage.Records[other]; !ok {
		return
	}
	b.lists[other] = slices.DeleteFunc(b.lists[other], func(k kept) bool { return k.entry.Str("id") == e.Str("id") })
}

// readEntry reads the entry a model sent: the object, or the object written
// as text, which some models do.
func readEntry(raw json.RawMessage) (Entry, []Fault) {
	if len(raw) > maxEntryBytes {
		return nil, []Fault{{"entry", fmt.Sprintf("한 건은 %d바이트까지다. 짧은 문장으로 줄인다", maxEntryBytes)}}
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, []Fault{{"entry", "JSON 객체 하나를 준다"}}
	}
	if s, ok := v.(string); ok {
		var inner any
		if json.Unmarshal([]byte(s), &inner) == nil {
			v = inner
		}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, []Fault{{"entry", "JSON 객체 하나를 준다. 여러 건이면 하나씩 나눠 기록한다"}}
	}
	for name, x := range m {
		// A field without a value is a field left out.
		if x == nil {
			delete(m, name)
		}
	}
	return Entry(m), nil
}

// Records is what the conversation may read back: the whole of one list, or
// of all of them.
func (h *Hand) Records(list string) (json.RawMessage, []Fault) {
	h.book.mu.Lock()
	defer h.book.mu.Unlock()
	all := h.book.all()
	if list != "" {
		if _, ok := h.book.stage.Records[list]; !ok {
			return nil, []Fault{{"list", "이 단계의 목록이 아니다. 쓸 수 있는 목록: " + strings.Join(h.book.stage.Lists, ", ")}}
		}
		b, _ := marshal(all[list])
		return b, nil
	}
	o := object{}
	for _, name := range h.book.stage.Lists {
		o.put(name, all[name])
	}
	b, _ := o.bytes()
	return b, nil
}

// Count is how many entries this conversation wrote.
func (h *Hand) Count() int {
	h.book.mu.Lock()
	defer h.book.mu.Unlock()
	n := 0
	for _, l := range h.book.lists {
		for _, k := range l {
			if k.hand == h.n {
				n++
			}
		}
	}
	return n
}

// Runs are the commands of the test runs this conversation recorded.
func (h *Hand) Runs() []string {
	h.book.mu.Lock()
	defer h.book.mu.Unlock()
	var out []string
	for _, k := range h.book.lists[listSuites] {
		if k.hand == h.n {
			out = append(out, k.entry.Str("command_id"))
		}
	}
	return out
}

// NotRun are the tests this conversation could not run and that were not run
// since.
func (h *Hand) NotRun() []Entry {
	mine := h.Runs()
	return slices.DeleteFunc(NotRun(h.book.Lists()[listSuites]), func(e Entry) bool { return !slices.Contains(mine, e.Str("command_id")) })
}
