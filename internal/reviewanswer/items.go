package reviewanswer

import (
	"fmt"
	"regexp"
	"strings"
)

// The final-text items of a direct review session: used only when a session
// submitted nothing through the tool (docs/REVIEW.md#검토-경로-답-읽기). An
// item is never a candidate by itself; the worker counts them.

var (
	// A numbered markdown heading: "## 3. title", "### 결함 3 — title",
	// "## **#3)** title" (up to six non-digit characters before the number).
	itemHeading = regexp.MustCompile(`^(#{1,6})[` + space + `]*(?:\*\*)?[` + space + `]*(?:[^` + digit + space + `#*]{0,6}[` + space + `]*)?#?(` + digit + `+)[` + space + `]*[.):]?`)
	// A bold numbered line: "**3. title**", "**결함 3: title**".
	itemBold = regexp.MustCompile(`^\*\*[` + space + `]*(?:[^` + digit + space + `*]{0,6}[` + space + `]*)?#?(` + digit + `+)[` + space + `]*[.):]`)
	// An unindented numbered line: "3. title", "3) title".
	itemPlain = regexp.MustCompile(`^(` + digit + `+)[.)][` + space + `]`)
	// Any markdown heading.
	anyHeading = regexp.MustCompile(`^(#{1,6})[` + space + `]`)
)

// Item schemes: which kind of numbered line split the text.
const (
	SchemeHeading = "heading"
	SchemeBold    = "bold"
	SchemePlain   = "plain"
)

// Item is one top-level numbered item of a session's final text.
type Item struct {
	// Number is the item's number; Text the item's lines (first line
	// included) without surrounding spaces; FirstLine its first line as
	// written.
	Number    int
	Text      string
	FirstLine string
	// Title is the first line without numbering and markdown; Claim the
	// item's remaining text verbatim; Evidence the text from the first line
	// that labels evidence (근거, 증거, 판단 근거, evidence within its first 40
	// characters) to the item's end, "" if none.
	Title, Claim, Evidence string
	// Citations are the path:line citations of the item in order;
	// LineWordLocations the locations written with a line word
	// ("`path` 줄 N~M", "path (N행)"), kept apart.
	Citations         []Citation
	LineWordLocations []Citation
}

// Items is a final text split into its numbered items: Scheme is the kind
// of numbered line used ("" when none), Notes say what was not split (a
// later sequence restarting at 1, or no sequence at all).
type Items struct {
	Scheme string
	Items  []Item
	Notes  []string
}

type itemStart struct {
	line, num, level int
}

// SplitItems splits a final text into its top-level numbered items:
// numbered markdown headings at the shallowest numbered level first, else
// bold "**N." lines, else unindented "N." / "N)" lines. Of each kind the
// first sequence 1, 2, 3, … is taken (a number out of sequence is skipped);
// a kind whose first numbered line is not 1 gives way to the next kind. An
// item ends at the next item or at an un-numbered heading of the same or a
// higher level (any heading, for bold and plain items). A later sequence
// that restarts at 1 is not split; a note records it.
func SplitItems(text string) Items {
	lines := strings.Split(text, "\n")
	var notes []string
	for _, scheme := range []string{SchemeHeading, SchemeBold, SchemePlain} {
		rx := map[string]*regexp.Regexp{SchemeHeading: itemHeading, SchemeBold: itemBold, SchemePlain: itemPlain}[scheme]
		var starts []itemStart
		for i, l := range lines {
			m := rx.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			if scheme == SchemeHeading {
				starts = append(starts, itemStart{i, number(m[2]), len(m[1])})
			} else {
				starts = append(starts, itemStart{i, number(m[1]), 0})
			}
		}
		if scheme == SchemeHeading && len(starts) > 0 {
			top := starts[0].level
			for _, s := range starts {
				top = min(top, s.level)
			}
			kept := starts[:0]
			for _, s := range starts {
				if s.level == top {
					kept = append(kept, s)
				}
			}
			starts = kept
		}
		if len(starts) == 0 || starts[0].num != 1 {
			continue
		}
		seq := []itemStart{starts[0]}
		for _, s := range starts[1:] {
			if s.num == seq[len(seq)-1].num+1 {
				seq = append(seq, s)
			} else if s.num == 1 {
				notes = append(notes, fmt.Sprintf("another numbered sequence restarts at line %d: %q", s.line+1, runes(lines[s.line], 80)))
				break
			}
		}
		items := make([]Item, 0, len(seq))
		for k, s := range seq {
			end := len(lines)
			if k+1 < len(seq) {
				end = seq[k+1].line
			}
			for j := s.line + 1; j < end; j++ {
				h := anyHeading.FindStringSubmatch(lines[j])
				if h != nil && (scheme != SchemeHeading || len(h[1]) <= s.level) && !rx.MatchString(lines[j]) {
					end = j
					break
				}
			}
			items = append(items, newItem(s.num, strip(strings.Join(lines[s.line:end], "\n")), lines[s.line]))
		}
		return Items{Scheme: scheme, Items: items, Notes: notes}
	}
	return Items{Notes: append(notes, "no numbered sequence starting at 1 found")}
}

