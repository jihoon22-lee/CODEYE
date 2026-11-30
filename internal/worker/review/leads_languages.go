package review

import (
	"path"
	"regexp"
	"strings"
)

// The languages a definition lead is resolved in, their token scans, and
// the names each language defines itself (docs/REVIEW.md#단서-해석).

// leadDefinitionLanguage is the language whose binding rules resolve a
// definition lead anchored in p: go, java, python, javascript (JavaScript
// and TypeScript, JSX included), rust, c or cpp; "" when no resolver reads
// p. A .c file is C; a header is read by the C++ rules, the stricter ones
// (overloads, namespaces, classes), since no translation unit decides its
// language.
func leadDefinitionLanguage(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".go":
		return "go"
	case ".java":
		return "java"
	case ".py":
		return "python"
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts":
		return "javascript"
	case ".rs":
		return "rust"
	case ".c":
		return "c"
	case ".cc", ".cpp", ".cxx", ".c++", ".h", ".hh", ".hpp", ".hxx", ".h++":
		return "cpp"
	}
	return ""
}

// typeScriptPath reports a TypeScript source (its overload signatures and
// type-only imports bind nothing at run time).
func typeScriptPath(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".ts", ".tsx", ".mts", ".cts":
		return true
	}
	return false
}

// leadTokens scans the text of file p for a lead's binding. Python uses
// the shared scan; JavaScript and TypeScript the member scan in slashes mode
// (a "/" is division after an operand and opens a regular expression
// literal where an operand starts; regular expression literals are opaque
// tokens, template literals opaque pieces around their ${...} expressions,
// which are code), JavaScript and TSX files in jsx mode too (JSX markup
// is opaque, its {...} expressions code; jsxPath); Rust the Rust scan (raw
// strings, lifetimes, nested comments).
// C and C++ text is scanned with comments, strings, character literals and
// preprocessor lines blanked (nativeText), so "/" and "\" are operators. nil
// when the scan cannot separate the text safely or finds no token.
func leadTokens(p, text string) []callToken {
	tokens, _ := leadTokenScan(leadDefinitionLanguage(p), jsxPath(p), text)
	return tokens
}

// leadTokenScan is leadTokens' scan of a text of language lang (jsx: a
// JavaScript or TSX file); ok is false only when the scan cannot separate
// the text safely, so a text without tokens (a header of preprocessor
// lines) is read.
func leadTokenScan(lang string, jsx bool, text string) (tokens []callToken, ok bool) {
	var m lexMode
	switch lang {
	case "python":
		m.python = true
	case "javascript":
		m.member, m.slashes, m.jsx = true, true, jsx
	case "rust":
		m.rust = true
	case "c", "cpp":
		masked, ok := nativeText(text)
		if !ok {
			return nil, false
		}
		text, m.rust = masked, true
	default:
		return nil, false
	}
	tokens, ok = lexScan(text, m, callMaxTokens)
	if !ok {
		return nil, false
	}
	if m.python || m.member {
		leadLiteralValues(text, tokens, m.python)
	}
	return tokens, true
}

// leadLiteralValues gives the string literals of Python or JavaScript text
// whose token holds no text their value (callToken.value): a Python
// triple-quoted string and a JavaScript template without substitutions, on
// one line and without escapes.
func leadLiteralValues(text string, tokens []callToken, python bool) {
	var starts []int
	for i := range tokens {
		t := &tokens[i]
		if !t.stringLiteral || t.quoted || t.text != "" || t.endLine != t.line || !python && tokenIs(tokens, i-1, "}") {
			// After a "}" a template may go on past an expression.
			continue
		}
		if starts == nil {
			starts = []int{0}
			for k := 0; k < len(text); k++ {
				if text[k] == '\n' {
					starts = append(starts, k+1)
				}
			}
		}
		if t.line < 1 || t.line > len(starts) || starts[t.line-1]+t.column >= len(text) {
			continue
		}
		rest := text[starts[t.line-1]+t.column:]
		quote := ""
		switch {
		case python && (strings.HasPrefix(rest, "'''") || strings.HasPrefix(rest, `"""`)):
			quote = rest[:3]
		case !python && rest[0] == '`':
			quote = "`"
		default:
			continue
		}
		rest = rest[len(quote):]
		end := strings.Index(rest, quote)
		if v := rest[:max(end, 0)]; end > 0 && !strings.ContainsAny(v, "\\\n") && !strings.Contains(v, "${") {
			t.value = v
		}
	}
}

