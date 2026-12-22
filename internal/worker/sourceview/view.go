package sourceview

import (
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// View is a snapshot as a model may read it (explore.Source). Its methods
// may be called from several goroutines.
type View struct {
	snapshot source.Snapshot
	withheld map[string]bool
	entries  map[string]source.Entry
	paths    []string // sorted

	mu sync.Mutex
	// content is the verdict on a file's text by path, once it was read.
	content map[string]string
}

// New opens the snapshot for reading. withheld are the files the secrets
// analysis keeps from a model (Screen.Withheld).
func New(snapshot source.Snapshot, withheld map[string]bool) *View {
	v := &View{snapshot: snapshot, withheld: withheld, entries: map[string]source.Entry{}, content: map[string]string{}}
	for _, e := range snapshot.Manifest.Entries {
		if _, twice := v.entries[e.Path]; !twice {
			v.paths = append(v.paths, e.Path)
		}
		v.entries[e.Path] = e
	}
	slices.Sort(v.paths)
	return v
}

// Files are the files a read may serve: every gate on the path passes and
// no read refused the text so far.
func (v *View) Files() []explore.File {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []explore.File
	for _, p := range v.paths {
		if e := v.entries[p]; v.content[p] == "" && PathRefusal(e, v.withheld, nil) == "" {
			out = append(out, explore.File{Path: p, Size: *e.Size})
		}
	}
	return out
}

// Refused counts the files of the snapshot a read does not serve by the
// refusal's code: the project has them and the model should know it does
// not see them.
func (v *View) Refused() map[string]int {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := map[string]int{}
	for _, p := range v.paths {
		e := v.entries[p]
		if e.Kind != "file" && e.Kind != "symlink" {
			continue
		}
		code := PathRefusal(e, v.withheld, nil)
		if code == "" {
			code = v.content[p]
		}
		if code != "" {
			out[code]++
		}
	}
	return out
}

// Lines returns the text lines of p after every gate, or the refusal code.
// An error is a failure of the snapshot itself.
func (v *View) Lines(p string) ([]string, string, error) {
	e, ok := v.entries[p]
	if !ok {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	if code := PathRefusal(e, v.withheld, nil); code != "" {
		return nil, code, nil
	}
	v.mu.Lock()
	code, known := v.content[p]
	v.mu.Unlock()
	if code != "" {
		return nil, code, nil
	}
	root, err := os.OpenRoot(v.snapshot.SnapshotDir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	b, err := ReadVerified(root, e, MaxFileBytes)
	if err != nil {
		return nil, "", err
	}
	if !known {
		// The blob is verified on every read, so its verdict stays.
		code = ContentRefusal(b)
		v.mu.Lock()
		v.content[p] = code
		v.mu.Unlock()
		if code != "" {
			return nil, code, nil
		}
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"), "", nil
}

// EvidenceID is the platform's evidence ID of lines start..end of p.
func (v *View) EvidenceID(p string, start, end int) string {
	return record.ExcerptID(v.snapshot.Digest, p, v.entries[p].SHA256, start, end)
}

var _ explore.Source = (*View)(nil)