func newItem(num int, text, first string) Item {
	it := Item{Number: num, Text: text, FirstLine: first, Title: StripTitle(first)}
	if _, body, ok := strings.Cut(text, "\n"); ok {
		it.Claim = strip(body)
	}
	it.Evidence = evidencePart(it.Claim)
	it.Citations = Citations(text)
	it.LineWordLocations = LineWordLocations(text)
	return it
}

var (
	titleHeading = regexp.MustCompile(`^#{1,6}[` + space + `]*`)
	titleBold    = regexp.MustCompile(`^\*\*[` + space + `]*`)
	titleNumber  = regexp.MustCompile(`^(?:[^` + digit + space + `#*]{0,6}[` + space + `]*)?#?` + digit + `+[` + space + `]*[.):]?[` + space + `]*`)
	titleDash    = regexp.MustCompile(`^[—–\-:·]+[` + space + `]*`)
)

// StripTitle is an item's title: its first line without the heading marks,
// bold marks, the number with its label and punctuation, and leading dashes
// or colons ("## 결함 1 — 제목" → "제목").
func StripTitle(line string) string {
	t := titleHeading.ReplaceAllString(line, "")
	t = titleBold.ReplaceAllString(t, "")
	t = titleNumber.ReplaceAllString(t, "")
	t = strip(strings.ReplaceAll(t, "**", ""))
	return titleDash.ReplaceAllString(t, "")
}

var evidenceLabel = regexp.MustCompile(`(?i)(근거|증거|판단 근거|evidence)`)

// evidencePart is the text from the first line whose first 40 characters
// label evidence to the end of body, "" if no line does.
func evidencePart(body string) string {
	ls := strings.Split(body, "\n")
	for i, l := range ls {
		if evidenceLabel.MatchString(runes(l, 40)) {
			return strip(strings.Join(ls[i:], "\n"))
		}
	}
	return ""
}

// The line-word location form: on one line, a path with an extension,
// followed within 40 characters (no backquote) by 줄/행 N[~M], or by
// N[~M] 줄/행.
var (
	lineWordLocation = regexp.MustCompile("`?([" + pathChar + "]+(?:/[" + pathChar + "]+)*\\.[A-Za-z0-9]+)`?([^`\\n]{0,40}?)(?:(?:줄|행)[" + space + "]*(" + digit + "+)(?:[" + space + "]*[~\\-–—][" + space + "]*(" + digit + "+))?|\\(?(" + digit + "+)(?:[" + space + "]*[~\\-–—][" + space + "]*(" + digit + "+))?[" + space + "]*(?:줄|행))")
	otherFileName    = regexp.MustCompile(`[A-Za-z0-9_\-]+\.[A-Za-z0-9]+`)
)

// lineWordExtensions are the file extensions the line-word form accepts, so
// an identifier like url.pathname is not taken for a file.
var lineWordExtensions = map[string]bool{
	"py": true, "pyi": true, "ts": true, "tsx": true, "js": true, "jsx": true, "mjs": true, "cjs": true, "rs": true, "go": true,
	"java": true, "c": true, "h": true, "cc": true, "cpp": true, "hpp": true, "md": true, "json": true, "jsonc": true,
	"toml": true, "yml": true, "yaml": true, "sh": true, "ps1": true, "txt": true, "html": true, "css": true, "sql": true,
	"cfg": true, "ini": true, "lock": true, "xml": true,
}

// LineWordLocations returns the locations of text written with a line
// word, in order and not made unique: a path followed on its line, within 40
// characters and with no other file name between, by "줄 N", "행 N~M",
// "N줄", "(N행)" and the like. Raw is the match without surrounding spaces.
func LineWordLocations(text string) []Citation {
	var out []Citation
	for _, line := range strings.Split(text, "\n") {
		for _, m := range lineWordLocation.FindAllStringSubmatchIndex(line, -1) {
			if otherFileName.MatchString(line[m[4]:m[5]]) {
				continue
			}
			path := line[m[2]:m[3]]
			if !lineWordExtensions[strings.ToLower(path[strings.LastIndex(path, ".")+1:])] {
				continue
			}
			// Groups 3 and 4: the line word first; groups 5 and 6: the
			// number first.
			g := 6
			if m[g] < 0 {
				g = 10
			}
			c := Citation{Raw: strip(line[m[0]:m[1]]), Path: path, Start: number(line[m[g]:m[g+1]])}
			if m[g+2] >= 0 {
				c.End, c.HasEnd = number(line[m[g+2]:m[g+3]]), true
			}
			out = append(out, c)
		}
	}
	return out
}
