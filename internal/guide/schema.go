package guide

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Entry is one record of a list: what a model recorded or the platform wrote.
type Entry map[string]any

// Fault is one thing wrong with an entry: the field, counted from the entry,
// and how to put it right.
type Fault struct {
	Field string
	Text  string
}

func (f Fault) String() string {
	if f.Field == "" {
		return f.Text
	}
	return f.Field + ": " + f.Text
}

// node is one part of the result form. It covers the JSON Schema words the
// form uses; loading refuses a word it does not know, so that a rule added
// to the form is never skipped in silence.
type node struct {
	Schema      string `json:"$schema"`
	ID          string `json:"$id"`
	Title       string `json:"title"`
	Description string `json:"description"`

	Ref                  string           `json:"$ref"`
	Defs                 properties       `json:"$defs"`
	Type                 string           `json:"type"`
	Enum                 []any            `json:"enum"`
	Const                *json.RawMessage `json:"const"`
	Required             []string         `json:"required"`
	Properties           properties       `json:"properties"`
	AdditionalProperties *bool            `json:"additionalProperties"`
	Items                *node            `json:"items"`
	MinItems             int              `json:"minItems"`
	MaxItems             *int             `json:"maxItems"`
	UniqueItems          bool             `json:"uniqueItems"`
	Pattern              string           `json:"pattern"`
	Minimum              *float64         `json:"minimum"`
	AllOf                []*node          `json:"allOf"`
	AnyOf                []*node          `json:"anyOf"`
	If                   *node            `json:"if"`
	Then                 *node            `json:"then"`

	pattern  *regexp.Regexp
	constant any
}

// properties are named parts in the order of the file.
type properties struct {
	names []string
	parts map[string]*node
	raw   map[string]json.RawMessage
}

func (p *properties) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errors.New("not an object of schemas")
	}
	p.parts, p.raw = map[string]*node{}, map[string]json.RawMessage{}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return err
		}
		name := t.(string)
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return err
		}
		n, err := parseNode(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if p.parts[name] != nil {
			return fmt.Errorf("%s is there twice", name)
		}
		p.names = append(p.names, name)
		p.parts[name], p.raw[name] = n, raw
	}
	return nil
}

func parseNode(raw []byte) (*node, error) {
	n := &node{}
	return n, n.UnmarshalJSON(raw)
}

func (n *node) UnmarshalJSON(b []byte) error {
	type plain node
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode((*plain)(n)); err != nil {
		return err
	}
	if n.Type == "object" && (n.AdditionalProperties == nil || *n.AdditionalProperties) {
		return errors.New("an object that takes any field")
	}
	if n.Pattern != "" {
		re, err := regexp.Compile(n.Pattern)
		if err != nil {
			return err
		}
		n.pattern = re
	}
	if n.Const != nil {
		if err := json.Unmarshal(*n.Const, &n.constant); err != nil {
			return err
		}
	}
	return nil
}

const defsPrefix = "#/$defs/"

// resolved follows the references of n.
func (f *form) resolved(n *node) (*node, error) {
	for range 16 {
		if n.Ref == "" {
			return n, nil
		}
		next := f.root.Defs.parts[strings.TrimPrefix(n.Ref, defsPrefix)]
		if next == nil || !strings.HasPrefix(n.Ref, defsPrefix) {
			return nil, fmt.Errorf("the form has no %s", n.Ref)
		}
		n = next
	}
	return nil, errors.New("references go round")
}

// form is the result form with its lists found.
type form struct {
	root *node
	// lists are the entry schemas by stage and list; names keeps the form's
	// order of a stage's lists.
	lists map[string]map[string]*node
	names map[string][]string
	// most is how many entries a list takes, for the lists the form bounds.
	most map[string]int
}

// The fields of a stage that are not lists.
var stageFields = map[string]bool{"status": true, "reason": true, "unblock": true}

