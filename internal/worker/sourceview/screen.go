package sourceview

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/secretlines"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Found is what the secrets analysis found: its document, and where the values
// of its observations stand as far as it knows (analysis.TaskResult.SecretSpans).
type Found struct {
	Doc   obsdoc.Document
	Spans map[string]analysis.SecretSpan
}

// Screen is what the results of the secrets analysis keep from a model.
type Screen struct {
	// Withheld are the files kept from it as a whole, Unread the ones among
	// them only because a completed scan that proves its reading
	// (obsdoc.Document.ReadProven) does not list them as processed.
	Withheld, Unread map[string]bool
	// Reported are the secrets in the other files, whose lines are hidden.
	Reported map[string][]secretlines.Report
}

// NewScreen is the screen of the secrets analysis's results. A scan that did
// not complete still withholds the files it reports.
func NewScreen(m source.Manifest, scope domain.Scope, found ...Found) Screen {
	s := Screen{Withheld: map[string]bool{}, Unread: map[string]bool{}, Reported: map[string][]secretlines.Report{}}
	files := map[string]source.Entry{}
	for _, e := range m.Entries {
		files[e.Path] = e
	}
	for _, f := range found {
		if f.Doc.Analyzer.IsSecrets() {
			s.Withhold(f, files)
		}
	}
	for _, f := range found {
		if f.Doc.Analyzer.IsSecrets() && Completed(f.Doc) {
			s.WithholdUnread(f.Doc, m, scope)
		}
	}
	maps.DeleteFunc(s.Reported, func(p string, _ []secretlines.Report) bool { return s.Withheld[p] })
	return s
}

// Completed reports a scan that ended well and was read whole.
func Completed(d obsdoc.Document) bool {
	return d.Outcome.TaskStatus == domain.TaskSucceeded && !d.Outcome.PartialParse && d.Parse.OK
}

// Withhold adds what f reports: the secret alone when f is a completed scan
// that proves it read the file and knows where the value stands in it (A251),
// and otherwise the whole file, like the files it keeps from the model
// itself.
func (s Screen) Withhold(f Found, files map[string]source.Entry) {
	for _, p := range f.Doc.WithheldFromModel {
		s.Withheld[p] = true
	}
	read := map[string]bool{}
	if Completed(f.Doc) && f.Doc.ReadProven() {
		for _, p := range f.Doc.Coverage.ProcessedPaths {
			read[p] = true
		}
	}
	for _, o := range f.Doc.Observations {
		v, known := f.Spans[o.ID]
		if l := o.Location; known && l != nil && o.Path != nil && *o.Path == l.Path && read[l.Path] && l.BlobSHA256 == files[l.Path].SHA256 {
			s.Reported[l.Path] = append(s.Reported[l.Path], secretlines.Report{First: l.StartLine, Last: max(l.StartLine, l.EndLine), Start: v.Start, End: v.End})
			continue
		}
		if o.Path != nil {
			s.Withheld[*o.Path] = true
		}
		if o.Location != nil {
			s.Withheld[o.Location.Path] = true
		}
	}
}

// WithholdUnread adds what d, a completed scan that proves its reading, did
// not read: every other non-empty file of the scope is text it did not read
// (a path or content gitleaks skips, a file too long to cut into pieces, a
// budget) and is withheld like a detected one (A117). A document without
// the proof (an earlier node, a stand-in) adds nothing.
func (s Screen) WithholdUnread(d obsdoc.Document, m source.Manifest, scope domain.Scope) {
	if !d.ReadProven() {
		return
	}
	read := map[string]bool{}
	for _, p := range d.Coverage.ProcessedPaths {
		read[p] = true
	}
	for _, e := range m.Entries {
		if e.Kind == "file" && e.ExcludedReason == "" && e.SHA256 != "" && e.Size != nil && *e.Size > 0 &&
			anypack.InScope(e.Path, scope) && !read[e.Path] && !s.Withheld[e.Path] {
			s.Withheld[e.Path], s.Unread[e.Path] = true, true
		}
	}
}

const (
	// minValue is the shortest text lineValues takes for a value.
	minValue = 8
	// maxValues and maxValueLines bound what one analysis gives.
	maxValues     = 2000
	maxValueLines = 200
)

