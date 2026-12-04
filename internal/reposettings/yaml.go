package reposettings

import (
	"strings"
	"unicode/utf8"
)

// The repository settings file is read with a small subset of YAML
// (docs/DECISIONS.md A114): block mappings, block sequences of scalars,
// plain and quoted scalars, comments and the empty sequence "[]". Anything
// else that YAML would give meaning to (anchors, aliases, tags, merge keys,
// several documents, flow mappings and sequences, block scalars, tab
// indentation, escapes) rejects the whole file: nothing in it is expanded,
// included or looked up.

// node is one parsed value: a scalar, a mapping or a sequence of scalars.
type node struct {
	kind   nodeKind
	scalar string
	keys   []string // mapping keys in file order
	values map[string]*node
	items  []*node // sequence items
	line   int
}

type nodeKind int

const (
	scalarNode nodeKind = iota
	mappingNode
	sequenceNode
)

// File-level reasons a settings file is not used at all.
const (
	ReasonTooLarge          = "too_large"
	ReasonNotUTF8           = "not_utf8"
	ReasonUnsupportedSyntax = "unsupported_syntax"
	ReasonSyntaxError       = "syntax_error"
	ReasonTooDeep           = "too_deep"
	ReasonTooManyEntries    = "too_many_entries"
	ReasonDuplicateKey      = "duplicate_key"
	ReasonNotAMapping       = "not_a_mapping"
	ReasonVersionMissing    = "version_missing"
	ReasonVersionUnknown    = "unsupported_version"
	ReasonNotRegularFile    = "not_regular_file"
	ReasonUnreadable        = "unreadable"
)

// Parser bounds.
const (
	MaxFileBytes   = 64 << 10
	maxDepth       = 4
	maxNodes       = 1000
	maxScalarBytes = 256
)

type parseError struct{ reason string }

func (e parseError) Error() string { return e.reason }

type line struct {
	no     int
	indent int
	text   string // without indentation, comment and trailing spaces
}

// parseYAML parses raw into its top-level node, or returns the file-level
// reason it is refused.
func parseYAML(raw []byte) (*node, string) {
	if len(raw) > MaxFileBytes {
		return nil, ReasonTooLarge
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return nil, ReasonNotUTF8
	}
	text := strings.TrimPrefix(string(raw), "\xef\xbb\xbf") // a UTF-8 byte order mark
	var lines []line
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSuffix(l, "\r")
		if strings.ContainsAny(l, "\r\v\f") {
			return nil, ReasonSyntaxError
		}
		indent := 0
		for indent < len(l) && l[indent] == ' ' {
			indent++
		}
		rest := l[indent:]
		if strings.HasPrefix(rest, "\t") {
			return nil, ReasonUnsupportedSyntax
		}
		body, err := stripComment(rest)
		if err != "" {
			return nil, err
		}
		body = strings.TrimRight(body, " \t")
		if body == "" {
			continue
		}
		if indent == 0 && (strings.HasPrefix(body, "---") || strings.HasPrefix(body, "...") || strings.HasPrefix(body, "%")) {
			return nil, ReasonUnsupportedSyntax
		}
		lines = append(lines, line{no: i + 1, indent: indent, text: body})
	}
	p := &yamlParser{lines: lines}
	if len(lines) == 0 {
		return &node{kind: mappingNode, values: map[string]*node{}}, ""
	}
	if lines[0].indent != 0 {
		return nil, ReasonSyntaxError
	}
	n, err := p.block(0, 1)
	if err != nil {
		return nil, err.(parseError).reason
	}
	if p.pos != len(lines) {
		return nil, ReasonSyntaxError
	}
	return n, ""
}