func parseForm(raw []byte) (*form, []string, error) {
	root, err := parseNode(raw)
	if err != nil {
		return nil, nil, err
	}
	f := &form{root: root, lists: map[string]map[string]*node{}, names: map[string][]string{}, most: map[string]int{}}
	if err := f.checkRefs(root); err != nil {
		return nil, nil, err
	}
	stages := root.Properties.parts["stages"]
	if stages == nil {
		return nil, nil, errors.New("the form has no stages")
	}
	for _, id := range stages.Properties.names {
		f.lists[id] = map[string]*node{}
		stage := stages.Properties.parts[id]
		for _, name := range stage.Properties.names {
			if stageFields[name] {
				continue
			}
			list, err := f.resolved(stage.Properties.parts[name])
			if err == nil && (list.Type != "array" || list.Items == nil) {
				err = errors.New("not a list")
			}
			if err == nil {
				if list.MaxItems != nil {
					f.most[id+"."+name] = *list.MaxItems
				}
				list, err = f.resolved(list.Items)
			}
			if err != nil {
				return nil, nil, fmt.Errorf("%s.%s: %w", id, name, err)
			}
			f.lists[id][name] = list
			f.names[id] = append(f.names[id], name)
		}
	}
	if cap := root.Defs.parts["reader_limit"]; cap != nil {
		if cap.MaxItems == nil || *cap.MaxItems < 1 || f.most["documents.promises"] != 2**cap.MaxItems {
			return nil, nil, errors.New("the combined form must hold both readers' promises")
		}
		f.most["documents.promises"] = *cap.MaxItems
	}
	return f, stages.Properties.names, nil
}

// mostOf is how many entries a list takes.
func (f *form) mostOf(stage, list string) int {
	if n, ok := f.most[stage+"."+list]; ok {
		return min(n, maxListEntries)
	}
	return maxListEntries
}

func (f *form) checkRefs(n *node) error {
	if n == nil {
		return nil
	}
	if n.Ref != "" {
		if _, err := f.resolved(n); err != nil {
			return err
		}
	}
	for _, p := range []properties{n.Properties, n.Defs} {
		for _, name := range p.names {
			if err := f.checkRefs(p.parts[name]); err != nil {
				return err
			}
		}
	}
	for _, part := range append(append([]*node{n.Items, n.If, n.Then}, n.AllOf...), n.AnyOf...) {
		if err := f.checkRefs(part); err != nil {
			return err
		}
	}
	return nil
}

// The definitions whose wrong values get their own hint instead of the
// pattern.
var hints = map[string]string{
	"id":         "영어 소문자, 숫자, 하이픈으로 쓴 이름이어야 한다. 예: create-order",
	"text":       "비워 둘 수 없다. 적을 것이 없으면 필드를 뺀다",
	"path":       "맨 위 폴더에서 시작하는 경로여야 한다. 줄 번호와 앞의 /는 뺀다. 예: src/orders.py",
	"location":   "경로:줄 또는 경로:첫 줄-끝 줄이어야 한다. 예: src/orders.py:42-58",
	"command_id": "C3 같은 명령 번호여야 한다",
}

var typeNames = map[string]string{
	"object": "객체", "array": "목록", "string": "글", "boolean": "true나 false", "number": "수", "integer": "정수",
}

func isType(v any, name string) bool {
	switch name {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		n, ok := v.(float64)
		return ok && n == math.Trunc(n)
	}
	return false
}

// same compares a value with one the form gives: strings, numbers, booleans.
func same(a, b any) bool {
	switch a.(type) {
	case string, float64, bool, nil:
		return a == b
	}
	return false
}

func shown(v any) string {
	b, err := marshal(v)
	if err != nil {
		return "?"
	}
	if r := []rune(string(b)); len(r) > 60 {
		return string(r[:57]) + "..."
	}
	return string(b)
}

func join(at, name string) string {
	if at == "" {
		return name
	}
	return at + "." + name
}

// textDef is the definition of a sentence. A string without a definition, a
// pattern and fixed values is one too.
const textDef = defsPrefix + "text"

func (n *node) text() bool {
	return n.Ref == textDef || n.Type == "string" && n.Ref == "" && n.pattern == nil && n.Enum == nil && n.Const == nil
}

// mapTexts is v with f applied to every text the form n describes; names,
// places and numbers stay as they are. v itself is not changed.
func (f *form) mapTexts(v any, n *node, change func(string) string) any {
	if s, ok := v.(string); ok && n != nil && n.text() {
		return change(s)
	}
	for n != nil && n.Ref != "" {
		n = f.root.Defs.parts[strings.TrimPrefix(n.Ref, defsPrefix)]
	}
	if n == nil {
		return v
	}
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, x := range v {
			out[name] = f.mapTexts(x, n.Properties.parts[name], change)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = f.mapTexts(x, n.Items, change)
		}
		return out
	}
	return v
}

