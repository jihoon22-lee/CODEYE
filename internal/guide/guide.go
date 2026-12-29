// Package guide reads the analysis guide and its result form
// (prompts/guide, schemas/analysis-result.schema.json) and holds the rules a
// record and a stage's status are checked with (docs/EXECUTION.md
// #분석-단계-실행). What a stage receives, records and splits comes from
// stages.json and the form, so a change of the guide needs no change here.
package guide

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	guidetext "github.com/jihoon22-lee/CODEYE/prompts/guide"
	"github.com/jihoon22-lee/CODEYE/schemas"
)

// How a stage is split into conversations.
const (
	PerOnce           = "once"
	PerChecklistBatch = "checklist_batch"
	PerPromiseBatch   = "promise_batch"
	PerProblem        = "problem"
)

// Whether a stage runs commands.
const (
	CommandsNone     = "none"
	CommandsOptional = "optional"
	CommandsRequired = "required"
)

// Stage is one stage of stages.json with its text.
type Stage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	File  string `json:"file"`
	Per   string `json:"per"`
	// Each are the lists handed out in shares, one share to a conversation.
	Each []string `json:"each"`
	// Batch is how many entries one conversation of a batched stage takes
	// (zero: the platform's own number).
	Batch    int    `json:"batch"`
	Commands string `json:"commands"`
	// Receives are the lists every conversation of the stage gets whole.
	Receives []string `json:"receives"`
	// Records are the lists the stage writes, each with the fields that name
	// an entry: the same name again replaces the entry.
	Records map[string][]string `json:"records"`

	// Lists are the names of Records in the form's order.
	Lists []string `json:"-"`
	// Skips are those of Lists whose result can be not_tried.
	Skips []string `json:"-"`
	// Text is the stage's guide.
	Text string `json:"-"`
}

// Pack is one guide: its texts, its stages and the form of its results.
type Pack struct {
	Common string
	Stages []Stage
	// Roles is keyed by the responsibility of the current conversation.
	ReviewCommon string
	Roles        map[string]string
	ReviewSHA256 string
	// SHA256 identifies the guide and the form together.
	SHA256 string

	form     *form
	combined bool
}

// Combined keeps a separate output bound for independent readers.
// Each conversation still receives the individual entry limit.
func (p *Pack) Combined() *Pack {
	peer := *p
	peer.combined = true
	peer.Stages = slices.Clone(p.Stages)
	for i := range peer.Stages {
		st := &peer.Stages[i]
		if slices.Contains([]string{"structure", "code_review", "conformance", "recheck"}, st.ID) {
			st.Commands = CommandsNone
		}
		switch st.ID {
		case "structure":
			st.Receives = slices.Concat(st.Receives, []string{"build.problems", "static_analysis.problems"})
		case "code_review", "conformance":
			// Both reviewers work from primary evidence. Neither sees
			// earlier hypotheses or their sibling's findings. A document
			// comparison also starts without answers from the checklist.
			st.Receives = slices.DeleteFunc(slices.Clone(st.Receives), func(s string) bool {
				return strings.HasSuffix(s, ".problems") || strings.HasPrefix(s, "test.") || s == "structure.risks" ||
					st.ID == "conformance" && s == "checklist.items"
			})
		case "test":
			st.Receives = slices.Concat(st.Receives, []string{"code_review.problems", "conformance.problems", "recheck.verdicts"})
		case "app", "load":
			st.Receives = slices.Concat(st.Receives, []string{"recheck.verdicts"})
		}
	}
	return &peer
}

// Sequence is the order of execution. The on-disk fields retain the same
// order for comparisons of previously saved results.
func (p *Pack) Sequence() []Stage {
	if !p.combined {
		return p.Stages
	}
	out := make([]Stage, 0, len(p.Stages))
	for _, stage := range p.Stages {
		if stage.ID == "test" {
			continue
		}
		if stage.ID == "app" {
			out = append(out, *p.Stage("test"))
		}
		out = append(out, stage)
	}
	return out
}

// Default is the guide this executable carries.
var Default = sync.OnceValues(func() (*Pack, error) { return Load(guidetext.Files, schemas.AnalysisResult) })

