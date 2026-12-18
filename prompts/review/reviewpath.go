package reviewpack

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The review-path instructions (docs/REVIEW.md#검토-경로-지침): the texts of
// the direct review sessions and of the recheck. pack.yaml lists them under
// review_path in three lists. Each file is sent on its own: no core, role,
// domain or language file is joined to it, so the bytes a call sends are the
// bytes that were measured. They are not roles and do not carry the three
// stage headings (A133).
const (
	// ListDirect holds the texts of a direct review session.
	ListDirect = "direct"
	// ListRecheck holds the texts of the recheck of a model finding.
	ListRecheck = "recheck"
	// ListRecheckStatic holds the texts of the recheck of a static
	// analysis result; steps it shares with ListRecheck name the same files.
	ListRecheckStatic = "recheck_static"
)

// ReviewPathLists are the three lists in pack.yaml order.
var ReviewPathLists = []string{ListDirect, ListRecheck, ListRecheckStatic}

// Text names inside the lists.
const (
	// Direct review: the plain session, the documents-versus-code session,
	// the follow-up after a session's time ran out, and the wrap-up note the
	// tool server appends to every tool result near the session's end.
	TextReview          = "review"
	TextReviewDocs      = "review_docs"
	TextTimeoutFollowup = "timeout_followup"
	TextWrapUp          = "wrapup"
	// Recheck: the question call and its format repair, the answers, the
	// comparison prefixed after a step that hit its limit, the comparison,
	// the conclusion format, the limit follow-up and the parse follow-up.
	TextQuestions    = "questions"
	TextQuestionsFix = "questions_fix"
	TextAnswers      = "answers"
	TextAnswersLimit = "answers_limit"
	TextCompare      = "compare"
	TextFormat       = "format"
	TextLimit        = "limit"
	TextParse        = "parse"
)

var reviewPathNames = map[string][]string{
	ListDirect:        {TextReview, TextReviewDocs, TextTimeoutFollowup, TextWrapUp},
	ListRecheck:       {TextQuestions, TextQuestionsFix, TextAnswers, TextAnswersLimit, TextCompare, TextFormat, TextLimit, TextParse},
	ListRecheckStatic: {TextQuestions, TextQuestionsFix, TextAnswers, TextAnswersLimit, TextCompare, TextFormat, TextLimit, TextParse},
}

// ReviewPathNames returns the text names of one list in pack.yaml order.
func ReviewPathNames(list string) []string {
	return slices.Clone(reviewPathNames[list])
}

// reviewPath reads the review_path section of the embedded pack.yaml:
// list -> name -> file. It refuses a section that does not hold exactly the
// three lists and their names, a file that is not embedded, a file that is
// also a core, role, domain, language, exploration, change or option file,
// and one file listed under two names of the same list.
func reviewPath() (map[string]map[string]string, error) {
	b, err := files.ReadFile("pack.yaml")
	if err != nil {
		return nil, err
	}
	return parseReviewPath(b, func(name string) bool {
		_, err := files.ReadFile(name)
		return err == nil
	})
}

// parseReviewPath is reviewPath over the bytes of a pack.yaml; embedded
// reports whether the pack holds a file.
func parseReviewPath(b []byte, embedded func(string) bool) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	var order []string
	in, list := false, ""
	for s := bufio.NewScanner(bytes.NewReader(b)); s.Scan(); {
		line := s.Text()
		switch {
		case line == "review_path:":
			if in || len(out) > 0 {
				return nil, fmt.Errorf("pack.yaml: review_path repeated")
			}
			in = true
		case !in:
		case strings.HasPrefix(line, "    "):
			k, v, ok := strings.Cut(strings.TrimSpace(line), ": ")
			if list == "" || !ok || strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("pack.yaml: review_path line %q", line)
			}
			if _, dup := out[list][k]; dup {
				return nil, fmt.Errorf("pack.yaml: review_path %s.%s repeated", list, k)
			}
			out[list][k] = strings.TrimSpace(v)
		case strings.HasPrefix(line, "  ") && strings.HasSuffix(line, ":"):
			list = strings.TrimSuffix(strings.TrimSpace(line), ":")
			if _, dup := out[list]; dup {
				return nil, fmt.Errorf("pack.yaml: review_path list %s repeated", list)
			}
			out[list] = map[string]string{}
			order = append(order, list)
		default:
			in = false
		}
	}
	if !slices.Equal(order, ReviewPathLists) {
		return nil, fmt.Errorf("pack.yaml: review_path lists %v, want %v", order, ReviewPathLists)
	}
	reserved := map[string]bool{"pack.yaml": true, "00-core.md": true, "domains.md": true, ExplorationFile: true, ChangeFile: true}
	for _, f := range roleFiles {
		reserved[f] = true
	}
	for _, f := range languageFiles {
		reserved[f] = true
	}
	for _, f := range OptionFiles {
		reserved[f] = true
	}
	for _, list := range ReviewPathLists {
		names := make([]string, 0, len(out[list]))
		seen := map[string]bool{}
		for name, file := range out[list] {
			names = append(names, name)
			if reserved[file] || seen[file] {
				return nil, fmt.Errorf("pack.yaml: review_path %s.%s names %s, which is not a review-path file of its own", list, name, file)
			}
			seen[file] = true
			if !embedded(file) {
				return nil, fmt.Errorf("pack.yaml: review_path %s.%s: %s is not in the pack", list, name, file)
			}
		}
		sort.Strings(names)
		want := ReviewPathNames(list)
		sort.Strings(want)
		if !slices.Equal(names, want) {
			return nil, fmt.Errorf("pack.yaml: review_path %s names %v, want %v", list, names, want)
		}
	}
	return out, nil
}

