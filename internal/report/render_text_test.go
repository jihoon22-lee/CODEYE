package report

import (
	"strings"
	"testing"
)

func TestPlainTextPreservesEscaping(t *testing.T) {
	for _, tt := range []struct{ input, line, md string }{
		{"", "", ""},
		{"가\r\n나\r\n\t\x00\x7f\u2028\u2029끝", "가 나      끝", "가 나      끝"},
		{"<a&b> | [x]", "<a&b> | [x]", "&lt;a&amp;b&gt; \\| \\[x\\]"},
		{"\xfe\xff🙂\uFFFD", "��🙂�", "��🙂�"},
		{"a\r\r\nb", "a  b", "a  b"},
	} {
		if oneLine(tt.input) != tt.line || mdText(tt.input) != tt.md {
			t.Errorf("%q: %q / %q", tt.input, oneLine(tt.input), mdText(tt.input))
		}
	}
	for _, r := range "\\`*_{}[]()#+-!|~:.\"'=$%^" {
		if got := mdText(string(r)); got != "\\"+string(r) {
			t.Errorf("%c: %q", r, got)
		}
	}
}

func TestPlainTextWithoutChangesDoesNotAllocate(t *testing.T) {
	text := strings.Repeat("처리 결과 reported ", 1000)
	if n := testing.AllocsPerRun(10, func() {
		if oneLine(text) != text || mdText(text) != text {
			t.Fatal("changed text")
		}
	}); n != 0 {
		t.Errorf("allocated %v times", n)
	}
}

func TestStoredDecodeRequiresOneKnownDocument(t *testing.T) {
	for _, bad := range []string{`{"unknown":false}`, `{} {}`, `{} trailing`, `{"project":{"bad":true}}`, `{`} {
		if _, err := Decode([]byte(bad)); err != ErrNotDocument {
			t.Errorf("accepted %q: %v", bad, err)
		}
	}
	if _, err := Decode([]byte(" {} \t\r\n")); err != nil {
		t.Fatal(err)
	}
}
