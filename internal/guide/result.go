package guide

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The statuses of a stage.
const (
	StatusDone          = "done"
	StatusPartial       = "partial"
	StatusNotDone       = "not_done"
	StatusNotApplicable = "not_applicable"
)

// ValidStatus reports a status of the result form.
func ValidStatus(s string) bool {
	return slices.Contains([]string{StatusDone, StatusPartial, StatusNotDone, StatusNotApplicable}, s)
}

// Project is what every stage is told about the project.
type Project struct {
	Name     string   `json:"name"`
	Revision string   `json:"revision"`
	Scope    []string `json:"scope"`
}

// StageResult is one stage's part of the result.
type StageResult struct {
	Status  string
	Reason  string
	Unblock string
	Lists   map[string][]Entry
}

// Result is the whole analysis so far: the stages that ended.
type Result struct {
	Project Project
	Stages  map[string]*StageResult
	// Earlier is what the stages go on from where the project was analyzed
	// before.
	Earlier Earlier
}

// Earlier is what the last analysis of the project left for the stages of
// this one to look at again (docs/EXECUTION.md#지난-분석에서-이어받는-것).
type Earlier struct {
	// Blockers are the entries of its build stage. Each is still in the way,
	// or cleared.
	Blockers []Entry
	// Documents are the documents that changed since, by the path their
	// record has, and Promises the entries that stood in them.
	Documents []string
	Promises  []Entry
	// Problems are the problems it left, the most severe first.
	Problems []Carried
	// ChangedFiles is shared by all problems with FixInChanges. Only files
	// that still exist may supply a line of evidence.
	ChangedFiles map[string]bool `json:",omitempty"`
}

// NewStageResult is a stage with all its lists empty.
func (p *Pack) NewStageResult(id string) *StageResult {
	r := &StageResult{Lists: map[string][]Entry{}}
	for _, name := range p.Stage(id).Lists {
		r.Lists[name] = []Entry{}
	}
	return r
}

// Count is the number of entries over the stage's lists.
func (r *StageResult) Count() int {
	n := 0
	for _, l := range r.Lists {
		n += len(l)
	}
	return n
}

// List is the entries of "stage.list", or nil when the stage has none.
func (r *Result) List(name string) []Entry {
	stage, list, _ := strings.Cut(name, ".")
	if s := r.Stages[stage]; s != nil {
		return s.Lists[list]
	}
	return nil
}

// EncodeStage writes a stage's part in the form's order.
func (p *Pack) EncodeStage(id string, r *StageResult) (json.RawMessage, error) {
	s := p.Stage(id)
	if s == nil {
		return nil, fmt.Errorf("no stage %q", id)
	}
	o := object{}
	o.put("status", r.Status)
	if r.Reason != "" {
		o.put("reason", r.Reason)
	}
	if r.Unblock != "" {
		o.put("unblock", r.Unblock)
	}
	for _, name := range s.Lists {
		list := r.Lists[name]
		if list == nil {
			list = []Entry{}
		}
		o.put(name, list)
	}
	return o.bytes()
}