// ReviewPathFile returns the file name and the exact bytes of one
// review-path text as the pack holds them (each file ends with one line
// feed).
func ReviewPathFile(list, name string) (string, []byte, error) {
	m, err := reviewPath()
	if err != nil {
		return "", nil, err
	}
	file, ok := m[list][name]
	if !ok {
		return "", nil, fmt.Errorf("unknown review-path text %s.%s", list, name)
	}
	b, err := files.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	return file, b, nil
}

// ReviewPathText returns one review-path text as a message: the file's
// bytes without their trailing line feeds, which is the form the texts were
// measured in. Its placeholders are still in it; Fill fills them.
func ReviewPathText(list, name string) (string, error) {
	_, b, err := ReviewPathFile(list, name)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(b), "\n"), nil
}

// The placeholders of the review-path texts.
const (
	// PlaceAreas: the starting areas of a direct review session
	// (RenderAreas).
	PlaceAreas = "areas"
	// PlaceTitle, PlaceClaim, PlaceLocations: the finding a recheck
	// examines; PlaceLocations is RenderLocations.
	PlaceTitle     = "title"
	PlaceClaim     = "claim"
	PlaceLocations = "locations"
	// PlaceFormat: the format text of the same list, as ReviewPathText
	// returns it.
	PlaceFormat = "format"
	// PlaceQuestions: the question call's final answer, verbatim.
	PlaceQuestions = "questions"
	// PlaceComparison: the filled comparison message that the answers-limit
	// text carries after its own sentence (the text writes it as {step3}).
	PlaceComparison = "step3"
	// PlaceTool, PlaceRule, PlaceMessage, PlacePath, PlaceLine: the static
	// analysis result a static recheck examines.
	PlaceTool    = "tool"
	PlaceRule    = "rule"
	PlaceMessage = "message"
	PlacePath    = "path"
	PlaceLine    = "line"
)

var placeholders = []string{PlaceAreas, PlaceTitle, PlaceClaim, PlaceLocations, PlaceFormat, PlaceQuestions, PlaceComparison,
	PlaceTool, PlaceRule, PlaceMessage, PlacePath, PlaceLine}

// Placeholders returns the placeholders text holds, in first-appearance
// order, each once.
func Placeholders(text string) []string {
	type at struct {
		name string
		pos  int
	}
	var found []at
	for _, p := range placeholders {
		if i := strings.Index(text, "{"+p+"}"); i >= 0 {
			found = append(found, at{p, i})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].pos < found[j].pos })
	out := make([]string, len(found))
	for i, f := range found {
		out[i] = f.name
	}
	return out
}

// Fill replaces every placeholder of text by its value in one pass by plain
// replacement: a value is inserted as it is and never scanned again, so a
// claim that itself holds "{format}" stays as written. values must give
// exactly the placeholders text holds; a missing or an extra value is an
// error, so a caller cannot send a text with a placeholder left in it.
func Fill(text string, values map[string]string) (string, error) {
	want := Placeholders(text)
	for _, p := range want {
		if _, ok := values[p]; !ok {
			return "", fmt.Errorf("no value for {%s}", p)
		}
	}
	if len(values) != len(want) {
		for k := range values {
			if !slices.Contains(want, k) {
				return "", fmt.Errorf("the text has no {%s}", k)
			}
		}
	}
	pairs := make([]string, 0, 2*len(want))
	for _, p := range want {
		pairs = append(pairs, "{"+p+"}", values[p])
	}
	return strings.NewReplacer(pairs...).Replace(text), nil
}

// Location is one cited range of a finding: a snapshot path and its first
// and last line (End 0 or equal to Start: one line).
type Location struct {
	Path       string
	Start, End int
}

// RenderLocations renders the {locations} block: one "- path:start-end"
// line per range ("- path:start" for one line), joined by line feeds, in the
// given order. No locations render as the empty string.
func RenderLocations(locs []Location) string {
	lines := make([]string, len(locs))
	for i, l := range locs {
		s := "- " + l.Path + ":" + strconv.Itoa(l.Start)
		if l.End != 0 && l.End != l.Start {
			s += "-" + strconv.Itoa(l.End)
		}
		lines[i] = s
	}
	return strings.Join(lines, "\n")
}

// RenderAreas renders the {areas} value of a direct review session: the
// starting areas in the given order, separated by ", ".
func RenderAreas(areas []string) string {
	return strings.Join(areas, ", ")
}

// ForReviewPath is the pack identity of the review-path texts names of list
// a session sends: Files are pack.yaml and their files, sorted, and Digest
// is computed over them as For computes a role's. Text is empty: each
// message is one text, filled (Fill).
func ForReviewPath(list string, names ...string) (Selection, error) {
	id, version, err := Identity()
	if err != nil {
		return Selection{}, err
	}
	m, err := reviewPath()
	if err != nil {
		return Selection{}, err
	}
	set := []string{"pack.yaml"}
	for _, name := range names {
		file, ok := m[list][name]
		if !ok {
			return Selection{}, fmt.Errorf("unknown review-path text %s.%s", list, name)
		}
		if !slices.Contains(set, file) {
			set = append(set, file)
		}
	}
	sort.Strings(set)
	h := sha256.New()
	for _, name := range set {
		b, err := files.ReadFile(name)
		if err != nil {
			return Selection{}, err
		}
		fmt.Fprintf(h, "%s%c", name, 0)
		h.Write(b)
		h.Write([]byte{0})
	}
	return Selection{ID: id, Version: version, Files: set, Digest: hex.EncodeToString(h.Sum(nil))}, nil
}