// stripComment removes a comment: a '#' at the start of the content or
// after a space, outside quotes. An unterminated quote is a syntax error.
func stripComment(s string) (string, string) {
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '"':
			if c == '\\' {
				i++
			} else if c == '"' {
				quote = 0
			}
		case quote == '\'':
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
				} else {
					quote = 0
				}
			}
		case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return s[:i], ""
		case (c == '"' || c == '\'') && (i == 0 || s[i-1] == ' ' || s[i-1] == '-' || s[i-1] == ':'):
			quote = c
		}
	}
	if quote != 0 {
		return "", ReasonSyntaxError
	}
	return s, ""
}

type yamlParser struct {
	lines []line
	pos   int
	nodes int
}

func (p *yamlParser) count() error {
	p.nodes++
	if p.nodes > maxNodes {
		return parseError{ReasonTooManyEntries}
	}
	return nil
}

// block parses the mapping or sequence whose lines start at indent.
func (p *yamlParser) block(indent, depth int) (*node, error) {
	if depth > maxDepth {
		return nil, parseError{ReasonTooDeep}
	}
	if err := p.count(); err != nil {
		return nil, err
	}
	first := p.lines[p.pos]
	if first.text == "-" || strings.HasPrefix(first.text, "- ") {
		return p.sequence(indent)
	}
	return p.mapping(indent, depth)
}

func (p *yamlParser) sequence(indent int) (*node, error) {
	n := &node{kind: sequenceNode, line: p.lines[p.pos].no}
	for p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, parseError{ReasonSyntaxError}
		}
		if l.text != "-" && !strings.HasPrefix(l.text, "- ") {
			return nil, parseError{ReasonSyntaxError}
		}
		item := strings.TrimLeft(strings.TrimPrefix(l.text, "-"), " ")
		if item == "" {
			// A nested block under "-" is not part of the subset.
			return nil, parseError{ReasonUnsupportedSyntax}
		}
		if err := p.count(); err != nil {
			return nil, err
		}
		if _, ok, err := keyValue(item); err != nil {
			return nil, err
		} else if ok {
			// A mapping inside a sequence is not part of the subset.
			return nil, parseError{ReasonUnsupportedSyntax}
		}
		v, err := scalar(item)
		if err != nil {
			return nil, err
		}
		if v.kind != scalarNode {
			return nil, parseError{ReasonUnsupportedSyntax}
		}
		v.line = l.no
		n.items = append(n.items, v)
		p.pos++
	}
	return n, nil
}

func (p *yamlParser) mapping(indent, depth int) (*node, error) {
	n := &node{kind: mappingNode, values: map[string]*node{}, line: p.lines[p.pos].no}
	for p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, parseError{ReasonSyntaxError}
		}
		if l.text == "-" || strings.HasPrefix(l.text, "- ") {
			return nil, parseError{ReasonSyntaxError}
		}
		kv, ok, err := keyValue(l.text)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, parseError{ReasonSyntaxError}
		}
		if kv.key == "<<" {
			return nil, parseError{ReasonUnsupportedSyntax}
		}
		if _, dup := n.values[kv.key]; dup {
			return nil, parseError{ReasonDuplicateKey}
		}
		p.pos++
		var v *node
		if kv.value == "" {
			// The value is the more indented block that follows, or null.
			if p.pos < len(p.lines) && p.lines[p.pos].indent > indent {
				v, err = p.block(p.lines[p.pos].indent, depth+1)
				if err != nil {
					return nil, err
				}
			} else if p.pos < len(p.lines) && p.lines[p.pos].indent == indent && (p.lines[p.pos].text == "-" || strings.HasPrefix(p.lines[p.pos].text, "- ")) {
				// A sequence at the key's own indentation (a common YAML
				// style) belongs to the key.
				if depth+1 > maxDepth {
					return nil, parseError{ReasonTooDeep}
				}
				if err := p.count(); err != nil {
					return nil, err
				}
				v, err = p.sequence(indent)
				if err != nil {
					return nil, err
				}
			} else {
				if err := p.count(); err != nil {
					return nil, err
				}
				v = &node{kind: scalarNode, line: l.no}
			}
		} else {
			if err := p.count(); err != nil {
				return nil, err
			}
			v, err = scalar(kv.value)
			if err != nil {
				return nil, err
			}
			v.line = l.no
		}
		n.keys = append(n.keys, kv.key)
		n.values[kv.key] = v
	}
	return n, nil
}

