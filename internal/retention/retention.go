// Package retention finds and removes old node data: the snapshot copies
// (data/acquire-*) and attempt workspaces (data/ws-*) an agent leaves in its
// state directory, and the agent directories the service retired on
// re-enrollment (agent.retired-*), and lists the project Go build caches
// no attempt has used since the cutoff. It never touches the journal, the
// node identity, other caches or anything a report is read from. See
// docs/OPERATIONS.md#보존-정리.
package retention

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/gobuildcache"
)

// Kinds of node data entries.
const (
	KindSnapshot     = "snapshot"
	KindWorkspace    = "workspace"
	KindRetiredAgent = "retired_agent"
	// KindGoBuildCache is a project's Go build cache (A105).
	KindGoBuildCache = "go_build_cache"
)

// Why an old directory is kept (Entry.Kept). The rule: a directory the
// scan cannot prove finished with a confirmed cleanup is kept and counted,
// never removed by age alone.
const (
	// KeptInUse: an attempt that has not finished works in it.
	KeptInUse = "in_use"
	// KeptAwaitingOperator: an attempt finished without a confirmed cleanup
	// (its run waits for the operator, who looks at this directory).
	KeptAwaitingOperator = "awaiting_operator"
	// KeptUnknown: the journal does not know the attempt (the journal is
	// missing, or an older agent's compaction dropped the record).
	KeptUnknown = "unknown"
	// KeptUnreadable: the directory or the journal that decides it cannot be
	// read, so its age or its attempts are not known.
	KeptUnreadable = "unreadable"
	// KeptGrace: an operator's confirmation released it, but the confirmation
	// is younger than the retention age (decision A110). It goes once a full
	// period has passed since the confirmation.
	KeptGrace = "grace"
)

// ReleasedOperatorConfirmed (Entry.Released): the directory was protected
// because an attempt finished without a confirmed cleanup, and an operator
// has since confirmed that attempt (decision A110). It is removable by the
// normal rules; the sweep and codeye cleanup say why it is not kept.
const ReleasedOperatorConfirmed = "operator_confirmed"

// ReleasedKey is the sweep report's detail key for the removable entries of
// kind that an operator's confirmation released (e.g.
// workspace_operator_confirmed). Detail keys are at most 40 characters.
func ReleasedKey(kind, reason string) string { return kind + "_" + reason }

// KeptKey is the sweep report's detail key for a kept entry of kind
// (e.g. workspace_kept_unknown).
func KeptKey(kind, reason string) string { return kind + "_kept_" + reason }

// Entry is one old directory: removed by retention unless Kept says why it
// stays.
type Entry struct {
	Kind string `json:"kind"`
	// Path is absolute.
	Path string `json:"path"`
	// ModTime is the newest modification time of the directory and its
	// direct children (a workspace written by a recent attempt is recent).
	ModTime time.Time `json:"modified_at"`
	// Bytes is set by Measure.
	Bytes int64 `json:"bytes"`
	// Incomplete: some entries could not be read (or, within a budget, were
	// not reached) while measuring.
	Incomplete bool `json:"incomplete,omitempty"`
	// Kept is why the entry stays (Kept* constants); empty: it may go.
	Kept string `json:"kept,omitempty"`
	// Released (Released* constants) is why an entry that may go is no longer
	// kept; it does not make the entry go sooner.
	Released string `json:"released,omitempty"`
}

// Split separates the entries that may go from those kept.
func Split(entries []Entry) (removable, kept []Entry) {
	for _, e := range entries {
		if e.Kept != "" {
			kept = append(kept, e)
		} else {
			removable = append(removable, e)
		}
	}
	return removable, kept
}

// Budget bounds a scan and the measuring after it: they stop after Until or
// after Files directory entries have been looked at, and Cut tells that they
// stopped early (what was found so far is returned; the rest waits for the
// next scan). A nil Budget is unbounded (codeye cleanup, which an operator
// runs and watches).
type Budget struct {
	Until time.Time
	Files int
	Cut   bool
}

// spend counts one looked-at entry and reports whether the scan may go on.
func (b *Budget) spend() bool {
	if b == nil {
		return true
	}
	if b.Cut {
		return false
	}
	b.Files--
	if b.Files < 0 || (!b.Until.IsZero() && time.Now().After(b.Until)) {
		b.Cut = true
		return false
	}
	return true
}

