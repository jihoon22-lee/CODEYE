package stagetools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// RefuseArguments is the code of a call whose arguments do not fit the tool.
const RefuseArguments = "invalid_arguments"

// arguments are one call's arguments. Models write a number as a string and
// a flag as a word, so a value is read by what it means. The first problem
// is kept and answers the call.
type arguments struct {
	values map[string]any
	used   []string
	bad    string
}

func readArguments(raw json.RawMessage) *arguments {
	a := &arguments{}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return a
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&a.values); err != nil {
		a.bad = "the arguments are not one JSON object"
	}
	return a
}

func (a *arguments) fail(format string, v ...any) {
	if a.bad == "" {
		a.bad = fmt.Sprintf(format, v...)
	}
}

func (a *arguments) get(name string) (any, bool) {
	a.used = append(a.used, name)
	v, ok := a.values[name]
	return v, ok && v != nil
}

// text is a string argument, "" when it is absent.
func (a *arguments) text(name string) string {
	switch v, ok := a.get(name); v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		if ok {
			a.fail("%s has to be a string", name)
		}
		return ""
	}
}

// need is a string argument the tool cannot do without.
func (a *arguments) need(name string) string {
	s := a.text(name)
	if strings.TrimSpace(s) == "" {
		a.fail("%s is missing", name)
	}
	return s
}

// number is a command's number: C3, c3 and 3 are the same.
func (a *arguments) number() string {
	id := strings.ToUpper(strings.TrimSpace(a.need("id")))
	if _, err := strconv.Atoi(id); err == nil {
		id = "C" + id
	}
	return id
}

// body is a text argument that may come as the JSON value it stands for.
func (a *arguments) body(name string) string {
	switch v := a.values[name].(type) {
	case map[string]any, []any:
		a.used = append(a.used, name)
		b, _ := json.Marshal(v)
		return string(b)
	}
	return a.text(name)
}

// integer is a whole number between least and most, or 0 when it is absent.
func (a *arguments) integer(name string, least, most int) int {
	v, ok := a.get(name)
	if !ok {
		return 0
	}
	s := ""
	switch v := v.(type) {
	case json.Number:
		s = v.String()
	case string:
		if s = strings.TrimSpace(v); s == "" {
			return 0
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f != math.Trunc(f) || f < float64(least) || f > float64(most) {
		a.fail("%s has to be a whole number from %d to %d", name, least, most)
		return 0
	}
	return int(f)
}

func (a *arguments) flag(name string) bool {
	switch v, ok := a.get(name); v := v.(type) {
	case bool:
		return v
	case string:
		if b, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(v))); err == nil {
			return b
		}
		a.fail("%s has to be true or false", name)
	default:
		if ok {
			a.fail("%s has to be true or false", name)
		}
	}
	return false
}

// textMap is an object of strings; a number in it counts as its digits. A
// model may also write the object as a JSON string.
func (a *arguments) textMap(name string) map[string]string {
	v, ok := a.get(name)
	if !ok {
		return nil
	}
	if s, isText := v.(string); isText {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		v = nil
		_ = json.Unmarshal([]byte(s), &v)
	}
	m, isMap := v.(map[string]any)
	if !isMap {
		a.fail("%s has to be an object of names and values", name)
		return nil
	}
	out := map[string]string{}
	for k, v := range m {
		switch v := v.(type) {
		case string:
			out[k] = v
		case json.Number:
			out[k] = v.String()
		default:
			a.fail("%s: the value of %s has to be a string", name, strconv.QuoteToASCII(k))
		}
	}
	return out
}

// problem refuses a call that cannot be carried out as written.
func (a *arguments) problem() (Result, bool) {
	if a.bad == "" {
		return Result{}, false
	}
	return Refused(RefuseArguments, a.bad), true
}

// ignored says which arguments the tool does not have: a model that passes
// one believes it had an effect.
func (a *arguments) ignored() string {
	var names []string
	for k := range a.values {
		if !slices.Contains(a.used, k) {
			names = append(names, strconv.QuoteToASCII(k))
		}
	}
	if len(names) == 0 {
		return ""
	}
	slices.Sort(names)
	return "This tool has no argument " + strings.Join(names[:min(len(names), 5)], ", ") + "; it was ignored."
}