// Load reads the guide in files with the result form schema.
func Load(files fs.FS, schema []byte) (*Pack, error) {
	raw, err := fs.ReadFile(files, "stages.json")
	if err != nil {
		return nil, err
	}
	var plan struct {
		Common string  `json:"common"`
		Schema string  `json:"result_schema"`
		Stages []Stage `json:"stages"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&plan); err != nil {
		return nil, fmt.Errorf("stages.json: %w", err)
	}
	form, order, err := parseForm(schema)
	if err != nil {
		return nil, fmt.Errorf("result form: %w", err)
	}
	p := &Pack{Stages: plan.Stages, form: form}
	sum := sha256.New()
	add := func(name string, content []byte) {
		fmt.Fprintf(sum, "%s %d\n", name, len(content))
		sum.Write(content)
	}
	add("stages.json", raw)
	add("analysis-result.schema.json", schema)
	read := func(name string) (string, error) {
		b, err := fs.ReadFile(files, name)
		add(name, b)
		return string(b), err
	}
	if p.Common, err = read(plan.Common); err != nil {
		return nil, err
	}
	var ids []string
	earlier := map[string]bool{}
	for i := range p.Stages {
		s := &p.Stages[i]
		ids = append(ids, s.ID)
		if s.Text, err = read(s.File); err != nil {
			return nil, err
		}
		s.Lists = form.names[s.ID]
		if err := form.fits(*s, earlier); err != nil {
			return nil, fmt.Errorf("stages.json: %s: %w", s.ID, err)
		}
		for _, name := range s.Lists {
			earlier[s.ID+"."+name] = true
			if slices.Contains(enumOf(form.lists[s.ID][name].Properties.parts["result"]), resultNotTried) {
				s.Skips = append(s.Skips, name)
			}
		}
	}
	if !slices.Equal(ids, order) {
		return nil, errors.New("stages.json and the result form name different stages")
	}
	p.SHA256 = hex.EncodeToString(sum.Sum(nil))
	// Keep the digest used by original jobs stable when a peer role changes.
	roles, err := fs.Glob(files, "roles/*.md")
	if err != nil {
		return nil, err
	}
	p.Roles = make(map[string]string, len(roles))
	for _, name := range roles {
		text, err := read(name)
		if err != nil || strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("unreadable role %s", name)
		}
		p.Roles[strings.TrimSuffix(strings.TrimPrefix(name, "roles/"), ".md")] = text
	}
	p.ReviewSHA256 = hex.EncodeToString(sum.Sum(nil))
	p.ReviewCommon = p.Common
	if text := p.Roles["common"]; text != "" {
		prefix, body, ok := strings.Cut(p.Common, "# 모든 단계에 공통인 지침")
		_, rules, found := strings.Cut(body, "## 지킬 것")
		if !ok || !found {
			return nil, errors.New("missing shared guide rules")
		}
		p.ReviewCommon = prefix + text + "\n## 지킬 것" + rules
	}
	return p, nil
}

// fits checks a stage of stages.json against the form and the lists of the
// stages before it.
func (f *form) fits(s Stage, earlier map[string]bool) error {
	if len(s.Records) != len(s.Lists) || len(s.Lists) == 0 {
		return errors.New("its lists are not those of the result form")
	}
	for _, name := range s.Lists {
		keys := s.Records[name]
		if len(keys) == 0 {
			return fmt.Errorf("%s has no field that names an entry", name)
		}
		for _, k := range keys {
			if !slices.Contains(f.lists[s.ID][name].Required, k) {
				return fmt.Errorf("%s: %s is not a required field", name, k)
			}
		}
	}
	for _, list := range slices.Concat(s.Receives, s.Each) {
		if !earlier[list] {
			return fmt.Errorf("no stage before it has %s", list)
		}
	}
	switch s.Per {
	case PerOnce:
		if len(s.Each) > 0 {
			return errors.New("a stage of one conversation hands nothing out in shares")
		}
	case PerChecklistBatch, PerPromiseBatch, PerProblem:
		if len(s.Each) == 0 {
			return errors.New("each is empty")
		}
		for _, list := range s.Each {
			if slices.Contains(s.Receives, list) {
				return fmt.Errorf("%s is handed out both whole and in shares", list)
			}
		}
	default:
		return fmt.Errorf("per %q", s.Per)
	}
	if s.Batch < 0 || s.Batch > 0 && s.Per != PerChecklistBatch && s.Per != PerPromiseBatch {
		return fmt.Errorf("batch %d of a stage per %s", s.Batch, s.Per)
	}
	if !slices.Contains([]string{CommandsNone, CommandsOptional, CommandsRequired}, s.Commands) {
		return fmt.Errorf("commands %q", s.Commands)
	}
	return nil
}

// Stage returns the stage with that id, or nil.
func (p *Pack) Stage(id string) *Stage {
	for i := range p.Stages {
		if p.Stages[i].ID == id {
			return &p.Stages[i]
		}
	}
	return nil
}

// Form is the part of the result form a stage records, for its prompt: the
// lists with the definitions they use.
func (p *Pack) Form(stage string) json.RawMessage {
	lists := map[string]json.RawMessage{}
	used := map[string]json.RawMessage{}
	var need func(raw json.RawMessage)
	need = func(raw json.RawMessage) {
		for _, name := range refNames(raw) {
			if used[name] == nil && p.form.root.Defs.raw[name] != nil {
				used[name] = p.form.root.Defs.raw[name]
				need(p.form.root.Defs.raw[name])
			}
		}
	}
	node := p.form.root.Properties.parts["stages"].Properties.parts[stage]
	for name, raw := range node.Properties.raw {
		if !stageFields[name] {
			if stage == "documents" && name == "promises" {
				var one map[string]any
				if err := json.Unmarshal(raw, &one); err != nil {
					panic(err)
				}
				one["maxItems"] = p.form.mostOf(stage, name)
				one["description"] = "문서가 사용자에게 한 약속"
				raw, _ = marshal(one)
			}
			if p.combined && stage == "code_review" && name == "checks" {
				var shape struct {
					Items struct {
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"items"`
				}
				if err := json.Unmarshal(raw, &shape); err != nil {
					panic(err)
				}
				raw = bytes.Replace(raw, shape.Items.Properties["focus"], []byte(`{"type":"string","enum":["errors"],"description":"기능 정확성과 상태 처리"}`), 1)
			}
			lists[name] = raw
			need(raw)
		}
	}
	b, err := marshal(map[string]any{"lists": lists, "$defs": used})
	if err != nil {
		panic(err)
	}
	return b
}

func refNames(raw json.RawMessage) []string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	var in func(v any)
	in = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if ref, ok := v["$ref"].(string); ok {
				out = append(out, strings.TrimPrefix(ref, defsPrefix))
			}
			for _, x := range v {
				in(x)
			}
		case []any:
			for _, x := range v {
				in(x)
			}
		}
	}
	in(v)
	return out
}

// marshal is encoding/json without the HTML escapes: the text goes into
// prompts and files, not into a page.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
