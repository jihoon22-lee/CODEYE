package reviewanswer

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// testdata/measured-rules.json holds inputs and the results the parser the
// review-path texts were measured with gave for them (its outputs, not hand
// written): question counts, conclusions, citations, line-word locations,
// titles, numbered items and the suffix rule.
type measuredCitation struct {
	Raw   string `json:"raw"`
	Path  string `json:"path"`
	Start int    `json:"start"`
	End   *int   `json:"end"`
}

type measuredItem struct {
	Num       int                `json:"num"`
	Text      string             `json:"text"`
	FirstLine string             `json:"first_line"`
	Title     string             `json:"title"`
	Claim     string             `json:"claim"`
	Evidence  string             `json:"evidence"`
	Citations []measuredCitation `json:"citations"`
	LineWord  []measuredCitation `json:"line_word"`
}

type measured struct {
	Questions []struct {
		Text  string `json:"text"`
		Count int    `json:"count"`
	} `json:"questions"`
	Outcomes []struct {
		Text    string  `json:"text"`
		Outcome *string `json:"outcome"`
	} `json:"outcomes"`
	Citations []struct {
		Text      string             `json:"text"`
		Citations []measuredCitation `json:"citations"`
	} `json:"citations"`
	LineWord []struct {
		Text      string             `json:"text"`
		Locations []measuredCitation `json:"locations"`
	} `json:"line_word"`
	Titles []struct {
		Line  string `json:"line"`
		Title string `json:"title"`
	} `json:"titles"`
	Items []struct {
		Text   string         `json:"text"`
		Scheme *string        `json:"scheme"`
		Notes  []string       `json:"notes"`
		Items  []measuredItem `json:"items"`
	} `json:"items"`
	Suffix []struct {
		Path       string   `json:"path"`
		Candidates []string `json:"candidates"`
		Matches    []string `json:"matches"`
	} `json:"suffix"`
}