// strays names the fields of v whose string is no text of the form n and
// that bad reports: an id, a place, a number, a value in the wrong shape, a
// field the form does not have. A value the form itself offers is none.
func (f *form) strays(v any, n *node, at string, bad func(string) bool) []string {
	if _, ok := v.(string); ok && n != nil && n.text() {
		return nil
	}
	for n != nil && n.Ref != "" {
		n = f.root.Defs.parts[strings.TrimPrefix(n.Ref, defsPrefix)]
	}
	switch v := v.(type) {
	case string:
		if n != nil && (n.Const != nil && same(v, n.constant) || slices.ContainsFunc(n.Enum, func(e any) bool { return same(v, e) })) {
			return nil
		}
		if bad(v) {
			return []string{at}
		}
	case map[string]any:
		var out []string
		for _, name := range sortedKeys(v) {
			if bad(name) {
				// The name is the secret: only what holds it is named.
				if at == "" {
					at = "entry"
				}
				return []string{at}
			}
			var part *node
			if n != nil {
				part = n.Properties.parts[name]
			}
			out = append(out, f.strays(v[name], part, join(at, name), bad)...)
		}
		return out
	case []any:
		var out []string
		var part *node
		if n != nil {
			part = n.Items
		}
		for i, x := range v {
			out = append(out, f.strays(x, part, fmt.Sprintf("%s[%d]", at, i), bad)...)
		}
		return out
	}
	return nil
}

// walk lists what of v does not fit n.
func (f *form) walk(v any, n *node, at, hint string) []Fault {
	var out []Fault
	add := func(field, text string) { out = append(out, Fault{Field: field, Text: text}) }
	if n.Ref != "" {
		name := strings.TrimPrefix(n.Ref, defsPrefix)
		out = append(out, f.walk(v, f.root.Defs.parts[name], at, hints[name])...)
	}
	if n.Type != "" && !isType(v, n.Type) {
		add(at, "값의 종류가 "+typeNames[n.Type]+"이어야 한다. 받은 값: "+shown(v))
		return out
	}
	if n.Const != nil && !same(v, n.constant) {
		add(at, "정해진 값 "+shown(n.constant)+"만 쓴다")
	}
	if n.Enum != nil {
		ok, names := false, make([]string, 0, len(n.Enum))
		for _, e := range n.Enum {
			ok = ok || same(v, e)
			names = append(names, fmt.Sprint(e))
		}
		if !ok {
			add(at, "쓸 수 없는 값 "+shown(v)+". 쓸 수 있는 값: "+strings.Join(names, ", "))
		}
	}
	switch v := v.(type) {
	case string:
		if n.pattern != nil && !n.pattern.MatchString(v) {
			if hint == "" {
				hint = "모양이 " + n.Pattern + "이어야 한다"
			}
			add(at, hint+". 받은 값: "+shown(v))
		}
	case float64:
		if n.Minimum != nil && v < *n.Minimum {
			add(at, fmt.Sprintf("%v보다 작을 수 없다", *n.Minimum))
		}
	case map[string]any:
		for _, name := range n.Required {
			if _, ok := v[name]; !ok {
				add(join(at, name), "꼭 적어야 하는 필드가 빠졌다")
			}
		}
		for _, name := range sortedKeys(v) {
			if part := n.Properties.parts[name]; part != nil {
				out = append(out, f.walk(v[name], part, join(at, name), "")...)
			} else if n.AdditionalProperties != nil && !*n.AdditionalProperties {
				add(join(at, name), "이 목록에 없는 필드다. 빼고 다시 기록한다. 쓸 수 있는 필드: "+strings.Join(n.Properties.names, ", "))
			}
		}
	case []any:
		if len(v) < n.MinItems {
			add(at, fmt.Sprintf("적어도 %d개를 적는다", n.MinItems))
		}
		if n.MaxItems != nil && len(v) > *n.MaxItems {
			add(at, fmt.Sprintf("%d개까지만 적는다", *n.MaxItems))
		}
		if n.UniqueItems {
			seen := map[string]bool{}
			for _, x := range v {
				b, _ := marshal(x)
				if seen[string(b)] {
					add(at, "같은 값이 두 번 있다: "+shown(x))
				}
				seen[string(b)] = true
			}
		}
		if n.Items != nil {
			for i, x := range v {
				out = append(out, f.walk(x, n.Items, fmt.Sprintf("%s[%d]", at, i), "")...)
			}
		}
	}
	for _, part := range n.AllOf {
		out = append(out, f.walk(v, part, at, "")...)
	}
	if n.AnyOf != nil {
		fits, names := false, []string{}
		for _, part := range n.AnyOf {
			fits = fits || len(f.walk(v, part, at, "")) == 0
			names = append(names, part.Required...)
		}
		if !fits {
			add(at, "다음 필드 가운데 적어도 하나를 채운다: "+strings.Join(names, ", "))
		}
	}
	if n.If != nil && n.Then != nil && len(f.walk(v, n.If, at, "")) == 0 {
		out = append(out, f.walk(v, n.Then, at, "")...)
	}
	return out
}
