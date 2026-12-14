package toolsettings

import (
	"strconv"
	"strings"
)

// A small TOML reader for the keys this package reads: table and array
// table headers, keys (dotted keys extend the table), strings of all four
// forms, arrays over several lines and inline tables. Values of other
// forms (numbers, booleans, dates) are kept as their text. Anything it
// cannot follow is malformed; nothing is evaluated.

type valueKind int

const (
	kindScalar valueKind = iota
	kindString
	kindArray
	kindTable
)

type tomlValue struct {
	kind  valueKind
	text  string
	list  []tomlValue
	table map[string]tomlValue
}

// strings is an array of strings.
func (v tomlValue) strings() ([]string, bool) {
	if v.kind != kindArray {
		return nil, false
	}
	out := make([]string, 0, len(v.list))
	for _, x := range v.list {
		if x.kind != kindString {
			return nil, false
		}
		out = append(out, x.text)
	}
	return out, true
}

type tomlReader struct {
	s   string
	pos int
}

// tomlEach calls onKey for every key with its table (dotted, "" at the
// top) and onTable (when not nil) at every table header.
func tomlEach(b []byte, onKey func(table string, array bool, key string, v tomlValue) error, onTable func(table string)) error {
	r := &tomlReader{s: string(b)}
	table, array := "", false
	for {
		r.skipSpace(true)
		if r.pos >= len(r.s) {
			return nil
		}
		if r.s[r.pos] == '[' {
			arr := strings.HasPrefix(r.s[r.pos:], "[[")
			end := "]"
			if arr {
				end = "]]"
				r.pos++
			}
			r.pos++
			i := strings.Index(r.s[r.pos:], end)
			if i < 0 || strings.Contains(r.s[r.pos:r.pos+i], "\n") {
				return errMalformed
			}
			table, array = dotted(r.s[r.pos:r.pos+i]), arr
			r.pos += i + len(end)
			if onTable != nil {
				onTable(table)
			}
			if !r.lineEnd() {
				return errMalformed
			}
			continue
		}
		i := strings.IndexByte(r.s[r.pos:], '=')
		if i < 0 || strings.Contains(r.s[r.pos:r.pos+i], "\n") {
			return errMalformed
		}
		key := dotted(r.s[r.pos : r.pos+i])
		r.pos += i + 1
		v, err := r.value()
		if err != nil {
			return err
		}
		if !r.lineEnd() {
			return errMalformed
		}
		t := table
		if j := strings.LastIndexByte(key, '.'); j >= 0 {
			t = strings.TrimPrefix(table+"."+key[:j], ".")
			key = key[j+1:]
		}
		if err := onKey(t, array, key, v); err != nil {
			return err
		}
	}
}

// dotted normalizes a key or header: segments trimmed and unquoted.
func dotted(s string) string {
	parts := strings.Split(strings.TrimSpace(s), ".")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) >= 2 && (p[0] == '"' || p[0] == '\'') && p[len(p)-1] == p[0] {
			p = p[1 : len(p)-1]
		}
		parts[i] = p
	}
	return strings.Join(parts, ".")
}

// skipSpace skips blanks and comments, and line breaks when lines is set.
func (r *tomlReader) skipSpace(lines bool) {
	for r.pos < len(r.s) {
		switch c := r.s[r.pos]; {
		case c == ' ' || c == '\t' || c == '\r':
			r.pos++
		case c == '\n' && lines:
			r.pos++
		case c == '#':
			if i := strings.IndexByte(r.s[r.pos:], '\n'); i >= 0 {
				r.pos += i
			} else {
				r.pos = len(r.s)
			}
		default:
			return
		}
	}
}

// lineEnd accepts blanks and a comment up to the end of the line.
func (r *tomlReader) lineEnd() bool {
	r.skipSpace(false)
	if r.pos >= len(r.s) {
		return true
	}
	if r.s[r.pos] == '\n' {
		r.pos++
		return true
	}
	return false
}