type pair struct{ key, value string }

// keyValue splits "key: value" (or "key:") with a plain or quoted key.
// ok=false means the text is no mapping entry.
func keyValue(s string) (pair, bool, error) {
	var key, rest string
	switch {
	case strings.HasPrefix(s, `"`) || strings.HasPrefix(s, `'`):
		k, n, err := quoted(s)
		if err != nil {
			return pair{}, false, err
		}
		rest = s[n:]
		if !strings.HasPrefix(rest, ":") {
			return pair{}, false, nil
		}
		key = k
	default:
		i := strings.Index(s, ": ")
		if i < 0 && strings.HasSuffix(s, ":") {
			i = len(s) - 1
		}
		if i <= 0 {
			return pair{}, false, nil
		}
		k := s[:i]
		if err := plainOK(k); err != nil {
			return pair{}, false, err
		}
		key, rest = k, s[i:]
	}
	value := strings.TrimLeft(strings.TrimPrefix(rest, ":"), " ")
	if rest != ":" && !strings.HasPrefix(rest, ": ") {
		return pair{}, false, nil
	}
	if len(key) > maxScalarBytes {
		return pair{}, false, parseError{ReasonTooLarge}
	}
	return pair{key: key, value: value}, true, nil
}

// scalar parses one value: a quoted or plain scalar, or "[]".
func scalar(s string) (*node, error) {
	switch {
	case s == "[]":
		return &node{kind: sequenceNode}, nil
	case strings.HasPrefix(s, `"`) || strings.HasPrefix(s, `'`):
		v, n, err := quoted(s)
		if err != nil {
			return nil, err
		}
		if n != len(s) {
			return nil, parseError{ReasonSyntaxError}
		}
		if len(v) > maxScalarBytes {
			return nil, parseError{ReasonTooLarge}
		}
		return &node{kind: scalarNode, scalar: v}, nil
	}
	if err := plainOK(s); err != nil {
		return nil, err
	}
	if strings.Contains(s, ": ") || strings.HasSuffix(s, ":") {
		return nil, parseError{ReasonSyntaxError}
	}
	if len(s) > maxScalarBytes {
		return nil, parseError{ReasonTooLarge}
	}
	return &node{kind: scalarNode, scalar: s}, nil
}

// plainOK refuses a plain scalar that YAML would read as something else.
func plainOK(s string) error {
	if s == "" {
		return parseError{ReasonSyntaxError}
	}
	switch s[0] {
	case '&', '*', '!', '|', '>', '%', '@', '`', '{', '[', ']', '}', ',', '?':
		// Indicators YAML gives meaning to ('@' and '`' are reserved): a
		// value that starts with one is quoted ("@scope/rule").
		return parseError{ReasonUnsupportedSyntax}
	}
	if strings.Contains(s, " &") || strings.Contains(s, " *") || strings.Contains(s, " !") {
		// An anchor, alias or tag after a key or dash.
		return parseError{ReasonUnsupportedSyntax}
	}
	return nil
}

// quoted reads a double- or single-quoted scalar at the start of s and
// returns its value and the bytes it used. Double quotes accept only \" and
// \\ as escapes; single quotes accept ” for a quote.
func quoted(s string) (string, int, error) {
	q := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case q == '"' && c == '\\':
			if i+1 >= len(s) || (s[i+1] != '"' && s[i+1] != '\\') {
				return "", 0, parseError{ReasonUnsupportedSyntax}
			}
			b.WriteByte(s[i+1])
			i++
		case c == q && q == '\'' && i+1 < len(s) && s[i+1] == '\'':
			b.WriteByte('\'')
			i++
		case c == q:
			return b.String(), i + 1, nil
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, parseError{ReasonSyntaxError}
}
