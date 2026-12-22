package stages

import (
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// declarationForms are the lines that open a named piece of code. The last
// group that matched is its name, the one before it, when there is one, the
// type a method belongs to.
var declarationForms = map[string][]*regexp.Regexp{
	"python": {regexp.MustCompile(`^\s*(?:async\s+)?(?:def|class)\s+(\w+)`)},
	"go": {
		regexp.MustCompile(`^func\s*\(\s*(?:\w+\s+)?\*?(\w+)[^)]*\)\s*(\w+)`),
		regexp.MustCompile(`^(?:func|type)\s+(\w+)`),
	},
	"script": {
		regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*(\w+)`),
		regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?(?:class|interface|enum)\s+(\w+)`),
		regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let|var)\s+(\w+)\b[^=]*=\s*(?:async\s*)?(?:function\b|\(|\w+\s*=>|React\.|memo\(|forwardRef\()`),
		regexp.MustCompile(`^\s+(?:(?:public|private|protected|static|override|async|get|set)\s+)*\*?(#?\w+)\s*(?:<[^>]*>)?\((?:[^()]|\([^()]*\))*\)\s*(?::[^{=]+)?\{\s*$`),
	},
	"rust": {
		regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:(?:async|unsafe|const|default)\s+|extern\s+"[^"]*"\s+)*(?:fn|struct|enum|trait|mod)\s+(\w+)`),
		regexp.MustCompile(`^\s*(?:unsafe\s+)?impl\b(?:<[^{]*?>)?\s+(?:[^{]*\bfor\s+)?(\w+)`),
	},
	"brace": {
		regexp.MustCompile(`^\s*(?:[\w\[\]@]+\s+)*(?:class|interface|enum|record|struct|namespace|object|trait)\s+(\w+)`),
		regexp.MustCompile(`^\s*(?:[\w<>\[\],.&*:?]+\s+)+[&*]*(?:(\w+)::)?(~?\w+)\s*\([^;]*$`),
	},
}

var languageForms = map[string]string{
	".py": "python", ".pyi": "python", ".go": "go", ".rs": "rust",
	".js": "script", ".jsx": "script", ".mjs": "script", ".cjs": "script", ".ts": "script", ".tsx": "script", ".mts": "script", ".cts": "script", ".vue": "script", ".svelte": "script",
	".java": "brace", ".c": "brace", ".h": "brace", ".cc": "brace", ".cpp": "brace", ".cxx": "brace", ".hh": "brace", ".hpp": "brace", ".hxx": "brace", ".cs": "brace", ".kt": "brace",
}

// notNames are the words a call or a statement starts with.
var notNames = []string{"if", "for", "while", "switch", "catch", "return", "else", "do", "new", "throw", "await", "function", "with", "sizeof", "defined", "super", "this", "assert", "elif", "try", "case", "typeof"}

// declared is the name line opens, "" when it opens none.
func declared(forms []*regexp.Regexp, line string) string {
	first, _, _ := strings.Cut(strings.TrimLeft(line, " \t*"), " ")
	first, _, _ = strings.Cut(first, "(")
	if slices.Contains(notNames, first) {
		return ""
	}
	for _, form := range forms {
		m := form.FindStringSubmatch(line)
		if m == nil || slices.Contains(notNames, m[len(m)-1]) {
			continue
		}
		return strings.Join(slices.DeleteFunc(m[1:], func(s string) bool { return s == "" }), ".")
	}
	return ""
}

func indentation(line string) int {
	n := 0
	for _, c := range line {
		switch c {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// passed reports a line that opens nothing and closes nothing by itself: the
// end of a longer signature, a decorator, a comment, a brace of its own.
func passed(line string) bool {
	s := strings.TrimSpace(line)
	if s == "" || s == "{" {
		return true
	}
	for _, p := range []string{")", "]", "@", "#", "//", "/*", "*"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// enclosing names the declaration the lines start to end of a file stand in
// or open ("Books.create"), read from indentation; "" when nothing names it.
// It is what tells two problems of one file apart when lines move
// (docs/REPORT.md#발견-식별-fp2).
func enclosing(file string, lines []string, start, end int) string {
	forms := declarationForms[languageForms[strings.ToLower(path.Ext(file))]]
	if forms == nil || start < 1 || start > len(lines) {
		return ""
	}
	end = min(max(end, start), len(lines))
	at := start - 1
	// A place that begins with a decorator or a comment is about what comes
	// after it.
	if passed(lines[at]) {
		for i := at; i < min(max(end, start+10), len(lines)); i++ {
			if name := declared(forms, lines[i]); name != "" {
				at = i
				break
			}
			if !passed(lines[i]) && indentation(lines[i]) <= indentation(lines[at]) {
				break
			}
		}
	}
	var names []string
	limit := indentation(lines[at])
	if name := declared(forms, lines[at]); name != "" {
		names = append(names, name)
	}
	for i := at - 1; i >= 0 && limit > 0; i-- {
		if passed(lines[i]) || indentation(lines[i]) >= limit {
			continue
		}
		limit = indentation(lines[i])
		if name := declared(forms, lines[i]); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		for i := at; i < end; i++ {
			if name := declared(forms, lines[i]); name != "" {
				return name
			}
		}
		return ""
	}
	slices.Reverse(names)
	return strings.Join(names, ".")
}

// maxSymbolFile bounds a file read for the names in it.
const maxSymbolFile = 4 << 20

// symbols names the declarations around the places of a stage's problems, by
// the place as the record writes it. A file it cannot read has none.
func (a *attempt) symbols(problems []map[string]any) map[string]string {
	out := map[string]string{}
	files := map[string][]string{}
	var root *os.Root
	for _, p := range problems {
		places, _ := p["locations"].([]any)
		for _, x := range places {
			place, _ := x.(string)
			file, span, ok := strings.Cut(place, ":")
			if !ok || languageForms[strings.ToLower(path.Ext(file))] == "" {
				continue
			}
			if root == nil {
				r, err := os.OpenRoot(a.job.Snapshot.SnapshotDir)
				if err != nil {
					return nil
				}
				defer r.Close()
				root = r
			}
			lines, read := files[file]
			if !read {
				if f, err := root.Open(file); err == nil {
					b, err := io.ReadAll(io.LimitReader(f, maxSymbolFile+1))
					f.Close()
					if err == nil && len(b) <= maxSymbolFile {
						lines = strings.Split(string(b), "\n")
					}
				}
				files[file] = lines
			}
			first, last, _ := strings.Cut(span, "-")
			start, err := strconv.Atoi(first)
			if err != nil {
				continue
			}
			end, _ := strconv.Atoi(last)
			if name := enclosing(file, lines, start, end); name != "" {
				out[place] = a.mask(name)
			}
		}
	}
	return out
}
