package sourceview

import (
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/secretlines"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// View is a snapshot as a model may read it (explore.Source). Its methods
// may be called from several goroutines.
type View struct {
	snapshot source.Snapshot
	screen   Screen
	known    *strings.Replacer
	entries  map[string]source.Entry
	paths    []string // sorted

	mu sync.Mutex
	// content is the verdict on a file's text by path, once it was read.
	content map[string]verdict
}

// verdict is what the gates on its content say of a file: the refusal code,
// or the numbers of the lines hidden for a secret.
type verdict struct {
	refused string
	hidden  map[int]bool
}

// New opens the snapshot for reading. screen is what the secrets analysis
// keeps from a model, secrets are the values it found and hides (SecretValues).
func New(snapshot source.Snapshot, screen Screen, secrets []string) *View {
	v := &View{snapshot: snapshot, screen: screen, known: secretlines.Replacer(secrets), entries: map[string]source.Entry{}, content: map[string]verdict{}}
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
	files, _ := v.SelectFiles(explore.FileFilter{})
	return files
}

// SelectFiles also counts matching files refused on reading their content.
// A filter must never reveal a path withheld before the first read.
func (v *View) SelectFiles(filter explore.FileFilter) ([]explore.File, int) {
	var out []explore.File
	for _, p := range v.paths {
		if e := v.entries[p]; PathRefusal(e, v.screen.Withheld, nil) == "" && filter.Matches(p) {
			out = append(out, explore.File{Path: p, Size: *e.Size})
		}
	}
	// Match patterns outside the lock, then take the list and the count at
	// the same instant. A concurrent read can only move a file between them.
	v.mu.Lock()
	defer v.mu.Unlock()
	n := len(out)
	out = slices.DeleteFunc(out, func(f explore.File) bool { return v.content[f.Path].refused != "" })
	return out, n - len(out)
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
		code := PathRefusal(e, v.screen.Withheld, nil)
		if code == "" {
			code = v.content[p].refused
		}
		if code != "" {
			out[code]++
		}
	}
	return out
}

// Hidden are the numbers of the lines of p that hold a secret: Lines gives
// credshape.Masked for each.
func (v *View) Hidden(p string) map[int]bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.content[p].hidden
}

// Lines returns the text lines of p after every gate, those that hold a secret
// as credshape.Masked (secretlines.Hide), or the refusal code. An error is a failure
// of the snapshot itself.
func (v *View) Lines(p string) ([]string, string, error) {
	e, ok := v.entries[p]
	if !ok {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	if code := PathRefusal(e, v.screen.Withheld, nil); code != "" {
		return nil, code, nil
	}
	v.mu.Lock()
	content, known := v.content[p]
	v.mu.Unlock()
	if content.refused != "" {
		return nil, content.refused, nil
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
		content.hidden, content.refused = screened(b, v.screen.Reported[p], v.known)
		v.mu.Lock()
		v.content[p] = content
		v.mu.Unlock()
		if content.refused != "" {
			return nil, content.refused, nil
		}
	}
	lines := secretlines.Split(string(b))
	for n := range content.hidden {
		lines[n-1] = credshape.Masked
	}
	return lines, "", nil
}
