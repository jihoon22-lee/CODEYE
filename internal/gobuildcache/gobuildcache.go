// Package gobuildcache keeps the Go analyzers' build cache (GOCACHE) and
// Staticcheck cache (STATICCHECK_CACHE) of a project on a node between
// attempts (decision A105, docs/analyzers/go.md#go-빌드-캐시).
//
// Layout under the root (<agent state>/cache/go-build by default):
//
//	<root>/<project id>/last-used         modified when an attempt of the project opens it
//	<root>/<project id>/<tools key>/go    GOCACHE
//	<root>/<project id>/<tools key>/staticcheck
//	<root>/locks/<project id>.<tools key> shared by the attempts using a tools key
//	                                      directory, exclusive to trim or empty it
//	<root>/<project id>/<tools key>/discard  empty it before the next use
//	<root>/.evict-*                       a project cache being removed
//	<root>/clean-stop                     the agent stopped in order (boot ID)
//
// The tools key names the go, Staticcheck and errcheck executables (path,
// size, modification time), so a tool change starts an empty cache. The
// caches key every entry on the inputs of the computation themselves (file
// contents, the toolchain's build ID, flags, the package directory); the
// key directory only stops entries of replaced tools from staying.
//
// Nothing here runs a tool. The worker prepares the cache of an attempt;
// the agent removes caches no attempt uses (least recently used first)
// when the node's cache area is over its limit, the build cache root over
// its own limit, or the retention age has passed.
package gobuildcache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nativepath"
)

const (
	usedFile = "last-used"
	// locksDir holds the lock file of every tools key directory, outside
	// the directories that are renamed and removed: Windows refuses to
	// rename or remove a directory while a handle to a file in it is open.
	locksDir     = "locks"
	evictPrefix  = ".evict-"
	keyDirPrefix = "tools-"
	// staleKeyAge: a tools key directory of the project unused this long
	// belongs to replaced tools and is removed when the project's cache is
	// prepared. Far beyond any attempt's length.
	staleKeyAge = 7 * 24 * time.Hour
	// entryUseGrace: entries whose modification time is this much older
	// than the previous attempt's start were not used by it (the caches
	// refresh the time at most hourly; ten minutes of margin).
	entryUseGrace = time.Hour + 10*time.Minute
)

// ToolsKey names the executables' identity: their resolved path, size and
// modification time (the same facts the analysis input key holds, A97). A
// missing executable is named by its path alone.
func ToolsKey(executables ...string) string {
	h := sha256.New()
	for _, exe := range executables {
		if exe == "" {
			fmt.Fprintf(h, "-\n")
			continue
		}
		p := exe
		if r, err := nativepath.Resolve(exe); err == nil {
			p = r
		}
		if st, err := os.Stat(p); err == nil {
			fmt.Fprintf(h, "%s\x00%d\x00%d\n", p, st.Size(), st.ModTime().UnixNano())
		} else {
			fmt.Fprintf(h, "%s\x00missing\n", p)
		}
	}
	return keyDirPrefix + hex.EncodeToString(h.Sum(nil))[:24]
}

// Prepared is the cache of one attempt.
type Prepared struct {
	// Dir holds go/ and staticcheck/.
	Dir string
	// Warm: after the unused entries were removed the cache still holds at
	// least one entry (a Go or Staticcheck index file, *-a) an earlier
	// attempt of the project left with the same tools. Whether a given
	// entry will be read is not knowable here.
	Warm bool
	// BytesBefore is the size of go/ and staticcheck/ before this attempt.
	BytesBefore int64
	// Discarded: a failed Go task asked for the cache to be discarded
	// (MarkDiscard) and this Prepare emptied it.
	Discarded bool
	// Release ends the attempt's use (never nil). Until then no other
	// Prepare of the directory removes entries.
	Release func()
}

// Errors of Prepare that make the attempt use a cache of its own.
var (
	// ErrLockUnavailable: the shared lock could not be held (unsupported,
	// the lock file cannot be opened, or another Prepare held the cache
	// exclusively for longer than the wait).
	ErrLockUnavailable = errors.New("build cache lock unavailable")
	// ErrDiscardPending: the cache is to be discarded but another attempt
	// still uses it.
	ErrDiscardPending = errors.New("build cache discard pending")
)

// lockWait bounds the wait for the shared lock while another Prepare
// trims or discards the cache.
var lockWait = 2 * time.Minute

