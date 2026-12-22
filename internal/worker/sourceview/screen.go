package sourceview

import (
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/secretlines"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Screen is what the results of the secrets analysis keep from a model.
type Screen struct {
	// Withheld are the files kept from it as a whole, Unread the ones among
	// them only because a completed scan that proves its reading
	// (obsdoc.Document.ReadProven) does not list them as processed.
	Withheld, Unread map[string]bool
	// Reported are the lines hidden in the other files something was
	// reported in.
	Reported map[string][]secretlines.Range
}

// NewScreen is the screen of the secrets analysis's documents. A document
// that is not a completed scan still withholds the files it reports.
func NewScreen(m source.Manifest, scope domain.Scope, docs ...obsdoc.Document) Screen {
	s := Screen{Withheld: map[string]bool{}, Unread: map[string]bool{}, Reported: map[string][]secretlines.Range{}}
	files := map[string]source.Entry{}
	for _, e := range m.Entries {
		files[e.Path] = e
	}
	for _, d := range docs {
		if d.Analyzer.IsSecrets() {
			s.Withhold(d, files)
		}
	}
	for _, d := range docs {
		if d.Analyzer.IsSecrets() && Completed(d) {
			s.WithholdUnread(d, m, scope)
		}
	}
	maps.DeleteFunc(s.Reported, func(p string, _ []secretlines.Range) bool { return s.Withheld[p] })
	return s
}

// Completed reports a scan that ended well and was read whole.
func Completed(d obsdoc.Document) bool {
	return d.Outcome.TaskStatus == domain.TaskSucceeded && !d.Outcome.PartialParse && d.Parse.OK
}

// Withhold adds what d reports: the lines alone when d is a completed scan
// that proves it read the file and says its lines are those of the file
// (A251), and otherwise the whole file, like the files d keeps from the
// model itself.
func (s Screen) Withhold(d obsdoc.Document, files map[string]source.Entry) {
	for _, p := range d.WithheldFromModel {
		s.Withheld[p] = true
	}
	read := map[string]bool{}
	if Completed(d) && d.ReadProven() && d.LinesExact() {
		for _, p := range d.Coverage.ProcessedPaths {
			read[p] = true
		}
	}
	for _, o := range d.Observations {
		if l := o.Location; l != nil && o.Path != nil && *o.Path == l.Path && read[l.Path] && l.BlobSHA256 == files[l.Path].SHA256 {
			s.Reported[l.Path] = append(s.Reported[l.Path], secretlines.Range{Start: l.StartLine, End: max(l.StartLine, l.EndLine)})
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

// maxValues and maxValueLines bound what one analysis gives.
const (
	maxValues     = 2000
	maxValueLines = 200
)

// SecretValues are the texts the secrets analysis's findings point at, for
// masking them in what commands print (space.Config.Secrets) and in the
// files nothing was reported in (secretlines.Values). A file that cannot be
// read gives none.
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
				for _, v := range secretlines.Values(lines[n-1], to > from) {
					if !slices.Contains(out, v) && len(out) < maxValues {
						out = append(out, v)
					}
				}
			}
		}
	}
	return out
}
