package stages

import (
	"os"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
)

// maxCountedFile is the largest file whose lines a location is checked
// against.
const maxCountedFile = 16 << 20

// places are the project's files as they were received: what a location of a
// record has to point at. It knows a file the read tools keep from the
// model as well, because a secret is reported by its place.
type places struct {
	dir     string
	entries map[string]source.Entry
	dirs    map[string]bool

	mu     sync.Mutex
	counts map[string]int
}

var _ guide.Files = (*places)(nil)

func newPlaces(s source.Snapshot) *places {
	f := &places{dir: s.SnapshotDir, entries: map[string]source.Entry{}, dirs: map[string]bool{".": true}, counts: map[string]int{}}
	for _, e := range s.Manifest.Entries {
		if e.ExcludedReason != "" || e.Kind != "file" {
			continue
		}
		f.entries[e.Path] = e
		for d := path.Dir(e.Path); d != "."; d = path.Dir(d) {
			f.dirs[d] = true
		}
	}
	return f
}

// original reports a file the working copy started with.
func (f *places) original(p string) bool { _, ok := f.entries[p]; return ok }

// sha is the content hash of a file of the snapshot.
func (f *places) sha(p string) (string, bool) { e, ok := f.entries[p]; return e.SHA256, ok }

func (f *places) Dir(p string) bool { return f.dirs[p] }

// Lines is how many lines a text file has.
func (f *places) Lines(p string) (int, bool) {
	e, ok := f.entries[p]
	if !ok || e.Size == nil || *e.Size > maxCountedFile {
		return 0, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if n, ok := f.counts[p]; ok {
		return n, n >= 0
	}
	n := -1
	if root, err := os.OpenRoot(f.dir); err == nil {
		defer root.Close()
		if b, err := sourceview.ReadVerified(root, e, maxCountedFile); err == nil && sourceview.IsText(b) {
			n = lineCount(b)
		}
	}
	f.counts[p] = n
	return n, n >= 0
}

// text are the lines of a file of the snapshot, nil when it cannot be read as
// text.
func (f *places) text(p string) []string {
	e, ok := f.entries[p]
	if !ok || e.Size == nil || *e.Size > maxSymbolFile {
		return nil
	}
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	b, err := sourceview.ReadVerified(root, e, maxSymbolFile)
	if err != nil || !sourceview.IsText(b) {
		return nil
	}
	return strings.Split(string(b), "\n")
}

func lineCount(b []byte) int {
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// paths are the files' names, sorted.
func (f *places) paths() []string {
	out := make([]string, 0, len(f.entries))
	for p := range f.entries {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}
