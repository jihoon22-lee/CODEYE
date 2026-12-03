// Package gobuildcache keeps the Go analyzers' build cache (GOCACHE) and
// Staticcheck cache (STATICCHECK_CACHE) of a project on a node between
// attempts (decision A105, docs/ANALYZERS.md#go-빌드-캐시).
//
// Layout under the root (<agent state>/cache/go-build by default):
//
//	<root>/<project id>/last-used         modified when an attempt of the project starts
//	<root>/<project id>/<tools key>/go    GOCACHE
//	<root>/<project id>/<tools key>/staticcheck
//	<root>/.evict-*                       a project cache being removed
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
	usedFile     = "last-used"
	lockFile     = "lock"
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
	// Warm: the directory was left by an earlier attempt of the project.
	Warm bool
	// BytesBefore is its size before this attempt.
	BytesBefore int64
	// Release ends the attempt's use (never nil). Until then no other
	// Prepare of the directory removes entries.
	Release func()
}

// Prepare returns the project's cache for tools key key under root,
// creating it, and marks the project used now. Tools key directories of the
// project unused for a week are removed. An invalid project ID, key or root
// is an error: the caller then keeps one cache per attempt.
//
// The attempt holds a shared lock on the directory until Release. Entries
// the previous attempt did not use are removed only under the exclusive
// lock, so never while another attempt of the project runs: its go command
// may have looked an entry up and not yet handed its file to the compiler.
// Without a lock (unsupported, or the lock file cannot be opened) nothing is
// removed.
func Prepare(root, projectID, key string) (Prepared, error) {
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
	p := Prepared{Dir: dir, Release: func() {}}
	if st, err := os.Lstat(dir); err == nil {
		if !st.IsDir() {
			return Prepared{}, errors.New("build cache directory is not a directory")
		}
		p.Warm = true
	}
	for _, d := range []string{"go", "staticcheck"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return Prepared{}, err
		}
	}
	if l, err := openLock(filepath.Join(dir, lockFile)); err == nil {
		if l.tryExclusive() && p.Warm {
			if prev := lastUsed(dir); !prev.IsZero() {
				trimUnused(dir, prev.Add(-entryUseGrace))
			}
		}
		if err := l.shared(); err != nil {
			l.release()
		} else {
			p.Release = l.release
		}
	}
	if p.Warm {
		p.BytesBefore = Size(dir)
	}
	fail := func(err error) (Prepared, error) {
		p.Release()
		return Prepared{}, err
	}
	if err := touch(filepath.Join(project, usedFile), now); err != nil {
		return fail(err)
	}
	if err := touch(filepath.Join(dir, usedFile), now); err != nil {
		return fail(err)
	}
	removeStaleKeys(project, key, now)
	return p, nil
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
			_ = os.RemoveAll(dir)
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
	if err := os.Rename(p.Path, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// Remove deletes a retired directory.
func Remove(dir string) error {
	if !strings.HasPrefix(filepath.Base(dir), evictPrefix) {
		return errors.New("not a retired build cache")
	}
	return os.RemoveAll(dir)
}

// RemoveLeftovers deletes retired directories an interrupted removal left.
func RemoveLeftovers(root string) {
	items, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, it := range items {
		if strings.HasPrefix(it.Name(), evictPrefix) {
			_ = os.RemoveAll(filepath.Join(root, it.Name()))
		}
	}
}
