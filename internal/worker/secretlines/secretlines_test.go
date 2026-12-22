package secretlines

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// shownText is text as Hide leaves it, "" when it may not be shown.
func shownText(text string, reported []Range, known ...string) string {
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

// TC-1846: the reported lines and the ones with the shape of a credential are
// hidden whole, the value is gone wherever else it stands, a value that goes
// on in the next line goes with it, and every other line stays in its place.
func TestHideTakesTheSecretAndLeavesTheLines(t *testing.T) {
	v := func(c string) string { return c + strings.Repeat("7x", 9) }
	begin, end := "-----BEGIN "+"PRIVATE KEY-----", "-----END "+"PRIVATE KEY-----"
	pad := "\none\ntwo\nthree\nfour\nfive\nsix"
	const m = credshape.Masked
	for name, c := range map[string]struct {
		text     string
		reported []Range
		known    []string
		want     string
	}{
		"nothing":            {text: "a\nb\n", want: "a\nb"},
		"one line":           {text: "a\nk = \"" + v("q") + "\"\nb" + pad, reported: []Range{{2, 2}}, want: "a\n" + m + "\nb" + pad},
		"the first line":     {text: "k=" + v("q") + pad, reported: []Range{{1, 1}}, want: m + pad},
		"the last line":      {text: "a" + pad + "\nk=" + v("q"), reported: []Range{{8, 8}}, want: "a" + pad + "\n" + m},
		"line ends of both":  {text: "a\r\nk=" + v("q") + "\r\nb\r\n" + pad, reported: []Range{{2, 2}}, want: "a\r\n" + m + "\nb\r\n" + pad},
		"again":              {text: "k: " + v("q") + "\nuse(" + v("q") + ") # " + v("n") + pad, reported: []Range{{1, 1}}, want: m + "\nuse(" + m + ") # " + v("n") + pad},
		"found in another":   {text: "use(" + v("q") + ")", known: []string{v("q")}, want: "use(" + m + ")"},
		"several lines":      {text: "a\n" + v("q") + "\n" + v("r") + "\nb\n" + v("r") + "=" + pad, reported: []Range{{2, 3}}, want: "a\n" + m + "\n" + m + "\nb\n" + m + "=" + pad},
		"goes on":            {text: "k = \"" + v("q") + "\" \\\n  \"" + v("r") + "\" \\\n  '" + v("s") + "'\nb" + pad, reported: []Range{{1, 1}}, want: m + "\n" + m + "\n" + m + "\nb" + pad},
		"began before":       {text: "k = (\n  \"" + v("q") + "\"\n  \"" + v("r") + "\"\n)" + pad, reported: []Range{{3, 3}}, want: "k = (\n" + m + "\n" + m + "\n)" + pad},
		"a name beside it":   {text: "set(\"Authorization\", \"" + v("q") + "\")\nset(\"Authorization\", x)" + pad, reported: []Range{{1, 1}}, want: m + "\nset(\"Authorization\", x)" + pad},
		"beside a report":    {text: "k = '" + v("q") + "'\ndb_password: hunter2hunter2\nTOKEN_FILE=\"/srv/x9/t\"\ntoken = get_token(x)\nauth('hunter2hunter2')" + pad, reported: []Range{{1, 1}}, want: m + "\n" + m + "\n" + m + "\ntoken = get_token(x)\nauth('" + m + "')" + pad},
		"without a report":   {text: "db_password: hunter2hunter2" + pad, want: "db_password: hunter2hunter2" + pad},
		"a shape":            {text: "a\n`" + "Authorization" + ": Bearer " + v("q") + "`를 보낸다\nb " + v("q") + ", node_secret" + pad, want: "a\n" + m + "\nb " + m + ", node_secret" + pad},
		"a header":           {text: "h(\"X-Token: " + v("q") + "\")\nhead = '" + v("q") + "'" + pad, reported: []Range{{1, 1}}, want: m + "\nhead = '" + m + "'" + pad},
		"a shape on two":     {text: "a\npass" + "word =\n  '" + v("q") + "'\nb" + pad, want: "a\n" + m + "\n" + m + "\nb" + pad},
		"a key":              {text: "a\n" + begin + "\n" + v("q") + "\nQq==\n" + end + "\nb" + pad, want: "a\n" + m + "\n" + m + "\n" + m + "\n" + m + "\nb" + pad},
		"a key in one line":  {text: "a\n\"key\": \"" + begin + "\\n" + v("q") + "\\n" + end + "\"\nb" + pad, want: "a\n" + m + "\nb" + pad},
		"a key without end":  {text: "a" + pad + "\n" + begin + "\n" + v("q"), want: "a" + pad + "\n" + m + "\n" + m},
		"two on one line":    {text: "s" + "k-" + v("q") + " g" + "hp_" + v("r") + "\nx " + v("r") + pad, want: m + "\nx " + v("r") + pad},
		"half of the text":   {text: "a\nk=" + v("q"), reported: []Range{{2, 2}}, want: "a\n" + m},
		"most of the text":   {text: "a\nk=" + v("q") + "\nk=" + v("r"), reported: []Range{{2, 2}, {3, 3}}},
		"only a key":         {text: begin + "\n" + v("q") + "\n" + end + "\n"},
		"no such line":       {text: "a\nb" + pad, reported: []Range{{9, 9}}},
		"past the end":       {text: "k=" + v("q") + pad, reported: []Range{{7, 8}}},
		"before the start":   {text: "k=" + v("q") + pad, reported: []Range{{0, 1}}},
		"an empty line":      {text: "a\n\nk=" + v("q") + pad, reported: []Range{{2, 3}}},
		"nothing to hide":    {text: "a\n{}\nk=" + v("q") + pad, reported: []Range{{2, 2}}},
		"longer than a key":  {text: "k=" + v("q") + strings.Repeat("\nx", 900), reported: []Range{{1, 401}}},
		"backwards":          {text: "a\nk=" + v("q") + pad, reported: []Range{{2, 1}}},
		"a value too short":  {text: "p=1234" + pad, reported: []Range{{1, 1}}},
		"known and too much": {text: v("q"), known: []string{v("q")}, want: m},
	} {
		t.Run(name, func(t *testing.T) {
			if got := shownText(c.text, c.reported, c.known...); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

// Whatever the text around a value, no line of the rest holds it, no line is
// lost and what is left has no credential's shape.
func FuzzHideKeepsNoValue(f *testing.F) {
	f.Add("a\nb\n", "c\nd", uint8(0))
	f.Add("\r\n", "\n\n\"", uint8(1))
	f.Add("-----BEGIN PRIVATE", " KEY-----\nx", uint8(2))
	f.Fuzz(func(t *testing.T, before, after string, form uint8) {
		value := "Zq9" + strings.Repeat("7w", 6)
		line := []string{"k = \"" + value + "\"", "k: " + value, "x://u:" + value + "@h", "Authorization: " + "Bearer " + value}[form%4]
		text := before + "\n" + line + "\n" + after + " " + value + "\nend\n"
		n := 2 + strings.Count(before, "\n")
		got := shownText(text, []Range{{n, n}})
		if got == "" {
			return
		}
		if strings.Contains(got, value) || credshape.Credential([]byte(got)) || len(Split(text)) != strings.Count(got, "\n")+1 {
			t.Fatalf("%q of %q", got, text)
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