func loadMeasured(t *testing.T) measured {
	t.Helper()
	b, err := os.ReadFile("testdata/measured-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var m measured
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func asMeasured(cs []Citation) []measuredCitation {
	out := []measuredCitation{}
	for _, c := range cs {
		mc := measuredCitation{Raw: c.Raw, Path: c.Path, Start: c.Start}
		if c.HasEnd {
			end := c.End
			mc.End = &end
		}
		out = append(out, mc)
	}
	return out
}

func orEmpty(cs []measuredCitation) []measuredCitation {
	if cs == nil {
		return []measuredCitation{}
	}
	return cs
}

// TC-1542: question lines are counted as measured (decoration, full-width
// colon and digits, a number on the next line), and no question line is
// detectable as zero; the start file of each question is read.
func TestQuestions(t *testing.T) {
	for _, c := range loadMeasured(t).Questions {
		if got := QuestionCount(c.Text); got != c.Count || len(Questions(c.Text)) != c.Count {
			t.Errorf("%q: %d questions, measured %d", c.Text, got, c.Count)
		}
	}
	got := Questions("**질문 1:** 값은 어디에 저장되나?\n- 시작 파일: `a/b.py`\n질문 2： 누가 검사하나?\n질문 3: 셋째\n시작 파일: c.go\n시작 파일: d.go")
	want := []Question{{1, "값은 어디에 저장되나?", "a/b.py"}, {2, "누가 검사하나?", ""}, {3, "셋째", "c.go"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if QuestionCount("질문은 다음과 같다.\n1. 값은?") != 0 || Questions("") != nil && len(Questions("")) != 0 {
		t.Fatal("a text without question lines")
	}
}

// TC-1640: a digit run an int cannot hold is -1, never a wrapped value
// that looks like a line or question number; leading zeros keep the value.
func TestNumberDoesNotWrap(t *testing.T) {
	for in, want := range map[string]int{"0": 0, "0005": 5, "１２": 12, "9223372036854775807": 9223372036854775807,
		"9223372036854775808": -1, "18446744073709551618": -1, "00000000000000000000000000007": 7} {
		if got := number(in); got != want {
			t.Errorf("number(%q) = %d, want %d", in, got, want)
		}
	}
	if q := Questions("질문 18446744073709551618: 긴 번호"); len(q) != 1 || q[0].Number != -1 {
		t.Fatalf("question %+v", q)
	}
	if c := Citations("a.go:18446744073709551621-18446744073709551622"); len(c) != 1 || c[0].Start != -1 || c[0].End != -1 {
		t.Fatalf("citation %+v", c)
	}
	if it := SplitItems("1. first a.go:3\n18446744073709551618. wrapped\n2. second").Items; len(it) != 2 || it[1].FirstLine != "2. second" {
		t.Fatalf("items %+v", it)
	}
}

// TC-1542: the conclusion is the last matching line, in lower case;
// anything else is no conclusion.
func TestOutcome(t *testing.T) {
	for _, c := range loadMeasured(t).Outcomes {
		got, ok := Outcome(c.Text)
		if c.Outcome == nil && ok || c.Outcome != nil && (!ok || got != *c.Outcome) {
			t.Errorf("%q: %q %v, measured %v", c.Text, got, ok, c.Outcome)
		}
	}
}

// TC-1543: citations follow the measured grammar: optional L, the four
// separators, ASCII path characters, "./" removed once, unique by path,
// start and end, and no match that starts inside a run of path characters.
func TestCitations(t *testing.T) {
	for _, c := range loadMeasured(t).Citations {
		if got := asMeasured(Citations(c.Text)); !reflect.DeepEqual(got, orEmpty(c.Citations)) {
			t.Errorf("%q:\n got %+v\nmeasured %+v", c.Text, got, c.Citations)
		}
	}
}

// TC-1543: the suffix rule takes the one candidate that equals the cited
// path or ends with "/" and it, after leading "/" are removed.
func TestResolveSuffix(t *testing.T) {
	for _, c := range loadMeasured(t).Suffix {
		match, result, n := ResolveSuffix(c.Path, c.Candidates)
		switch len(c.Matches) {
		case 0:
			if result != SuffixNone || match != "" || n != 0 {
				t.Errorf("%s: %s %s", c.Path, match, result)
			}
		case 1:
			if result != SuffixOne || match != c.Matches[0] || n != 1 {
				t.Errorf("%s: %s %s", c.Path, match, result)
			}
		default:
			if result != SuffixAmbiguous || match != "" || n != len(c.Matches) {
				t.Errorf("%s: %s %s %d", c.Path, match, result, n)
			}
		}
	}
	if _, r, _ := ResolveSuffix("/", []string{"a"}); r != SuffixNone {
		t.Fatal(r)
	}
}

// TC-1543: the line-word form ("path 줄 N~M", "path (N행)") as measured,
// with the extension list and no other file name between path and line
// word.
func TestLineWordLocations(t *testing.T) {
	for _, c := range loadMeasured(t).LineWord {
		if got := asMeasured(LineWordLocations(c.Text)); !reflect.DeepEqual(got, orEmpty(c.Locations)) {
			t.Errorf("%q:\n got %+v\nmeasured %+v", c.Text, got, c.Locations)
		}
	}
}

// TC-1543: a final text splits into its top-level numbered items as
// measured: scheme order, shallowest heading level, first sequence, item
// ends, restart notes, titles, claims, evidence and both location forms.
func TestSplitItems(t *testing.T) {
	m := loadMeasured(t)
	for _, c := range m.Titles {
		if got := StripTitle(c.Line); got != c.Title {
			t.Errorf("%q: title %q, measured %q", c.Line, got, c.Title)
		}
	}
	for _, c := range m.Items {
		got := SplitItems(c.Text)
		scheme := ""
		if c.Scheme != nil {
			scheme = *c.Scheme
		}
		if got.Scheme != scheme || len(got.Notes) != len(c.Notes) {
			t.Errorf("%q: scheme %q notes %q, measured %q %q", c.Text, got.Scheme, got.Notes, scheme, c.Notes)
			continue
		}
		for i, n := range c.Notes {
			// The note quotes the line the way each language quotes a
			// string; the words before the quote are the same.
			head, _, _ := strings.Cut(n, ": ")
			if !strings.HasPrefix(got.Notes[i], head) {
				t.Errorf("%q: note %q, measured %q", c.Text, got.Notes[i], n)
			}
		}
		var rows []measuredItem
		for _, it := range got.Items {
			rows = append(rows, measuredItem{Num: it.Number, Text: it.Text, FirstLine: it.FirstLine, Title: it.Title, Claim: it.Claim,
				Evidence: it.Evidence, Citations: asMeasured(it.Citations), LineWord: asMeasured(it.LineWordLocations)})
		}
		want := c.Items
		for i := range want {
			want[i].Citations, want[i].LineWord = orEmpty(want[i].Citations), orEmpty(want[i].LineWord)
		}
		if len(rows) != len(want) || len(want) > 0 && !reflect.DeepEqual(rows, want) {
			t.Errorf("%q:\n got %+v\nmeasured %+v", c.Text, rows, want)
		}
	}
}