var (
	quoted = regexp.MustCompile("\"((?:[^\"\\\\]|\\\\.)*)\"|'((?:[^'\\\\]|\\\\.)*)'|`([^`]*)`")
	// assigned is the unquoted value of NAME=value, name: value and the like.
	assigned = regexp.MustCompile(`(?:^|[\s,;{(])[\w.\-]+\s*(?:=>|:=|[=:])\s*([^\s"'` + "`" + `,;()]+)`)
	userinfo = regexp.MustCompile(`://[^\s/:@]*:([^\s/@]+)@`)
	bearer   = regexp.MustCompile(`(?i)\b(?:bearer|basic|token)\s+([^\s"']+)`)
	word     = regexp.MustCompile(`^(?:[A-Z][A-Z_\-. ]*|[a-z][a-z_\-. /:]*)$`)
)

// SecretValues are the values the secrets analysis found: masked in what
// commands print and a stage keeps (space.Config.Secrets), and hidden, the ones
// whose lines a reader of other files does not get.
//
// Masked is what can be one on the lines reported, of a file withheld whole
// too: quoted strings, the right side of an assignment, a URL's password. Text
// that is a plain word or a name is taken only from a line that has nothing
// else. A value the analysis knows the place of adds itself and the password in
// it (secretlines.Values), before the others; a user's name that is a word is
// none of them. Hidden is of such a line that value alone: the other
// text of the line is a URL or a number many files have. A file that cannot be
// read gives none.
func SecretValues(snapshotDir string, m source.Manifest, found ...Found) (masked, hidden []string) {
	root, err := os.OpenRoot(snapshotDir)
	if err != nil {
		return nil, nil
	}
	defer root.Close()
	entries := map[string]source.Entry{}
	for _, e := range m.Entries {
		if e.Kind == "file" && e.Size != nil {
			entries[e.Path] = e
		}
	}
	files := map[string][]string{}
	var guessed []string
	add := func(to *[]string, values ...string) {
		for _, v := range values {
			if !slices.Contains(*to, v) && len(*to) < maxValues {
				*to = append(*to, v)
			}
		}
	}
	for _, f := range found {
		if !f.Doc.Analyzer.IsSecrets() {
			continue
		}
		for _, o := range f.Doc.Observations {
			if o.Location == nil {
				continue
			}
			p := o.Location.Path
			lines, read := files[p]
			if e, ok := entries[p]; ok && !read {
				if b, err := ReadVerified(root, e, 4*MaxFileBytes); err == nil && IsText(b) {
					lines = strings.Split(string(b), "\n")
				}
				files[p] = lines
			}
			var known []string
			if v, ok := f.Spans[o.ID]; ok {
				if text := strings.Join(lines, "\n"); v.Start >= 0 && v.Start < v.End && v.End <= len(text) {
					value := text[v.Start:v.End]
					known, _ = secretlines.Values(value)
					user := strings.Trim(value[:max(strings.IndexAny(value, ":@"), 0)], "\"'`")
					known = slices.DeleteFunc(known, func(v string) bool { return v == user && secretlines.Word(v) })
				}
			}
			add(&masked, known...)
			add(&hidden, known...)
			from, to := max(o.Location.StartLine, 1), min(max(o.Location.EndLine, o.Location.StartLine), len(lines), o.Location.StartLine+maxValueLines)
			for n := from; n <= to; n++ {
				values := lineValues(lines[n-1], to > from)
				if add(&guessed, values...); len(known) == 0 {
					add(&hidden, values...)
				}
			}
		}
	}
	add(&masked, guessed...)
	return masked, hidden
}

// lineValues are the possible secrets of one line. The lines of a value of
// several lines (a private key) are values themselves.
func lineValues(line string, several bool) []string {
	var found []string
	add := func(v string) {
		if v = strings.TrimSpace(v); len(v) >= minValue && !slices.Contains(found, v) {
			found = append(found, v)
		}
	}
	rest := quoted.ReplaceAllString(line, `""`)
	for _, m := range quoted.FindAllStringSubmatch(line, -1) {
		add(m[1] + m[2] + m[3])
	}
	for _, m := range assigned.FindAllStringSubmatch(rest, -1) {
		add(m[1])
	}
	for _, re := range []*regexp.Regexp{userinfo, bearer} {
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			add(m[1])
		}
	}
	if several || len(found) == 0 {
		add(line)
	}
	if strong := slices.DeleteFunc(slices.Clone(found), word.MatchString); len(strong) > 0 {
		return strong
	}
	return found
}