func (r *tomlReader) value() (tomlValue, error) {
	r.skipSpace(false)
	if r.pos >= len(r.s) {
		return tomlValue{}, errMalformed
	}
	rest := r.s[r.pos:]
	switch {
	case strings.HasPrefix(rest, `"""`), strings.HasPrefix(rest, `'''`):
		quote := rest[:3]
		i := strings.Index(rest[3:], quote)
		if i < 0 {
			return tomlValue{}, errMalformed
		}
		text := strings.TrimPrefix(rest[3:3+i], "\n")
		r.pos += 3 + i + 3
		if quote == `"""` {
			return unescape(text)
		}
		return tomlValue{kind: kindString, text: text}, nil
	case rest[0] == '\'':
		i := strings.IndexByte(rest[1:], '\'')
		if i < 0 || strings.Contains(rest[1:1+i], "\n") {
			return tomlValue{}, errMalformed
		}
		r.pos += i + 2
		return tomlValue{kind: kindString, text: rest[1 : 1+i]}, nil
	case rest[0] == '"':
		i := 1
		for i < len(rest) && rest[i] != '"' {
			if rest[i] == '\\' {
				i++
			}
			if i < len(rest) && rest[i] == '\n' {
				return tomlValue{}, errMalformed
			}
			i++
		}
		if i >= len(rest) {
			return tomlValue{}, errMalformed
		}
		r.pos += i + 1
		return unescape(rest[1:i])
	case rest[0] == '[':
		r.pos++
		v := tomlValue{kind: kindArray}
		for {
			r.skipSpace(true)
			if r.pos >= len(r.s) {
				return tomlValue{}, errMalformed
			}
			if r.s[r.pos] == ']' {
				r.pos++
				return v, nil
			}
			x, err := r.value()
			if err != nil {
				return tomlValue{}, err
			}
			v.list = append(v.list, x)
			r.skipSpace(true)
			if r.pos < len(r.s) && r.s[r.pos] == ',' {
				r.pos++
			}
		}
	case rest[0] == '{':
		r.pos++
		v := tomlValue{kind: kindTable, table: map[string]tomlValue{}}
		for {
			r.skipSpace(false)
			if r.pos >= len(r.s) || r.s[r.pos] == '\n' {
				return tomlValue{}, errMalformed
			}
			if r.s[r.pos] == '}' {
				r.pos++
				return v, nil
			}
			i := strings.IndexByte(r.s[r.pos:], '=')
			if i < 0 || strings.ContainsAny(r.s[r.pos:r.pos+i], "\n}") {
				return tomlValue{}, errMalformed
			}
			key := dotted(r.s[r.pos : r.pos+i])
			r.pos += i + 1
			x, err := r.value()
			if err != nil {
				return tomlValue{}, err
			}
			v.table[key] = x
			r.skipSpace(false)
			if r.pos < len(r.s) && r.s[r.pos] == ',' {
				r.pos++
			}
		}
	}
	end := strings.IndexAny(rest, ",]}#\n")
	if end < 0 {
		end = len(rest)
	}
	text := strings.TrimSpace(rest[:end])
	if text == "" {
		return tomlValue{}, errMalformed
	}
	r.pos += end
	return tomlValue{kind: kindScalar, text: text}, nil
}

// unescape reads a basic string's escapes.
func unescape(s string) (tomlValue, error) {
	if !strings.Contains(s, `\`) {
		return tomlValue{kind: kindString, text: s}, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return tomlValue{}, errMalformed
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case '"', '\\', '/':
			b.WriteByte(s[i])
		case 'u', 'U':
			n := 4
			if s[i] == 'U' {
				n = 8
			}
			if i+1+n > len(s) {
				return tomlValue{}, errMalformed
			}
			code, err := strconv.ParseUint(s[i+1:i+1+n], 16, 32)
			if err != nil {
				return tomlValue{}, errMalformed
			}
			b.WriteRune(rune(code))
			i += n
		default:
			return tomlValue{}, errMalformed
		}
	}
	return tomlValue{kind: kindString, text: b.String()}, nil
}
