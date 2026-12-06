package report

import (
	"html"
	"strings"
	"testing"
)

// A registered model's name (spaces, ":", "@", "+", "/" and markup-looking
// characters a name may not hold but a stored one could be shown beside)
// renders intact and escaped in Markdown and HTML.
func TestRegisteredModelNameRenders(t *testing.T) {
	r := sliceExample(t)
	const name = "local/vendor/Local LLM:free@2+x"
	r.Coverage.ReviewCalls = []ReviewCall{{Role: "investigate", Model: name, Version: "1.19.6", Outcome: "accepted"}}
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean))
	if !strings.Contains(md, "`"+name+"`") {
		t.Fatalf("markdown lacks the name in a code span")
	}
	html, err := RenderHTML(r, "0", Korean)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unescapeEntities(string(html)), "<code>"+name+"</code>") {
		t.Fatal("html lacks the name in a code element")
	}
	// A hostile name is escaped, not interpreted.
	r.Coverage.ReviewCalls[0].Model = "local/<b>x</b> & y|z"
	html, err = RenderHTML(r, "0", Korean)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(html), "<b>x</b>") || !strings.Contains(unescapeEntities(string(html)), "<code>local/&lt;b&gt;x&lt;/b&gt; &amp; y|z</code>") {
		t.Fatal("html did not escape the name")
	}
	if md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean)); !strings.Contains(md, "y\\|z") {
		t.Fatal("markdown did not escape a table bar")
	}
}

// unescapeEntities decodes numeric references ("&#43;") the template writes
// for "+" and similar characters, leaving the markup escapes alone.
func unescapeEntities(s string) string {
	for _, e := range []string{"&#43;", "&#64;", "&#32;"} {
		s = strings.ReplaceAll(s, e, html.UnescapeString(e))
	}
	return s
}