// Prepare returns the project's cache for tools key key under root,
// creating it, and marks the project used now. Tools key directories of the
// project unused for a week are removed. An invalid project ID, key or root
// is an error: the caller then keeps one cache per attempt.
//
// The attempt holds a shared lock on the directory until Release; without
// it Prepare fails (ErrLockUnavailable) and the attempt keeps its own
// cache. Entries the previous attempt did not use are removed, and a cache
// marked for discarding is emptied, only under the exclusive lock, so never
// while another attempt of the project runs: its go command may have
// looked an entry up and not yet handed its file to the compiler. The wait
// for the shared lock ends with ctx or after lockWait.
func Prepare(ctx context.Context, root, projectID, key string) (Prepared, error) {
	if !filepath.IsAbs(root) || !domain.ValidID(projectID) || !strings.HasPrefix(key, keyDirPrefix) || strings.ContainsAny(key, `/\`) {
		return Prepared{}, errors.New("invalid build cache location")
	}
	project := filepath.Join(root, projectID)
	if err := os.MkdirAll(project, 0o700); err != nil {
		return Prepared{}, err
	}
	if st, err := os.Lstat(project); err != nil || !st.IsDir() {
		return Prepared{}, errors.New("build cache directory is not a directory")
	}
	now := time.Now()
	dir := filepath.Join(project, key)
	p := Prepared{Dir: dir}
	existed := false
	if st, err := os.Lstat(dir); err == nil {
		if !st.IsDir() {
			return Prepared{}, errors.New("build cache directory is not a directory")
		}
		existed = true
	}
	for _, d := range cacheDirs {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return Prepared{}, err
		}
	}
	if err := os.MkdirAll(filepath.Join(root, locksDir), 0o700); err != nil {
		return Prepared{}, ErrLockUnavailable
	}
	l, err := openLock(lockPath(root, projectID, key))
	if err != nil {
		return Prepared{}, ErrLockUnavailable
	}
	discard := discardRequested(dir)
	if l.tryExclusive() {
		switch {
		case discard:
			// A file a stray process still holds cannot be removed on
			// Windows: the cache stays marked and the next Prepare tries
			// again.
			if err := empty(dir); err != nil {
				l.release()
				return Prepared{}, ErrDiscardPending
			}
			p.Discarded = true
		case existed:
			if prev := lastUsed(dir); !prev.IsZero() {
				trimUnused(dir, prev.Add(-entryUseGrace))
			}
		}
	} else if discard {
		l.release()
		return Prepared{}, ErrDiscardPending
	}
	if err := waitShared(ctx, l); err != nil {
		l.release()
		return Prepared{}, ErrLockUnavailable
	}
	p.Release = l.release
	for _, d := range cacheDirs {
		n, entries := contents(filepath.Join(dir, d))
		p.BytesBefore += n
		p.Warm = p.Warm || entries
	}
	// The marks of use only order eviction and the next trim; a failure to
	// write one (another process writing it on Windows) does not stop the
	// attempt.
	_ = touch(filepath.Join(project, usedFile), now)
	_ = touch(filepath.Join(dir, usedFile), now)
	removeStaleKeys(project, key, now)
	return p, nil
}

// lockPath is the lock file of a project's tools key directory.
func lockPath(root, projectID, key string) string {
	return filepath.Join(root, locksDir, projectID+"."+key)
}

// cacheDirs are the GOCACHE and STATICCHECK_CACHE under a tools key
// directory.
var cacheDirs = []string{"go", "staticcheck"}

// waitShared takes l's shared lock, waiting while another Prepare holds it
// exclusively, until ctx ends or lockWait passes.
func waitShared(ctx context.Context, l *fileLock) error {
	deadline := time.Now().Add(lockWait)
	for {
		if l.tryShared() {
			return nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return ErrLockUnavailable
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// contents is the size of the files under dir and whether one of them is a
// cache index entry (*-a).
func contents(dir string) (int64, bool) {
	var n int64
	entries := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(d.Name(), "-a") {
			entries = true
		}
		if info, err := d.Info(); err == nil {
			n += info.Size()
		}
		return nil
	})
	return n, entries
}

// discardFile marks a tools key directory whose entries are to be removed
// before the next use.
const discardFile = "discard"

func discardRequested(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, discardFile))
	return err == nil
}

// empty removes the cache contents of a tools key directory and its discard
// mark.
func empty(dir string) error {
	for _, d := range cacheDirs {
		if err := os.RemoveAll(filepath.Join(dir, d)); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return err
		}
	}
	return os.Remove(filepath.Join(dir, discardFile))
}

// MarkDiscard asks that the cache dir (a tools key directory a Prepare
// under root returned) be emptied by the next Prepare that holds it alone:
// a Go task that used it failed, and an entry may be damaged (the caches
// check only the size of an output file, so a file a host crash left
// zero-filled would be read by every later run). It writes only the mark.
func MarkDiscard(root, dir string) error {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(dir))
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if err != nil || len(parts) != 2 || !domain.ValidID(parts[0]) || !strings.HasPrefix(parts[1], keyDirPrefix) {
		return errors.New("not a build cache directory of this root")
	}
	return os.WriteFile(filepath.Join(dir, discardFile), nil, 0o600)
}

func touch(p string, t time.Time) error {
	if err := os.WriteFile(p, []byte(t.UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return err
	}
	return os.Chtimes(p, t, t)
}

// trimUnused removes the cache entries (files named <hash>-a and <hash>-d
// in the go and staticcheck caches) last used before cutoff. Both caches set
// an entry's modification time when it is used, at most once an hour, so
// with cutoff an hour and more before the previous attempt began, what that
// attempt used stays. The rest would mostly be the analysed packages' own
// entries: their keys include the package directory, and every attempt
// works in a new copy, so they are never read again (measured: about a
// quarter of the cache per attempt on this repository). A removed entry
// that some other attempt still wanted is only recomputed: a missing entry
// is a cache miss for both tools.
func trimUnused(dir string, cutoff time.Time) {
	for _, sub := range []string{"go", "staticcheck"} {
		_ = filepath.WalkDir(filepath.Join(dir, sub), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, "-a") && !strings.HasSuffix(name, "-d") {
				return nil
			}
			if info, err := d.Info(); err == nil && info.ModTime().Before(cutoff) {
				_ = os.Remove(p)
			}
			return nil
		})
	}
}

// removeStaleKeys removes the project's other tools key directories whose
// last use is older than staleKeyAge.
func removeStaleKeys(project, key string, now time.Time) {
	items, err := os.ReadDir(project)
	if err != nil {
		return
	}
	for _, it := range items {
		name := it.Name()
		if name == key || !strings.HasPrefix(name, keyDirPrefix) || !it.IsDir() {
			continue
		}
		dir := filepath.Join(project, name)
		used := lastUsed(dir)
		if !used.IsZero() && now.Sub(used) > staleKeyAge {
			// What a stray process holds open stays on Windows; the next
			// Prepare of the project tries again.
			if os.RemoveAll(dir) == nil {
				_ = os.Remove(lockPath(filepath.Dir(project), filepath.Base(project), name))
			}
		}
	}
}

// lastUsed is the modification time of dir's last-used file, else of dir.
func lastUsed(dir string) time.Time {
	if st, err := os.Stat(filepath.Join(dir, usedFile)); err == nil {
		return st.ModTime()
	}
	if st, err := os.Lstat(dir); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

// Size sums the regular files and symlinks under dir (links not followed).
func Size(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			n += info.Size()
		}
		return nil
	})
	return n
}

// Project is one project's cache on the node.
type Project struct {
	ID       string
	Path     string
	LastUsed time.Time
}

// Projects lists the project caches under root, least recently used first.
// A missing root has none.
func Projects(root string) ([]Project, error) {
	items, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Project
	for _, it := range items {
		if !it.IsDir() || !domain.ValidID(it.Name()) {
			continue
		}
		p := filepath.Join(root, it.Name())
		out = append(out, Project{ID: it.Name(), Path: p, LastUsed: lastUsed(p)})
	}
	sort.Slice(out, func(a, b int) bool {
		if !out[a].LastUsed.Equal(out[b].LastUsed) {
			return out[a].LastUsed.Before(out[b].LastUsed)
		}
		return out[a].ID < out[b].ID
	})
	return out, nil
}

// Retire renames a project's cache out of the way so no new attempt reads
// it; the caller removes the returned directory with Remove. The caller
// holds whatever lock keeps an attempt of the project from starting
// between its in-use check and this rename.
func Retire(root string, p Project) (string, error) {
	if filepath.Dir(p.Path) != filepath.Clean(root) || !domain.ValidID(p.ID) {
		return "", errors.New("not a project cache of this root")
	}
	dst := filepath.Join(root, evictPrefix+p.ID+"-"+fmt.Sprint(time.Now().UnixNano()))
	// On Windows the rename fails while a process (a stray tool) holds a
	// file in the cache open; the caller keeps the cache and tries again
	// at its next pass.
	if err := os.Rename(p.Path, dst); err != nil {
		return "", err
	}
	// No attempt of the project holds its locks (the caller checked), so
	// their files go with the cache.
	removeLocks(root, p.ID)
	return dst, nil
}

// removeLocks removes the lock files of a project's tools key directories.
func removeLocks(root, projectID string) {
	items, err := os.ReadDir(filepath.Join(root, locksDir))
	if err != nil {
		return
	}
	for _, it := range items {
		if strings.HasPrefix(it.Name(), projectID+".") {
			_ = os.Remove(filepath.Join(root, locksDir, it.Name()))
		}
	}
}

// pruneLocks removes the lock files of projects without a cache (removed
// by codeye cleanup, or a removal that ended early). Only while no
// attempt runs: the agent's start.
func pruneLocks(root string) {
	items, err := os.ReadDir(filepath.Join(root, locksDir))
	if err != nil {
		return
	}
	for _, it := range items {
		id, _, ok := strings.Cut(it.Name(), ".")
		if !ok || !domain.ValidID(id) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(root, id)); errors.Is(err, fs.ErrNotExist) {
			_ = os.Remove(filepath.Join(root, locksDir, it.Name()))
		}
	}
}

// Remove deletes a retired directory.
func Remove(dir string) error {
	if !strings.HasPrefix(filepath.Base(dir), evictPrefix) {
		return errors.New("not a retired build cache")
	}
	return os.RemoveAll(dir)
}

// RemoveLeftovers deletes retired directories an interrupted removal left
// and answers the names it could not remove.
func RemoveLeftovers(root string) []string {
	items, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var failed []string
	for _, it := range items {
		if strings.HasPrefix(it.Name(), evictPrefix) {
			if err := os.RemoveAll(filepath.Join(root, it.Name())); err != nil {
				failed = append(failed, it.Name())
			}
		}
	}
	return failed
}

// Total is the size of the project caches under root; retired directories
// are not counted (they are no longer caches).
func Total(root string) int64 {
	projects, _ := Projects(root)
	var n int64
	for _, p := range projects {
		n += Size(p.Path)
	}
	return n
}

// cleanStopFile records an orderly stop of the agent and the boot it
// happened in.
const cleanStopFile = "clean-stop"

// MarkCleanStop records that the agent stopped in order during boot bootID
// ("" where the system has no boot identity).
func MarkCleanStop(root, bootID string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, cleanStopFile), []byte(bootID+"\n"), 0o600)
}

// DiscardAfterUncleanStop runs when the agent starts, before any attempt:
// unless the last stop was orderly and in the current boot, it removes
// every project cache. The caches do not sync their files, so after a host
// crash an entry can have the right size and wrong (zero) contents, which
// every later run would read. A missing mark (a killed agent, a first
// start) counts as unclean. The mark is removed, so a crash of this run
// leaves none. It answers how many project caches it removed and the
// names of those it could not remove.
func DiscardAfterUncleanStop(root, bootID string) (int, []string) {
	mark := filepath.Join(root, cleanStopFile)
	b, err := os.ReadFile(mark)
	clean := err == nil && strings.TrimSpace(string(b)) == bootID
	_ = os.Remove(mark)
	failed := RemoveLeftovers(root)
	defer pruneLocks(root)
	if clean {
		return 0, failed
	}
	projects, _ := Projects(root)
	removed := 0
	for _, p := range projects {
		dir, err := Retire(root, p)
		if err != nil {
			// The cache could not be moved away (on Windows, a stray
			// process holds a file in it): it must still not be used as
			// it is, so each tools key directory is marked to be emptied
			// before its next use.
			markAllDiscard(root, p)
			failed = append(failed, p.ID)
			continue
		}
		if err := Remove(dir); err != nil {
			failed = append(failed, filepath.Base(dir))
		}
		removed++
	}
	return removed, failed
}

// markAllDiscard marks every tools key directory of p for emptying.
func markAllDiscard(root string, p Project) {
	items, err := os.ReadDir(p.Path)
	if err != nil {
		return
	}
	for _, it := range items {
		if it.IsDir() && strings.HasPrefix(it.Name(), keyDirPrefix) {
			_ = MarkDiscard(root, filepath.Join(p.Path, it.Name()))
		}
	}
}