// ScanAgent lists the snapshot and workspace directories under an agent
// state directory older than cutoff, unmeasured (see Measure). workspace
// answers, for the attempt ID of a ws-<id> directory, why it stays (a Kept*
// reason) or "" when its attempt finished with a confirmed cleanup; such an
// entry is listed with Kept set so it is counted, and never removed. b
// bounds the scan (nil: unbounded); a directory whose children it did not
// all look at is not listed (not known to be old).
func ScanAgent(stateDir string, cutoff time.Time, workspace func(attemptID string) string, b *Budget) ([]Entry, error) {
	data := filepath.Join(stateDir, "data")
	items, err := os.ReadDir(data)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, it := range items {
		if !b.spend() {
			break
		}
		name := it.Name()
		var kind string
		switch {
		case strings.HasPrefix(name, "acquire-"):
			kind = KindSnapshot
		case strings.HasPrefix(name, "ws-"):
			kind = KindWorkspace
		default:
			continue
		}
		if it.Type()&fs.ModeSymlink != 0 || !it.IsDir() {
			continue
		}
		e, ok := old(filepath.Join(data, name), kind, cutoff, b)
		if !ok {
			continue
		}
		if kind == KindWorkspace && e.Kept == "" {
			e.Kept = workspace(strings.TrimPrefix(name, "ws-"))
		}
		out = append(out, e)
	}
	return out, nil
}

// ScanRetired lists the retired agent directories next to agentDir
// (<agentDir>.retired-*) older than cutoff, unmeasured, within b (nil:
// unbounded). retired answers why a retired directory stays (its journal
// shows an attempt awaiting the operator, or cannot tell) or "".
func ScanRetired(agentDir string, cutoff time.Time, retired func(dir string) string, b *Budget) ([]Entry, error) {
	parent, base := filepath.Dir(agentDir), filepath.Base(agentDir)
	items, err := os.ReadDir(parent)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, it := range items {
		if !strings.HasPrefix(it.Name(), base+".retired-") || it.Type()&fs.ModeSymlink != 0 || !it.IsDir() {
			continue
		}
		if !b.spend() {
			break
		}
		e, ok := old(filepath.Join(parent, it.Name()), KindRetiredAgent, cutoff, b)
		if !ok {
			continue
		}
		if e.Kept == "" {
			e.Kept = retired(e.Path)
		}
		out = append(out, e)
	}
	return out, nil
}

// ScanGoBuildCaches lists the project Go build caches under root (the
// agent's <state>/cache/go-build, A105) whose project last started an
// attempt before cutoff, unmeasured. Only a caller that knows no attempt of
// the project runs may remove one (a stopped agent, or the agent itself).
func ScanGoBuildCaches(root string, cutoff time.Time) ([]Entry, error) {
	projects, err := gobuildcache.Projects(root)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, p := range projects {
		if p.LastUsed.Before(cutoff) {
			out = append(out, Entry{Kind: KindGoBuildCache, Path: p.Path, ModTime: p.LastUsed.UTC()})
		}
	}
	return out, nil
}

// old reports whether dir is older than cutoff (its own and its direct
// children's modification times). A directory whose children cannot be
// read is listed as kept (KeptUnreadable): its age is not known.
func old(dir, kind string, cutoff time.Time, b *Budget) (Entry, bool) {
	info, err := os.Lstat(dir)
	if err != nil {
		return Entry{}, false
	}
	newest := info.ModTime()
	children, err := os.ReadDir(dir)
	if err != nil {
		return Entry{Kind: kind, Path: dir, ModTime: newest.UTC(), Incomplete: true, Kept: KeptUnreadable}, true
	}
	for _, c := range children {
		if !b.spend() {
			// Not fully looked at: not known to be old.
			return Entry{}, false
		}
		if ci, err := c.Info(); err == nil && ci.ModTime().After(newest) {
			newest = ci.ModTime()
		}
	}
	if !newest.Before(cutoff) {
		return Entry{}, false
	}
	return Entry{Kind: kind, Path: dir, ModTime: newest.UTC()}, true
}

// Measure sets the size of each entry within b (nil: unbounded). Listing
// costs only the top-level children, so measuring after the listing (and
// after the caller dropped what it keeps) spends the budget on sizes of what
// may go; an entry the budget did not reach is marked Incomplete.
func Measure(entries []Entry, b *Budget) {
	for i := range entries {
		entries[i].Bytes, entries[i].Incomplete = measure(entries[i].Path, b)
	}
}

// measure sums regular file sizes without following links, within b (a cut
// leaves the sum incomplete).
func measure(dir string, b *Budget) (int64, bool) {
	var total int64
	incomplete := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if !b.spend() {
			incomplete = true
			return filepath.SkipAll
		}
		if err != nil {
			incomplete = true
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			} else {
				incomplete = true
			}
		}
		return nil
	})
	return total, incomplete
}

// Remove deletes the entry's directory. Snapshot copies keep read-only
// directories of the source, so write permission is restored on the
// directories (never followed through links) before a second attempt.
func Remove(e Entry) error {
	if e.Kept != "" {
		return errors.New("retention: a kept entry is not removed")
	}
	if err := os.RemoveAll(e.Path); err == nil {
		return nil
	}
	_ = filepath.WalkDir(e.Path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(e.Path)
}

// Sort orders entries by kind then path.
func Sort(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Kind != entries[j].Kind {
			return entries[i].Kind < entries[j].Kind
		}
		return entries[i].Path < entries[j].Path
	})
}
