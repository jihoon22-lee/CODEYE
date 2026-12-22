package stages

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const (
	// maxReadFile is the largest file the read tools open.
	maxReadFile = 4 << 20
	// minSecret is the shortest found value that is masked: a shorter one
	// would hide ordinary words.
	minSecret = 8
)

// snapshotFiles are the project's files as they were received: what the read
// tools show and what a location has to point at. A file is shown with the
// values the secrets analysis found and everything shaped like a credential
// masked, line by line, so that line numbers stay the file's own.
type snapshotFiles struct {
	dir     string
	digest  string
	entries map[string]source.Entry
	paths   []string
	dirs    map[string]bool

	mu      sync.Mutex
	secrets []string
	counts  map[string]int
}

var (
	_ explore.Source = (*snapshotFiles)(nil)
	_ guide.Files    = lineCounts{}
)

func newSnapshotFiles(s source.Snapshot) *snapshotFiles {
	f := &snapshotFiles{dir: s.SnapshotDir, digest: s.Digest, entries: map[string]source.Entry{}, dirs: map[string]bool{".": true}, counts: map[string]int{}}
	for _, e := range s.Manifest.Entries {
		f.entries[e.Path] = e
		if e.ExcludedReason != "" || e.Kind != "file" && e.Kind != "lfs_pointer" {
			continue
		}
		f.paths = append(f.paths, e.Path)
		for d := path.Dir(e.Path); d != "."; d = path.Dir(d) {
			f.dirs[d] = true
		}
	}
	slices.Sort(f.paths)
	return f
}

// original reports a file of the snapshot the working copy started with.
func (f *snapshotFiles) original(p string) bool {
	_, ok := slices.BinarySearch(f.paths, p)
	return ok
}

// sha is the content hash of a file of the snapshot.
func (f *snapshotFiles) sha(p string) (string, bool) {
	if e := f.entries[p]; f.original(p) && e.SHA256 != "" {
		return e.SHA256, true
	}
	return "", false
}

// hide adds values to mask in what the read tools show.
func (f *snapshotFiles) hide(values []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range values {
		for line := range strings.Lines(v) {
			if line = strings.TrimSpace(line); len(line) >= minSecret && !slices.Contains(f.secrets, line) {
				f.secrets = append(f.secrets, line)
			}
		}
	}
	// A value that contains another goes first.
	slices.SortFunc(f.secrets, func(a, b string) int { return len(b) - len(a) })
}

func (f *snapshotFiles) Files() []explore.File {
	out := make([]explore.File, 0, len(f.paths))
	for _, p := range f.paths {
		if e := f.entries[p]; e.Size != nil {
			out = append(out, explore.File{Path: p, Size: *e.Size})
		}
	}
	return out
}

func (f *snapshotFiles) Lines(p string) ([]string, string, error) {
	lines, refusal, err := f.text(p)
	if refusal != "" || err != nil {
		return nil, refusal, err
	}
	f.mu.Lock()
	secrets := f.secrets
	f.mu.Unlock()
	return maskLines(lines, secrets), "", nil
}

// EvidenceID names a range of one file of one snapshot.
func (f *snapshotFiles) EvidenceID(p string, start, end int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%s\n%s\n%d-%d", f.digest, p, f.entries[p].SHA256, start, end))
	return "L" + hex.EncodeToString(sum[:8])
}

// text is a file's lines as they are, or why it is not shown. An error is a
// snapshot that is not what its manifest says.
func (f *snapshotFiles) text(p string) ([]string, string, error) {
	e, ok := f.entries[p]
	switch {
	case !ok:
		return nil, explore.RefuseNotInSnapshot, nil
	case e.Kind == "symlink":
		return nil, explore.RefuseSymlink, nil
	case e.ExcludedReason != "":
		return nil, explore.RefuseExcluded, nil
	case e.Kind != "file" || e.Size == nil || e.SHA256 == "":
		return nil, explore.RefuseUnreadable, nil
	case *e.Size > maxReadFile:
		return nil, explore.RefuseTooLarge, nil
	}
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(p))
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	b, err := io.ReadAll(io.LimitReader(file, *e.Size+1))
	if err != nil {
		return nil, "", err
	}
	if sum := sha256.Sum256(b); int64(len(b)) != *e.Size || hex.EncodeToString(sum[:]) != e.SHA256 {
		return nil, "", errors.New("a file of the snapshot differs from its manifest")
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, explore.RefuseUnreadable, nil
	}
	return strings.Split(string(b), "\n"), "", nil
}