// leadString is the value of the string expression whose first token is k:
// a string (quoted, or with a value leadLiteralValues read), in Python with
// a prefix (r, u, f and their mixes; an f-string without fields) and its
// adjacent strings joined ('hel' 'per'), in parentheses that call nothing
// (('m')). from and to are its first and last tokens, the parentheses
// included; parts counts its strings. ok is false when no such expression
// starts at k or its value is unknown (escapes, fields, bytes).
func leadString(tokens []callToken, k int, python bool) (value string, from, to, parts int, ok bool) {
	// part is the value of the string starting at token at and its last
	// token; known is false for a string of unknown value.
	part := func(at int) (v string, last int, isString, known bool) {
		prefix := ""
		if python && at+1 < len(tokens) && tokens[at].name && tokens[at+1].stringLiteral && leadAdjacent(tokens, at) {
			prefix, at = strings.ToLower(tokens[at].text), at+1
			if strings.Trim(prefix, "ruf") != "" || len(prefix) > 2 {
				return "", at, true, false
			}
		}
		t := tokens[at]
		switch {
		case !t.stringLiteral:
			return "", at, prefix != "", false
		case t.quoted:
			v = t.text
		case t.value != "":
			v = t.value
		default:
			return "", at, true, false
		}
		if strings.Contains(prefix, "f") && strings.ContainsAny(v, "{}") {
			return "", at, true, false
		}
		return v, at, true, true
	}
	if k < 0 || k >= len(tokens) || python && k > 0 && tokens[k].stringLiteral && tokens[k-1].name && leadAdjacent(tokens, k-1) {
		return "", 0, 0, 0, false
	}
	if python && k > 0 && tokens[k-1].stringLiteral && !statementStart(tokens, k) {
		return "", 0, 0, 0, false // a string after another: one expression with it
	}
	from, to = k, k-1
	for at := k; at < len(tokens) && (at == k || python && !statementStart(tokens, at)); {
		v, last, isString, known := part(at)
		if !isString {
			break
		}
		if !known {
			return "", 0, 0, 0, false
		}
		value, to, parts = value+v, last, parts+1
		at = last + 1
		if !python {
			break
		}
	}
	if parts == 0 {
		return "", 0, 0, 0, false
	}
	for tokenIs(tokens, from-1, "(") && tokens[from-1].close == to+1 && !tokenName(tokens, from-2) && !tokenIs(tokens, from-2, ")") && !tokenIs(tokens, from-2, "]") {
		from, to = from-1, to+1
	}
	return value, from, to, parts, true
}

// leadAdjacent reports a name token at that its next token follows with no
// space: a Python string's prefix (r'm').
func leadAdjacent(tokens []callToken, at int) bool {
	return tokens[at+1].line == tokens[at].line && tokens[at+1].column == tokens[at].column+len(tokens[at].text)
}

// jsxPath reports a JavaScript or TSX file, whose "<" where an operand
// starts opens JSX markup; in other TypeScript files it opens a type
// assertion.
func jsxPath(p string) bool {
	return !typeScriptPath(p) || strings.EqualFold(path.Ext(p), ".tsx")
}

// nativeUnsafe finds C++ syntax the blanking pass cannot read: a raw string
// literal (R"(...)") or a digit separator (1'000).
var nativeUnsafe = regexp.MustCompile(`(^|[^A-Za-z0-9_])(u8|u|U|L)?R"|[0-9]'[0-9A-Fa-f]`)

