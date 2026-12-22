package sourceview

import (
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Screen is what the results of the secrets analysis keep from a model.
type Screen struct {
	// Withheld are all of the files, Unread the ones among them only because
	// a completed scan that proves its reading (obsdoc.Document.ReadProven)
	// does not list them as processed.
	Withheld, Unread map[string]bool
}

// NewScreen is the screen of the secrets analysis's documents. A document
// that is not a completed scan still withholds what it reports.
func NewScreen(m source.Manifest, scope domain.Scope, docs ...obsdoc.Document) Screen {
	s := Screen{Withheld: map[string]bool{}, Unread: map[string]bool{}}
	for _, d := range docs {
		if d.Analyzer.IsSecrets() {
			s.Withhold(d)
		}
	}
	for _, d := range docs {
		if d.Analyzer.IsSecrets() && Completed(d) {
			s.WithholdUnread(d, m, scope)
		}
	}
	return s
}

// Completed reports a scan that ended well and was read whole.
func Completed(d obsdoc.Document) bool {
	return d.Outcome.TaskStatus == domain.TaskSucceeded && !d.Outcome.PartialParse && d.Parse.OK
}

// Withhold adds every file d reports, and the files it kept from the model
// without reporting there (public values, A158).
func (s Screen) Withhold(d obsdoc.Document) {
	for _, p := range d.WithheldFromModel {
		s.Withheld[p] = true
	}
	for _, o := range d.Observations {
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
	// minValue is the shortest text SecretValues takes for a value.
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

// SecretValues are the texts the secrets analysis's findings point at, for
// masking them in what commands print (space.Config.Secrets). A finding
// names lines, not columns, so the values are what can be one on those
// lines: quoted strings, the right side of an assignment, a URL's password.
// Text that is a plain word or a name is taken only from a line that has
// nothing else. A file that cannot be read gives none.
func SecretValues(snapshotDir string, m source.Manifest, docs ...obsdoc.Document) []string {
	root, err := os.OpenRoot(snapshotDir)
	if err != nil {
		return nil
	}
	defer root.Close()
	entries := map[string]source.Entry{}
	for _, e := range m.Entries {
		if e.Kind == "file" && e.Size != nil {
			entries[e.Path] = e
		}
	}
	files := map[string][]string{}
	var out []string
	for _, d := range docs {
		if !d.Analyzer.IsSecrets() {
			continue
		}
		for _, o := range d.Observations {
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
			from, to := max(o.Location.StartLine, 1), min(max(o.Location.EndLine, o.Location.StartLine), len(lines), o.Location.StartLine+maxValueLines)
			for n := from; n <= to; n++ {
				for _, v := range lineValues(lines[n-1], to > from) {
					if !slices.Contains(out, v) && len(out) < maxValues {
						out = append(out, v)
					}
				}
			}
		}
	}
	return out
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
