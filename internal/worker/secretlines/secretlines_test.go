package secretlines

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// shownText is text as Hide leaves it, "" when it may not be shown.
func shownText(text string, reported []Report, known ...string) string {
	shown, ok := Hide(text, reported, Replacer(known))
	if !ok {
		return ""
	}
	lines := Split(text)
	for n, s := range shown {
		lines[n-1] = s
	}
	return strings.Join(lines, "\n")
}

// at is the report of the first of value in text, on lines before of it and
// its own.
func at(text, value string, before int) Report {
	i := strings.Index(text, value)
	first, last := lineSpan(text, i, i+len(value))
	return Report{First: first - before, Last: last, Start: i, End: i + len(value)}
}

// TC-1846: the lines of a report and the ones with the shape of a credential
// are hidden whole, the value is gone wherever else it stands, and every other
// line stays in its place. A text where that is in doubt is not shown.
func TestHideTakesTheSecretAndLeavesTheLines(t *testing.T) {
	v := func(c string) string { return c + strings.Repeat("7x", 9) }
	begin, end := "-----BEGIN "+"PRIVATE KEY-----", "-----END "+"PRIVATE KEY-----"
	pad := "\none\ntwo\nthree\nfour\nfive\nsix"
	const m = credshape.Masked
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
		"again":               {text: "k: " + v("q") + "\nuse(" + v("q") + ") # " + v("n") + pad, value: v("q"), want: m + "\nuse(" + m + ") # " + v("n") + pad},
		"like a word":         {text: "f(url=\"https://x9.example.test/\", key=\"correct-horse\")\nlogin(\"correct-horse\")" + pad, value: "correct-horse", want: m + "\nlogin(\"" + m + "\")" + pad},
		"with spaces":         {text: "k: a horse and staple\nsay a horse and staple" + pad, value: "a horse and staple"},
		"found in another":    {text: "use(" + v("q") + ")", known: []string{v("q")}, want: "use(" + m + ")"},
		"known and all of it": {text: v("q"), known: []string{v("q")}, want: m},
		"several lines":       {text: "a\n" + v("q") + "\n" + v("r") + "\nb\n" + v("r") + "=" + pad, value: v("q") + "\n" + v("r"), want: "a\n" + m + "\n" + m + "\nb\n" + m + "=" + pad},
		"a user before it":    {text: "curl -u \"admin:" + v("q") + "\" x\nk " + v("q") + pad, value: "admin:" + v("q"), want: m + "\nk " + m + pad},
		"a user elsewhere":    {text: "curl -u \"admin:" + v("q") + "\" x\nadmin" + pad, value: "admin:" + v("q")},
		"a short part":        {text: "curl -u \"administrator:hunter2\" x\nlogin('hunter2')" + pad, value: "administrator:hunter2"},
		"half of the text":    {text: "a\nk=" + v("q"), value: v("q"), want: "a\n" + m},
		"most of the text":    {text: "\nk=" + v("q"), value: v("q")},
		"too short":           {text: "f(url=\"https://x9.example.test/\", key=\"s3cr3t\")\nlogin(\"s3cr3t\")" + pad, value: "s3cr3t"},

		"goes on":              {text: "k = \"" + v("q") + "\" \\\n  \"" + v("r") + "\"\nb" + pad, value: v("q")},
		"goes on like a word":  {text: "k = \"" + v("q") + "\" +\n  \"horsestaple\"\nb" + pad, value: v("q")},
		"began before":         {text: "k = (\n  \"" + v("r") + "\"\n  \"" + v("q") + "\"\n)" + pad, value: v("q")},
		"a rule beside it":     {text: "==========\nk = \"" + v("q") + "\"\n----------" + pad, value: v("q"), want: "==========\n" + m + "\n----------" + pad},
		"a password elsewhere": {text: "k = '" + v("q") + "'\npassword: sunshine" + pad, value: v("q")},
		"a second on its line": {text: "k = '" + v("q") + "'\ntoken_name: get(x), password: sunshine" + pad, value: v("q")},
		"a second beside it":   {text: "k = '" + v("q") + "', password = 'sunshine'\nlogin('sunshine')" + pad, value: v("q")},
		"a quoted name":        {text: "k = '" + v("q") + "'\n{\"db_password\": \"sun.shine(1)\"}" + pad, value: v("q")},
		"a variable":           {text: "k = '" + v("q") + "'\ntoken = other" + pad, value: v("q")},
		"no password at all": {text: "k = '" + v("q") + "'\ntoken = get(x)\nsecret := os.Getenv(\"S\")\nPassword: \"\",\npassword:\ntoken = nil\nsecret = '" + v("q") + "'\nsecrets: {" + pad, value: v("q"),
			want: m + "\ntoken = get(x)\nsecret := os.Getenv(\"S\")\nPassword: \"\",\npassword:\ntoken = nil\nsecret = '" + m + "'\nsecrets: {" + pad},
		"without a report": {text: "db_password: hunter2hunter2" + pad, want: "db_password: hunter2hunter2" + pad},

		"a shape":              {text: "a\n`" + "Authorization" + ": Bearer " + v("q") + "`를 보낸다\nb " + v("q") + ", node_secret" + pad, want: "a\n" + m + "\nb " + m + ", node_secret" + pad},
		"a shape with a place": {text: "a\n" + "Authorization" + ": Bearer <your-token>\nb" + pad, want: "a\n" + m + "\nb" + pad},
		"a shape in doubt":     {text: "a\n" + "Authorization" + ": Bearer abc!defghijk\nb" + pad},
		"a shape on two":       {text: "a\npass" + "word =\n  '" + v("q") + "'\nb" + pad, want: "a\n" + m + "\n" + m + "\nb" + pad},
		"a shape that goes on": {text: "a\npass" + "word = '" + v("q") + "' \\\n  '" + v("r") + "'\nb" + pad},
		"a key":                {text: "a\n" + begin + "\n" + v("q") + "\nQq==\n" + end + "\nb " + v("q") + pad, want: "a\n" + m + "\n" + m + "\n" + m + "\n" + m + "\nb " + m + pad},
		"a key in one line":    {text: "a\n\"key\": \"" + begin + "\\n" + v("q") + "\\n" + end + "\"\nb " + v("q") + pad, want: "a\n" + m + "\nb " + m + pad},
		"a key without end":    {text: "a" + pad + "\n" + begin + "\n" + v("q"), want: "a" + pad + "\n" + m + "\n" + m},
		"two on one line":      {text: "s" + "k-" + v("q") + " g" + "hp_" + v("r") + "\nx g" + "hp_" + v("r") + "_" + pad, want: m + "\n" + m + pad},
		"only a key":           {text: begin + "\n" + v("q") + "\n" + end + "\n"},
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

// Whatever the value and the text around it, no line of the rest holds it, no
// line is lost and what is left has no credential's shape.
func FuzzHideKeepsNoValue(f *testing.F) {
	f.Add("a\nb\n", "c\nd", "Zq97w7w7w7w7w", uint8(0))
	f.Add("\r\n", "\n\n\"", "sunshine", uint8(1))
	f.Add("-----BEGIN PRIVATE", " KEY-----\nx", "correct horse battery", uint8(2))
	f.Add("a\nb\n", "admin", "admin:hunter2", uint8(3))
	f.Fuzz(func(t *testing.T, before, after, value string, form uint8) {
		if value = strings.TrimSpace(value); value == "" || strings.Contains(credshape.Masked, value) {
			return
		}
		line := [][2]string{{"k = \"", "\""}, {"k: ", ""}, {"x://u:", "@h"}, {"url=\"https://x9.example.test/\", k=\"", "\""}}[form%4]
		text := before + "\n" + line[0] + value + line[1] + "\n" + after + " " + value + "\nend\n"
		start := len(before) + 1 + len(line[0])
		first, last := lineSpan(text, start, start+len(value))
		got := shownText(text, []Report{{first, last, start, start + len(value)}})
		if got == "" {
			return
		}
		if len(Split(text)) != strings.Count(got, "\n")+1 || credshape.Credential([]byte(got)) {
			t.Fatalf("%q of %q", got, text)
		}
		for part := range strings.Lines(escapes.Replace(value)) {
			if part = strings.TrimSpace(part); len(part) >= minValue && strings.Contains(got, part) {
				t.Fatalf("%q holds %q of %q", got, part, text)
			}
		}
	})
}

func TestReplacerTakesTheLongestValueFirst(t *testing.T) {
	var values []string
	for i := range 40 {
		values = append(values, "value-"+strconv.Itoa(i)+"-of-many")
	}
	values = append(values, "short", "value-1-of-many-more", "first-line-1\nsecond-line-2")
	if got := Replacer(values).Replace("value-1-of-many-more value-39-of-many short second-line-2"); got != "[REDACTED] [REDACTED] short [REDACTED]" {
		t.Error(got)
	}
}