// nativeText is C or C++ text with comments, strings, character literals and
// preprocessor lines (with their continuation lines) blanked, every byte
// and line kept in place; false when nativeUnsafe syntax may hide code.
func nativeText(text string) (string, bool) {
	if nativeUnsafe.MatchString(text) {
		return "", false
	}
	masked := []byte(contractExecutableSource(text, "c"))
	offset := 0
	continued := false
	for _, line := range strings.SplitAfter(string(masked), "\n") {
		trimmed := strings.TrimSpace(line)
		directive := continued || strings.HasPrefix(trimmed, "#")
		continued = directive && strings.HasSuffix(trimmed, "\\")
		if directive {
			maskContractRange(masked[offset : offset+len(line)])
		}
		offset += len(line)
	}
	return string(masked), true
}

// Names a language defines itself. A refused file never names the reason of
// a lead whose call names one of them, unless an import or a declaration of
// the anchor's file binds that name (then it is a project name). The lists
// are fixed and hold the callable builtins, standard global objects and
// exceptions; a project definition of the same name is still resolved.
var leadBuiltins = map[string]map[string]bool{
	"go": leadNames(`append cap clear close complex copy delete imag len make max min new panic print println real recover
		bool byte complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr any`),
	"python": leadNames(`abs aiter all anext any ascii bin bool breakpoint bytearray bytes callable chr classmethod compile complex
		delattr dict dir divmod enumerate eval exec filter float format frozenset getattr globals hasattr hash help hex id input int
		isinstance issubclass iter len list locals map max memoryview min next object oct open ord pow print property range repr
		reversed round set setattr slice sorted staticmethod str sum super tuple type vars zip __import__
		BaseException Exception ArithmeticError AssertionError AttributeError EOFError ImportError ModuleNotFoundError IndexError
		KeyError KeyboardInterrupt LookupError MemoryError NameError NotImplementedError OSError OverflowError RecursionError
		RuntimeError StopIteration SystemExit TypeError UnicodeError UnicodeDecodeError UnicodeEncodeError ValueError
		ZeroDivisionError ConnectionError TimeoutError FileExistsError FileNotFoundError PermissionError IOError`),
	"javascript": leadNames(`parseInt parseFloat isNaN isFinite encodeURI encodeURIComponent decodeURI decodeURIComponent
		setTimeout setInterval setImmediate clearTimeout clearInterval clearImmediate queueMicrotask structuredClone fetch require
		Number String Boolean Symbol BigInt Object Array Function Date RegExp Map Set WeakMap WeakSet Promise Proxy Reflect JSON Math
		Intl console process Buffer globalThis window document
		Error TypeError RangeError SyntaxError ReferenceError EvalError URIError AggregateError`),
	"java": leadNames(`System String Math Integer Long Double Float Short Byte Character Boolean Object Thread StringBuilder Runtime
		Exception RuntimeException IllegalArgumentException IllegalStateException NullPointerException`),
	"rust": leadNames(`drop Some None Ok Err Box Vec String Option Result Default`),
	"c": leadNames(`printf fprintf sprintf snprintf vprintf vfprintf vsnprintf puts fputs putchar fputc putc getchar fgetc getc fgets
		scanf sscanf fscanf fopen fclose fread fwrite fflush fseek ftell perror malloc calloc realloc free memcpy memmove memset
		memcmp memchr strlen strcmp strncmp strcpy strncpy strcat strncat strchr strrchr strstr strtok strdup strerror strtol strtoul
		strtod atoi atol atof abs labs qsort bsearch rand srand exit abort atexit getenv assert isalpha isdigit isspace isalnum
		isupper islower toupper tolower`),
}

func leadNames(list string) map[string]bool {
	out := map[string]bool{}
	for _, name := range strings.Fields(list) {
		out[name] = true
	}
	return out
}

// leadBuiltin reports a name the language of lang defines itself; C++ has
// the C list (its std names are qualified).
func leadBuiltin(lang, name string) bool {
	if lang == "cpp" {
		lang = "c"
	}
	return leadBuiltins[lang][name]
}