// DecodeStage reads a stage's part and checks it against the form.
func (p *Pack) DecodeStage(id string, raw []byte) (*StageResult, error) {
	s := p.Stage(id)
	if s == nil {
		return nil, fmt.Errorf("no stage %q", id)
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	if faults := p.form.walk(v, p.form.stage(id), "", ""); len(faults) > 0 {
		return nil, errors.New(faults[0].String())
	}
	r := &StageResult{Lists: map[string][]Entry{}}
	r.Status, _ = v["status"].(string)
	r.Reason, _ = v["reason"].(string)
	r.Unblock, _ = v["unblock"].(string)
	for _, name := range s.Lists {
		r.Lists[name] = []Entry{}
		entries, _ := v[name].([]any) // a list the form does not ask for may be left out
		if !p.combined && id == "documents" && name == "promises" && len(entries) > p.form.mostOf(id, name) {
			return nil, errors.New("too many promises for one reader")
		}
		for _, e := range entries {
			r.Lists[name] = append(r.Lists[name], Entry(e.(map[string]any)))
		}
	}
	return r, nil
}

func (f *form) stage(id string) *node {
	return f.root.Properties.parts["stages"].Properties.parts[id]
}

// Encode writes the result in the form's shape and order. A stage without a
// part makes the result unfit for the form.
func (p *Pack) Encode(r *Result) ([]byte, error) {
	stages := object{}
	for _, s := range p.Stages {
		part := r.Stages[s.ID]
		if part == nil {
			return nil, fmt.Errorf("stage %s has no result", s.ID)
		}
		b, err := p.EncodeStage(s.ID, part)
		if err != nil {
			return nil, err
		}
		stages.put(s.ID, b)
	}
	inner, err := stages.bytes()
	if err != nil {
		return nil, err
	}
	project := r.Project
	if project.Scope == nil {
		project.Scope = []string{}
	}
	o := object{}
	if p.combined {
		o.put("schema_version", 2)
	} else {
		o.put("schema_version", 1)
	}
	o.put("project", project)
	o.put("stages", inner)
	return o.bytes()
}

// Given is what stage gets of the stages before it: every one's status with
// its reason and what would allow it, and the lists stage receives whole.
// only leaves the entries of a list a conversation is responsible for: the
// list handed out in shares joins with those entries.
func (p *Pack) Given(stage *Stage, r *Result, only map[string][]Entry) (json.RawMessage, error) {
	o := object{}
	for _, s := range p.Sequence() {
		if s.ID == stage.ID {
			break
		}
		part := r.Stages[s.ID]
		if part == nil {
			continue
		}
		b := object{}
		b.put("title", s.Title)
		b.put("status", part.Status)
		if part.Reason != "" {
			b.put("reason", part.Reason)
		}
		if part.Unblock != "" {
			b.put("unblock", part.Unblock)
		}
		for _, name := range s.Lists {
			full := s.ID + "." + name
			if slices.Contains(stage.Receives, full) {
				b.put(name, orEmpty(part.Lists[name]))
			} else if share, ok := only[full]; ok && len(share) > 0 {
				b.put(name, share)
			}
		}
		inner, err := b.bytes()
		if err != nil {
			return nil, err
		}
		o.put(s.ID, inner)
	}
	return o.bytes()
}

func orEmpty(l []Entry) []Entry {
	if l == nil {
		return []Entry{}
	}
	return l
}

// object writes a JSON object in the order its fields are put.
type object struct {
	b   bytes.Buffer
	err error
}

func (o *object) put(name string, v any) {
	if o.b.Len() == 0 {
		o.b.WriteByte('{')
	} else {
		o.b.WriteByte(',')
	}
	k, _ := marshal(name)
	b, err := marshal(v)
	if err != nil && o.err == nil {
		o.err = err
	}
	o.b.Write(k)
	o.b.WriteByte(':')
	o.b.Write(b)
}

func (o *object) bytes() (json.RawMessage, error) {
	if o.err != nil {
		return nil, o.err
	}
	if o.b.Len() == 0 {
		return json.RawMessage("{}"), nil
	}
	return append(bytes.Clone(o.b.Bytes()), '}'), nil
}

// Str is a text field of an entry, "" when it has none.
func (e Entry) Str(field string) string {
	s, _ := e[field].(string)
	return s
}

// Strs is a list-of-text field of an entry.
func (e Entry) Strs(field string) []string {
	l, _ := e[field].([]any)
	out := make([]string, 0, len(l))
	for _, x := range l {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// Num is a number field of an entry.
func (e Entry) Num(field string) (float64, bool) {
	n, ok := e[field].(float64)
	return n, ok
}

// key names an entry of a list among the others.
func (e Entry) key(fields []string) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		b, _ := marshal(e[f])
		parts[i] = string(b)
	}
	return strings.Join(parts, " ")
}
