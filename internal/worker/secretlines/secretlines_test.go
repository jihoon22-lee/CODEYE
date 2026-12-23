package secretlines

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// shownText is text as Hide leaves it, "" when it may not be shown.
func shownText(text string, reported []Report, known ...string) string {
	hidden, ok := Hide(text, reported, Replacer(known))
	if !ok {
		return ""
	}
	lines := Split(text)
	for n := range hidden {
		lines[n-1] = credshape.Masked
	}
	return strings.Join(lines, "\n")
}

// at is the report of the first of value in text, on lines before of it and
// its own.
func at(text, value string, before int) Report {
	i := strings.Index(text, value)
	starts, end := lineStarts(Split(text)), i+len(value)
	return Report{First: lineAt(starts, i) - before, Last: lineAt(starts, end-1), Start: i, End: end}
}

// TC-1846: the lines of a report, the ones with the shape of a credential,
// every line that holds the value or a part of it and every one that gives a
// password or a token anything are hidden, and every other line stays in its
// place. A text where the value is in doubt is not shown.
func TestHideTakesTheSecretAndLeavesTheLines(t *testing.T) {
	v := func(c string) string { return c + strings.Repeat("7x", 9) }
	begin, end := "-----BEGIN "+"PRIVATE KEY-----", "-----END "+"PRIVATE KEY-----"
	pad := "\none\ntwo\nthree\nfour\nfive\nsix"
	const m = credshape.Masked
	curl := "cur" + "l -u "
	for name, c := range map[string]struct {
		text string
		// value is the one reported, before the lines of the report above it.
		value  string
		before int
		known  []string
		want   string
	}{
		"nothing":             {text: "a\nb\n", want: "a\nb"},
		"one line":            {text: "a\nk = \"" + v("q") + "\"\nb" + pad, value: v("q"), want: "a\n" + m + "\nb" + pad},
		"the first line":      {text: "k=" + v("q") + pad, value: v("q"), want: m + pad},
		"the last line":       {text: "a" + pad + "\nk=" + v("q"), value: v("q"), want: "a" + pad + "\n" + m},
		"line ends of both":   {text: "a\r\nk=" + v("q") + "\r\nb\r\n" + pad, value: v("q"), want: "a\r\n" + m + "\nb\r\n" + pad},
		"its name above it":   {text: "a\nk =\n  \"" + v("q") + "\"\nb" + pad, value: v("q"), before: 1, want: "a\n" + m + "\n" + m + "\nb" + pad},
		"again":               {text: "k: " + v("q") + "\nuse(" + v("q") + ") # " + v("n") + pad, value: v("q"), want: m + "\n" + m + pad},
		"like a word":         {text: "f(url=\"https://x9.example.test/\", key=\"correct-horse\")\nlogin(\"correct-horse\")" + pad, value: "correct-horse", want: m + "\n" + m + pad},
		"with spaces":         {text: "k: a horse and staple\nsay a horse and staple" + pad, value: "a horse and staple", want: m + "\n" + m + pad},
		"found in another":    {text: "use(" + v("q") + ")" + pad, known: []string{v("q")}, want: m + pad},
		"most in another":     {text: v("q"), known: []string{v("q")}},
		"several lines":       {text: "a\n" + v("q") + "\n" + v("r") + "\nb" + pad, value: v("q") + "\n" + v("r")},
		"a user before it":    {text: curl + "\"administrator:" + v("q") + "\" x\nk " + v("q") + "\nadministrator" + pad, value: "administrator:" + v("q"), want: m + "\n" + m + "\n" + m + pad},
		"a quoted value":      {text: curl + "\"administrator:" + v("q") + "\" x\nk " + v("q") + pad, value: "\"administrator:" + v("q") + "\"", want: m + "\n" + m + pad},
		"a short user":        {text: curl + "\"admin:" + v("q") + "\" x" + pad, value: "admin:" + v("q")},
		"a short password":    {text: curl + "\"administrator:hunter2\" x\nlogin('hunter2')" + pad, value: "administrator:hunter2"},
		"a mark in it":        {text: curl + "\"administrator:hunter/2024/x\" x\nlogin('hunter/2024/x')" + pad, value: "administrator:hunter/2024/x", want: m + "\n" + m + pad},
		"parts by a mark":     {text: curl + "\"administrator:hunter2024@x\" x" + pad, value: "administrator:hunter2024@x"},
		"quoted parts":        {text: curl + "'administrator':'hunter2024' x\nlogin(\"hunter2024\")" + pad, value: "'administrator':'hunter2024'", want: m + "\n" + m + pad},
		"a short quoted part": {text: curl + "'administrator':'hunter2' x\nlogin(\"hunter2\")" + pad, value: "'administrator':'hunter2'"},
		"an escape in it":     {text: "k = 'sun\\r2024shine'\nlogin('sun\\r2024shine')" + pad, value: "sun\\r2024shine"},
		"half of the text":    {text: "a\nk=" + v("q"), value: v("q"), want: "a\n" + m},
		"most of the text":    {text: "\nk=" + v("q"), value: v("q")},
		"too short":           {text: "f(url=\"https://x9.example.test/\", key=\"s3cr3t\")\nlogin(\"s3cr3t\")" + pad, value: "s3cr3t"},
		"spaces alone":        {text: "k = \"  \"" + pad, value: "  "},

		"goes on":              {text: "k = \"" + v("q") + "\" \\\n  \"" + v("r") + "\"\nb" + pad, value: v("q")},
		"goes on like a word":  {text: "k = \"" + v("q") + "\" +\n  \"horsestaple\"\nb" + pad, value: v("q")},
		"began before":         {text: "k = (\n  \"" + v("r") + "\"\n  \"" + v("q") + "\"\n)" + pad, value: v("q")},
		"a rule beside it":     {text: "==========\nk = \"" + v("q") + "\"\n----------" + pad, value: v("q"), want: "==========\n" + m + "\n----------" + pad},
		"beside the value":     {text: "k = '" + v("q") + "', password = 'sunshine'" + pad, value: v("q"), want: m + pad},
		"a password elsewhere": {text: "k = '" + v("q") + "'\npassword: sunshine" + pad, value: v("q"), want: m + "\n" + m + pad},
		"a second on its line": {text: "k = '" + v("q") + "'\ntoken_name: get(x), password: sunshine" + pad, value: v("q"), want: m + "\n" + m + pad},
		"a quoted name":        {text: "k = '" + v("q") + "'\n{\"db_password\": \"sun.shine(1)\"}" + pad, value: v("q"), want: m + "\n" + m + pad},
		"with a dot":           {text: "k = '" + v("q") + "'\npassword=hunter.2024!x" + pad, value: v("q"), want: m + "\n" + m + pad},
		"with a bracket":       {text: "k = '" + v("q") + "'\nsecret: abc(def)123" + pad, value: v("q"), want: m + "\n" + m + pad},
		"like a keyword":       {text: "k = '" + v("q") + "'\ntoken: none-" + v("n") + "" + pad, value: v("q"), want: m + "\n" + m + pad},
		"from a call":          {text: "k = '" + v("q") + "'\ntoken = get(x)" + pad, value: v("q"), want: m + "\n" + m + pad},
		"in a quoted text":     {text: "k = '" + v("q") + "'\nx = \"{\\\"password\\\": \\\"sunshine\\\"}\"" + pad, value: v("q"), want: m + "\n" + m + pad},
		"in a guide":           {text: "k = '" + v("q") + "'\n**Password**: sunshine" + pad, value: v("q"), want: m + "\n" + m + pad},
		"in a map":             {text: "k = '" + v("q") + "'\nenv[\"DB_PASSWORD\"] = \"sunshine\"" + pad, value: v("q"), want: m + "\n" + m + pad},
		"no value":             {text: "k = '" + v("q") + "'\nPassword: \"\"," + pad, value: v("q"), want: m + "\n" + m + pad},
		"of a reported part":   {text: "k = '" + v("q") + "'\ntoken = " + v("q") + ", token = sunshine" + pad, value: v("q"), want: m + "\n" + m + pad},
		"in the next line":     {text: "k = '" + v("q") + "'\npassword:\n  sunshine" + pad, value: v("q")},
		"below its name":       {text: "k = '" + v("q") + "'\npassword:\n  token:\n    sunshine" + pad, value: v("q")},
		"in a block":           {text: "k = '" + v("q") + "'\npassword: |\n  sunshine" + pad, value: v("q")},
		"in a folded block":    {text: "k = '" + v("q") + "'\r\npassword: >-  \r\n  sunshine" + pad, value: v("q")},
		"in a noted block":     {text: "k = '" + v("q") + "'\npassword: | # why\n  sunshine" + pad, value: v("q")},
		"below a note":         {text: "k = '" + v("q") + "'\npassword: # why\n  sunshine" + pad, value: v("q")},
		"in brackets":          {text: "k = '" + v("q") + "'\npassword = (  # why\n  'sunshine')" + pad, value: v("q")},
		"in a call":            {text: "k = '" + v("q") + "'\npassword = first(None,\n  'sunshine')" + pad, value: v("q")},
		"in a joined line":     {text: "k = '" + v("q") + "'\npassword = \\\n  'sunshine'" + pad, value: v("q")},
		"in a sum":             {text: "k = '" + v("q") + "'\npassword = 'sun' +\n  'shine'" + pad, value: v("q")},
		"in a long string":     {text: "k = '" + v("q") + "'\npassword = \"\"\"\nsunshine\"\"\"" + pad, value: v("q")},
		"in an open string":    {text: "k = '" + v("q") + "'\npassword: \"sun\n  shine\"" + pad, value: v("q")},
		"in a shape's file":    {text: "a\n" + "Authorization" + ": Bearer " + v("q") + "\npassword:\n  sunshine" + pad},
		"again without a name": {text: "k = '" + v("q") + "'\npassword=hunter.2024!x\nlogin(\"hunter.2024!x\")" + pad, value: v("q"), want: m + "\n" + m + "\n" + m + pad},
		"again in quotes":      {text: "k = '" + v("q") + "'\npassword = 'a horse, 2'; b = 1\nlogin(\"a horse, 2\")" + pad, value: v("q"), want: m + "\n" + m + "\n" + m + pad},
		"a word again":         {text: "k = '" + v("q") + "'\npassword = 'sunshine'\nin the sunshine" + pad, value: v("q"), want: m + "\n" + m + "\nin the sunshine" + pad},
		"a short one again":    {text: "k = '" + v("q") + "'\npassword = 'pass-1'\nthe pass-1" + pad, value: v("q"), want: m + "\n" + m + "\nthe pass-1" + pad},
		"a name at the end":    {text: "k = '" + v("q") + "'" + pad + "\npassword:\n\n\n", value: v("q")},
		"only a name":          {text: "k = '" + v("q") + "'\nif (token != nil) the password" + pad, value: v("q"), want: m + "\nif (token != nil) the password" + pad},
		"without a report":     {text: "db_password: hunter2hunter2" + pad, want: "db_password: hunter2hunter2" + pad},

		"a shape":                      {text: "a\n`" + "Authorization" + ": Bearer " + v("q") + "`를 보낸다\nb " + v("q") + ", node_secret" + pad, want: "a\n" + m + "\n" + m + pad},
		"a shape in a guide":           {text: "The token is a word\n`password: true`면 401\n" + "Authorization" + ": Bearer " + v("q") + pad, want: "The token is a word\n" + m + "\n" + m + pad},
		"a shape that ends a sentence": {text: "Send " + "Authorization" + ": Bearer " + v("q") + ".\nuse " + v("q") + pad, want: m + "\n" + m + pad},
		"a shape with a place":         {text: "a\n" + "Authorization" + ": Bearer <your-token>\nb" + pad, want: "a\n" + m + "\nb" + pad},
		"a shape in doubt":             {text: "a\n" + "Authorization" + ": Bearer abc!defghijk\nb" + pad},
		"a shape of two parts":         {text: "a\n" + "Authorization" + ": Bearer administrator@hunter2024\nlogin('hunter2024')" + pad},
		"a shape on two":               {text: "a\npass" + "word =\n  '" + v("q") + "'\nb" + pad},
		"a shape that goes on":         {text: "a\npass" + "word = '" + v("q") + "' \\\n  '" + v("r") + "'\nb" + pad},
		"a key":                        {text: "a\n" + begin + "\n" + v("q") + "\nQq==\n" + end + "\nb " + v("q") + pad, want: "a\n" + m + "\n" + m + "\n" + m + "\n" + m + "\n" + m + pad},
		"a key in one line":            {text: "a\n\"key\": \"" + begin + "\\n" + v("q") + "\\n" + end + "\"\nb " + v("q") + pad, want: "a\n" + m + "\n" + m + pad},
		"a key in a comment":           {text: "a\n// " + begin + "\n// " + v("q") + "\n// " + end + "\nb " + v("q") + pad, want: "a\n" + m + "\n" + m + "\n" + m + "\n" + m + pad},
		"a key without end":            {text: "a" + pad + "\n" + begin + "\n" + v("q"), want: "a" + pad + "\n" + m + "\n" + m},
		"two on one line":              {text: "s" + "k-" + v("q") + " g" + "hp_" + v("r") + "\nx g" + "hp_" + v("r") + "_" + pad, want: m + "\n" + m + pad},
		"a key in statements":          {text: "a\nk = \"" + begin + "\"\n" + v("q") + "\nk += \"" + v("r") + "\"\n" + end + "\nb " + v("r") + pad},
		"only a key":                   {text: begin + "\n" + v("q") + "\n" + end + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			var reported []Report
			if c.value != "" {
				reported = []Report{at(c.text, c.value, c.before)}
			}
			if got := shownText(c.text, reported, c.known...); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
	text := "a\nk = " + v("q") + "\nb" + pad
	sure := at(text, v("q"), 0)
	for name, change := range map[string]func(r *Report){
		"no such line":          func(r *Report) { r.First, r.Last = 90, 90 },
		"past the last line":    func(r *Report) { r.Last = 90 },
		"before the first line": func(r *Report) { r.First = 0 },
		"another line":          func(r *Report) { r.First, r.Last = 3, 3 },
		"goes past its line":    func(r *Report) { r.End += 2 },
		"starts before it":      func(r *Report) { r.Start -= 6 },
		"backwards":             func(r *Report) { r.End = r.Start - 1 },
		"empty":                 func(r *Report) { r.End = r.Start },
		"before the text":       func(r *Report) { r.Start = -1 },
		"past the text":         func(r *Report) { r.End = len(text) + 1 },
	} {
		r := sure
		if change(&r); shownText(text, []Report{r}) != "" {
			t.Errorf("%s is shown", name)
		}
	}
	if shownText(text, []Report{sure}) == "" {
		t.Error("the report itself hides everything")
	}
}

// Whatever the value and the text around it, no line that is shown holds it or
// a part of it, and what is left has no credential's shape.
func FuzzHideKeepsNoValue(f *testing.F) {
	f.Add("a\nb\n", "c\nd", "Zq97w7w7w7w7w", uint8(0))
	f.Add("\r\n", "\n\n\"", "sunshine", uint8(1))
	f.Add("-----BEGIN PRIVATE", " KEY-----\nx", "correct horse battery", uint8(2))
	f.Add("a\nb\n", "administrator", "administrator:hunter2024", uint8(3))
	f.Fuzz(func(t *testing.T, before, after, value string, form uint8) {
		if value == "" {
			return
		}
		line := [][2]string{{"k = \"", "\""}, {"k: ", ""}, {"x://u:", "@h"}, {"url=\"https://x9.example.test/\", k=\"", "\""}}[form%4]
		text := before + "\n" + line[0] + value + line[1] + "\n" + after + " " + value + "\nend\n"
		start := len(before) + 1 + len(line[0])
		starts := lineStarts(Split(text))
		first, last := lineAt(starts, start), lineAt(starts, start+len(value)-1)
		hidden, ok := Hide(text, []Report{{first, last, start, start + len(value)}}, nil)
		if !ok {
			return
		}
		lines := Split(text)
		for n := range hidden {
			lines[n-1] = credshape.Masked
		}
		rest := strings.Join(lines, "\n")
		if !hidden[first] || !hidden[last] || credshape.Credential([]byte(rest)) || name.MatchString(rest) {
			t.Fatalf("%v of %q", hidden, text)
		}
		for part := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ':' || r == '@' || r == '\n' }) {
			if part = strings.Trim(part, " \t\r\"'`"); len(part) >= minValue && strings.Contains(rest, part) {
				t.Fatalf("%q is shown of %q", part, text)
			}
		}
	})
}

func TestReplacerTakesTheLongestValueFirst(t *testing.T) {
	var values []string
	for i := range 40 {
		values = append(values, "value-"+strconv.Itoa(i)+"-of-many")
	}
	values = append(values, "value-1-of-many-more", " in a line")
	if got := Replacer(values).Replace("value-1-of-many-more value-39-of-many in a line"); got != "[REDACTED] [REDACTED] [REDACTED]" {
		t.Error(got)
	}
}