// lineCounts are the snapshot's files as the rules of a location see them.
type lineCounts struct{ f *snapshotFiles }

func (l lineCounts) Lines(p string) (int, bool) {
	l.f.mu.Lock()
	n, ok := l.f.counts[p]
	l.f.mu.Unlock()
	if ok {
		return n, true
	}
	lines, refusal, err := l.f.text(p)
	if refusal != "" || err != nil {
		return 0, false
	}
	n = len(lines)
	if lines[n-1] == "" {
		n--
	}
	l.f.mu.Lock()
	l.f.counts[p] = n
	l.f.mu.Unlock()
	return n, true
}

func (l lineCounts) Dir(p string) bool { return l.f.dirs[p] }

var (
	keyBegin = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	keyEnd   = regexp.MustCompile(`-----END [A-Z ]*PRIVATE KEY-----`)
)

// maskLines hides secrets and credential-like text without moving a line.
func maskLines(lines, secrets []string) []string {
	out := make([]string, len(lines))
	inKey := false
	for i, line := range lines {
		begin, end := keyBegin.FindStringIndex(line), keyEnd.FindStringIndex(line)
		switch {
		case begin != nil && end == nil:
			inKey, line = true, line[:begin[1]]
		case inKey && end != nil:
			inKey, line = false, line[end[0]:]
		case inKey:
			line = credshape.Masked
		}
		for _, v := range secrets {
			line = strings.ReplaceAll(line, v, credshape.Masked)
		}
		out[i] = string(credshape.Mask([]byte(line)))
	}
	return out
}

// foundSecrets are the values the secrets analysis pointed at. Its document
// holds a rule and a place, never the value, so each is read from the
// snapshot. A place whose value cannot be told gives its whole lines.
func (f *snapshotFiles) foundSecrets(d obsdoc.Document) []string {
	var out []string
	for _, o := range d.Observations {
		if o.Location == nil {
			continue
		}
		lines, refusal, err := f.text(o.Location.Path)
		if refusal != "" || err != nil || o.Location.StartLine < 1 || o.Location.EndLine > len(lines) || o.Location.EndLine < o.Location.StartLine {
			continue
		}
		at := lines[o.Location.StartLine-1 : o.Location.EndLine]
		if len(at) > 1 {
			out = append(out, strings.Join(at, "\n"))
			continue
		}
		part := at[0]
		if from, to := column(part, o.Location.StartCol, o.Location.ColumnUnit), column(part, o.Location.EndCol, o.Location.ColumnUnit); from >= 0 && to > from {
			part = part[from:to]
		}
		if v := valueIn(part); len(v) >= minSecret {
			out = append(out, v)
		} else if v = valueIn(at[0]); len(v) >= minSecret {
			out = append(out, v)
		} else {
			out = append(out, strings.TrimSpace(at[0]))
		}
	}
	return out
}

// column is the byte offset of a 1-based column, or -1.
func column(line string, col int, unit string) int {
	if col < 1 {
		return -1
	}
	if unit == "byte" {
		if col-1 > len(line) {
			return -1
		}
		return col - 1
	}
	n := 1
	for i, r := range line {
		if n >= col {
			return i
		}
		n++
		if unit == "utf16" && r > 0xffff {
			n++
		}
	}
	return len(line)
}

var quoted = regexp.MustCompile("\"([^\"]+)\"|'([^']+)'|`([^`]+)`")

// valueIn is the value of an assignment as a detection's text shows it: what
// stands in the last quotes, or after the last = or :.
func valueIn(s string) string {
	if all := quoted.FindAllStringSubmatch(s, -1); len(all) > 0 {
		return strings.TrimSpace(strings.Join(all[len(all)-1][1:], ""))
	}
	if i := strings.LastIndexAny(strings.TrimRight(s, "= \t\r"), "=:"); i >= 0 && len(strings.TrimSpace(s[i+1:])) >= minSecret {
		s = s[i+1:]
	}
	return strings.Trim(s, "\"'`,; \t\r")
}
