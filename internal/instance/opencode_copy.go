package instance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/toolfind"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// The service's own copy of the OpenCode executable it verified
// (docs/OPERATIONS.md#opencode-판-고정). A shared executable can change under a
// running service (a user's `opencode upgrade`, OpenCode's own updater); the
// copy changes only when the operator asks (`codeye up --refresh-opencode`).
//
//	<state>/opencode/copy.json                the record (OpenCodeCopy)
//	<state>/opencode/bin/<sha256[:16]>/opencode the copy, read and execute only (0500)
//
// Each copy has a directory named by its digest, so a new copy never
// overwrites the one in use: the record (written by rename) is what switches
// the service to it. A crash at any point leaves the record naming a copy
// that is in place; files the record does not name are removed by the next
// TakeOpenCodeCopy or TidyOpenCodeCopies.
//
// The directories are the service account's alone (0700) and stay writable
// by it, so that the state directory can be removed and restored as a whole.
// The calls run as that account: the file's mode stops an update that writes
// into the file, not a process of that account that sets out to replace it.
// What catches a replacement is the check whenever the model is resolved
// (up, start, model probe, the administrator's OpenCode view, and each
// attempt of a worker that up or start launched): the copy's SHA-256
// against the record.

// OpenCodeCopyStatus values.
const (
	OpenCodeCopyKept   = "kept"   // the copy is in place and matched its record when taken
	OpenCodeCopyFailed = "failed" // taking the copy failed; calls use the source
)

// LimOpenCodeCopyUnused is the limitation of a review step whose calls used
// the configured executable instead of the service's copy: the copy could not
// be taken, is missing or no longer matches its record, or the configured
// executable is not the one it was taken from.
const LimOpenCodeCopyUnused = opencode.LimOpenCodeCopyUnused

// OpenCodeCopy is the record of the service's copy. It holds no credential.
type OpenCodeCopy struct {
	Status string `json:"status"`
	// SourcePath, SourceVersion and SourceSHA256 describe the executable the
	// copy was taken from (agent.model.opencode or the one found).
	SourcePath string `json:"source_path"`
	// SourceResolved is SourcePath with symbolic links resolved when the
	// copy was taken: the file actually copied. A link that later points
	// elsewhere is a changed source.
	SourceResolved string `json:"source_resolved,omitempty"`
	SourceVersion  string `json:"source_version,omitempty"`
	SourceSHA256   string `json:"source_sha256,omitempty"`
	// Path, Version and SHA256 are the copy's (status kept).
	Path    string    `json:"path,omitempty"`
	Version string    `json:"version,omitempty"`
	SHA256  string    `json:"sha256,omitempty"`
	TakenAt time.Time `json:"taken_at"`
	// Reason says why taking the copy failed (status failed): a short phrase
	// without file contents.
	Reason string `json:"reason,omitempty"`
}

// OpenCodeCopyDir is the copy's directory under the state directory.
func (l Layout) OpenCodeCopyDir() string { return filepath.Join(l.Root, "opencode") }

// OpenCodeCopyRecord is the copy's record.
func (l Layout) OpenCodeCopyRecord() string { return filepath.Join(l.OpenCodeCopyDir(), "copy.json") }

func (l Layout) openCodeCopyBin() string { return filepath.Join(l.OpenCodeCopyDir(), "bin") }

// openCodeCopyPath is where the copy of source with digest sum lives: the
// source's own file name (opencode, opencode.exe) in a directory named by
// the digest under bin/.
func (l Layout) openCodeCopyPath(source, sum string) string {
	return filepath.Join(l.openCodeCopyBin(), sum[:16], filepath.Base(source))
}

// ErrOpenCodeCopyNotRecorded: the new copy was in place but its record could
// not be written. The new copy is removed again; the record and the copy it
// names (if any) are as they were.
var ErrOpenCodeCopyNotRecorded = errors.New("the new copy could not be recorded and was removed")

// TidyOpenCodeCopies removes what bin/ holds besides the copy the record
// names: copies the record no longer names (an earlier copy, one placed by a
// take that stopped before its record) and temporary files of a take that
// did not finish. It runs under the service lock.
func TidyOpenCodeCopies(l Layout) {
	rec, err := ReadOpenCodeCopy(l)
	if err != nil {
		return // an unreadable record: keep everything
	}
	bin := l.openCodeCopyBin()
	keep := ""
	if rec != nil && rec.Status == OpenCodeCopyKept && rec.Path != "" {
		if rel, err := filepath.Rel(bin, rec.Path); err == nil && !strings.HasPrefix(rel, "..") {
			keep = strings.Split(filepath.ToSlash(rel), "/")[0]
		}
	}
	entries, err := os.ReadDir(bin)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() == keep {
			continue
		}
		path := filepath.Join(bin, e.Name())
		makeWritable(path)
		_ = os.RemoveAll(path)
	}
}

// ReadOpenCodeCopy reads the record; nil without one.
func ReadOpenCodeCopy(l Layout) (*OpenCodeCopy, error) {
	raw, err := os.ReadFile(l.OpenCodeCopyRecord())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rec OpenCodeCopy
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("%s: %w", l.OpenCodeCopyRecord(), err)
	}
	return &rec, nil
}

// probeOpenCodeVersion runs `--version` of an executable in a fresh home with
// OpenCode's updater off, as every CODEYE invocation of OpenCode; it returns
// the release or an error. Tests replace it.
var probeOpenCodeVersion = func(ctx context.Context, path string) (string, error) {
	home, err := os.MkdirTemp("", "codeye-opencode-version-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(home)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	// A child that keeps stdout open (a launcher that leaves a process
	// behind) must not hold up or start: the wait is bounded and the
	// process group is ended afterwards, as the executor does.
	boundProcess(cmd)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "OPENCODE_DISABLE_AUTOUPDATE=1", "PATH=" + os.Getenv("PATH")}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"), "USERPROFILE="+home)
	}
	out, err := cmd.Output()
	endProcess(cmd)
	if err != nil && !(errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success()) {
		return "", fmt.Errorf("--version did not answer: %w", err)
	}
	release, ok := opencode.ParseVersion(string(out))
	if !ok {
		return "", errors.New("--version did not answer with an OpenCode release")
	}
	return release, nil
}

// fileDigest is the SHA-256 of a file. Where the system gives a file
// identity that cannot be set back (fileIdentity: the status change time
// with the inode on Linux, macOS and the BSDs), the digest is remembered for
// it, the size and the modification time, so checking an unchanged copy is
// a stat; elsewhere (Windows) every check reads the file.
func fileDigest(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	id, cacheable := fileIdentity(info)
	key := digestKey{path: path, size: info.Size(), mod: info.ModTime().UnixNano(), sys: id}
	if cacheable {
		digestCache.Lock()
		sum, ok := digestCache.m[key]
		digestCache.Unlock()
		if ok {
			return sum, nil
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if !cacheable {
		return sum, nil
	}
	digestCache.Lock()
	if len(digestCache.m) > 64 {
		digestCache.m = map[digestKey]string{}
	}
	digestCache.m[key] = sum
	digestCache.Unlock()
	return sum, nil
}

type digestKey struct {
	path      string
	size, mod int64
	sys       string
}

var digestCache = struct {
	sync.Mutex
	m map[digestKey]string
}{m: map[digestKey]string{}}

// CopyLauncherScripts lets a launcher script be copied; tests of other
// packages set it to use shell stand-ins for OpenCode. The product never
// sets it.
var CopyLauncherScripts = false

// launcherScript reports whether the file starts with "#!": a script that
// starts the real executable from elsewhere. Copying it pins nothing.
func launcherScript(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, 2)
	n, _ := io.ReadFull(f, head)
	return n == 2 && string(head) == "#!" && !CopyLauncherScripts, nil
}

// whyLauncher is the reason recorded for a launcher script.
const whyLauncher = "the source is a launcher script, not the OpenCode executable; copying it pins nothing"

// TakeOpenCodeCopy copies source into the state directory when it answers
// --version with an OpenCode release. The new copy is written under a
// temporary name and must have the source's digest, not be a launcher
// script, and answer the same release there; only then is it moved to its
// own directory and the record (written by rename) switched to it. The copy
// the record named before is removed after that. Nothing is downloaded.
//
// On a failure the record and the copy it names stay as they are and the
// error is returned (a kept copy is returned with it, so a failed refresh
// does not read as success). Without a kept copy, a record of status failed
// is written so that calls go to the source with LimOpenCodeCopyUnused. A
// record that cannot be written leaves no new copy behind
// (ErrOpenCodeCopyNotRecorded).
func TakeOpenCodeCopy(ctx context.Context, l Layout, source string) (*OpenCodeCopy, error) {
	TidyOpenCodeCopies(l)
	prev, _ := ReadOpenCodeCopy(l)
	// A kept record whose copy is missing or differs from its digest names
	// nothing usable (a take that stopped, a copy changed from outside): it
	// is not kept, so a failed take records that calls run the source.
	keepPrev := prev != nil && prev.Status == OpenCodeCopyKept && VerifyOpenCodeCopy(prev) == nil
	// Such a record still says which release the service was pinned to: a
	// failed take does not overwrite it, so a later take can tell whether the
	// source is still those bytes (OpenCodeSourceIsRecorded).
	pinned := prev != nil && prev.Status == OpenCodeCopyKept
	rec := &OpenCodeCopy{Status: OpenCodeCopyFailed, SourcePath: source, TakenAt: time.Now().UTC()}
	fail := func(reason string, err error) (*OpenCodeCopy, error) {
		if keepPrev {
			return prev, fmt.Errorf("%s (the copy in use is kept): %w", reason, err)
		}
		rec.Reason = reason
		if !pinned {
			_ = writeOpenCodeCopyRecord(l, rec)
		}
		return rec, fmt.Errorf("%s: %w", reason, err)
	}
	if !filepath.IsAbs(source) {
		return fail("source path not absolute", errors.New(source))
	}
	resolved, err := filepath.EvalSymlinks(source)
	if err != nil {
		return fail("source unreadable", err)
	}
	rec.SourceResolved = resolved
	version, err := probeOpenCodeVersion(ctx, source)
	if err != nil {
		return fail("source failed the version probe", err)
	}
	rec.SourceVersion = version
	if rec.SourceSHA256, err = fileDigest(resolved); err != nil {
		return fail("source unreadable", err)
	}
	bin := l.openCodeCopyBin()
	if err := os.MkdirAll(l.OpenCodeCopyDir(), 0o700); err != nil {
		return fail("cannot create the copy directory", err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return fail("cannot create the copy directory", err)
	}
	// The temporary name ends in the source's own name (opencode.exe keeps
	// its extension, so Windows can run it for the version check).
	tmp, err := os.CreateTemp(bin, ".taking-*-"+filepath.Base(source))
	if err != nil {
		return fail("cannot write the copy", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	in, err := os.Open(resolved)
	if err != nil {
		tmp.Close()
		return fail("source unreadable", err)
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), in)
	in.Close()
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fail("cannot write the copy (space or permissions)", err)
	}
	if hex.EncodeToString(h.Sum(nil)) != rec.SourceSHA256 {
		return fail("source changed while it was copied", errors.New("digest differs"))
	}
	// The bytes copied, not the source path, decide: the source can change
	// between a look at it and the copy.
	if script, err := launcherScript(tmpPath); err != nil {
		return fail("cannot read the copy", err)
	} else if script {
		return fail(whyLauncher, errors.New(resolved))
	}
	// Windows keeps no such mode (only a read-only attribute, which would
	// stop removing the state directory); there the digest check alone
	// guards the copy.
	mode := os.FileMode(0o500)
	if runtime.GOOS == "windows" {
		mode = 0o700
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return fail("cannot set the copy's mode", err)
	}
	copyVersion, err := probeOpenCodeVersion(ctx, tmpPath)
	if err != nil || copyVersion != version {
		if err == nil {
			err = fmt.Errorf("answers %s, the source %s", copyVersion, version)
		}
		return fail("the copy failed the version probe", err)
	}
	sum, err := fileDigest(tmpPath)
	if err != nil || sum != rec.SourceSHA256 {
		return fail("the copy does not match the source", errors.New("digest differs"))
	}
	dest := l.openCodeCopyPath(source, sum)
	same := keepPrev && prev.SHA256 == sum && filepath.Clean(prev.Path) == filepath.Clean(dest)
	// The copy in use has this digest too (under another file name): its
	// folder is not cleared, only the new file is added to it.
	sharedDir := keepPrev && !same && filepath.Clean(filepath.Dir(prev.Path)) == filepath.Clean(filepath.Dir(dest))
	removeNew := func() {
		if sharedDir {
			_ = os.Remove(dest)
			return
		}
		clearDir(filepath.Dir(dest))
	}
	if !same {
		// A directory of this digest that the record does not name was removed
		// above; one a record names whose copy is unusable is removed here.
		// A new one holds only this copy.
		if !sharedDir {
			clearDir(filepath.Dir(dest))
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return fail("cannot put the copy in place", err)
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			removeNew()
			return fail("cannot put the copy in place", err)
		}
	}
	rec.Status, rec.Path, rec.Version, rec.SHA256, rec.Reason = OpenCodeCopyKept, dest, copyVersion, sum, ""
	if err := writeOpenCodeCopyRecord(l, rec); err != nil {
		if same {
			return prev, fmt.Errorf("%w (the copy in use is kept): %v", ErrOpenCodeCopyNotRecorded, err)
		}
		removeNew()
		if keepPrev {
			return prev, fmt.Errorf("%w (the copy in use is kept): %v", ErrOpenCodeCopyNotRecorded, err)
		}
		// Calls run the source; without a record they carry the limitation
		// (UseOpenCodeCopy).
		failed := *rec
		failed.Status, failed.Path, failed.Version, failed.SHA256, failed.Reason = OpenCodeCopyFailed, "", "", "", "the copy's record could not be written"
		return &failed, fmt.Errorf("%w: %v", ErrOpenCodeCopyNotRecorded, err)
	}
	if sharedDir {
		_ = os.Remove(prev.Path)
	}
	TidyOpenCodeCopies(l)
	return rec, nil
}

// clearDir removes dir and what it holds, copies being read-only.
func clearDir(dir string) {
	makeWritable(dir)
	_ = os.RemoveAll(dir)
}

// makeWritable lets what lies under path be removed (copies are read-only).
// Only directories and regular files are changed: a symbolic link, which
// chmod would follow to whatever it names, is left alone.
func makeWritable(path string) {
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, _ error) error {
		if d != nil && d.Type()&fs.ModeSymlink == 0 {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
}

// writeOpenCodeCopyRecordFile writes the record by rename; tests replace it.
var writeOpenCodeCopyRecordFile = func(path string, raw []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func writeOpenCodeCopyRecord(l Layout, rec *OpenCodeCopy) error {
	if err := os.MkdirAll(l.OpenCodeCopyDir(), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return writeOpenCodeCopyRecordFile(l.OpenCodeCopyRecord(), append(raw, '\n'))
}

// OpenCodeCopyUse is what the service runs instead of a configured source:
// the copy when its record says kept, the source matches the record's source
// path, and the copy still has its recorded digest. Otherwise the source,
// with Unused set when a record exists (a copy the service should have used).
type OpenCodeCopyUse struct {
	Executable string
	Copy       *OpenCodeCopy
	// Unused: a record exists and the copy was not used; Why says why
	// (no copy taken, digest mismatch, missing, another source).
	Unused bool
	Why    string
}

// UseOpenCodeCopy decides the executable for a configured source. Without a
// record (no copy was taken yet: an install before the copy existed, one
// that `up`/`start` has not prepared, or a first copy whose record could not
// be written) the source runs and is Unused: whenever calls run the source
// instead of a copy they carry the limitation. Without a state directory
// (not an installation) the source runs as it is.
func UseOpenCodeCopy(l Layout, source string) OpenCodeCopyUse {
	use := OpenCodeCopyUse{Executable: source}
	if l.Root == "" {
		return use
	}
	rec, err := ReadOpenCodeCopy(l)
	if rec == nil && err == nil {
		use.Unused, use.Why = true, "no copy has been taken yet"
		return use
	}
	use.Copy = rec
	// A worker started by up or start is given the copy as its executable
	// and resolves the model again for each attempt: without a configured
	// path the "source" it finds is the copy itself. It is checked like the
	// copy; when it no longer matches, the attempt runs the executable the
	// copy was taken from.
	isCopy := err == nil && rec.Path != "" && filepath.Clean(rec.Path) == filepath.Clean(source)
	if isCopy {
		use.Executable = rec.SourcePath
	}
	switch {
	case err != nil:
		use.Unused, use.Why = true, "the copy's record is unreadable"
	case rec.Status != OpenCodeCopyKept:
		use.Unused, use.Why = true, "no copy could be taken: "+rec.Reason
	case !isCopy && filepath.Clean(rec.SourcePath) != filepath.Clean(source):
		use.Unused, use.Why = true, "the copy was taken from "+rec.SourcePath+", not the configured "+source
	default:
		sum, err := fileDigest(rec.Path)
		switch {
		case err != nil:
			use.Unused, use.Why = true, "the kept copy is missing or unreadable"+sourceChangedSince(rec)
		case sum != rec.SHA256:
			use.Unused, use.Why = true, "the kept copy no longer matches its recorded SHA-256"+sourceChangedSince(rec)
		default:
			// A copy kept before launcher scripts were refused.
			if script, _ := launcherScript(rec.Path); script {
				use.Unused, use.Why = true, whyLauncher
				break
			}
			use.Executable = rec.Path
		}
	}
	return use
}

// sourceChangedSince is appended to the reason of an unusable kept copy
// when the executable it was taken from is no longer those bytes: the service
// does not take a new copy of another release on its own.
func sourceChangedSince(rec *OpenCodeCopy) string {
	if changed, _ := OpenCodeSourceChanged(rec); changed {
		return "; the source has changed since it was taken, so no new copy is taken without --refresh-opencode"
	}
	return ""
}

// OpenCodeSourceIsRecorded reports whether source (resolved) still has the
// SHA-256 the record's copy was taken from: the same bytes, so the same
// release. A kept copy that is missing or corrupt may be taken again
// automatically only then.
func OpenCodeSourceIsRecorded(rec *OpenCodeCopy, source string) bool {
	if rec == nil || rec.SourceSHA256 == "" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(source)
	if err != nil {
		return false
	}
	sum, err := fileDigest(resolved)
	return err == nil && sum == rec.SourceSHA256
}

// VerifyOpenCodeCopy checks that the copy of a kept record still has its
// recorded SHA-256. Where fileDigest remembers digests (Linux, macOS, the
// BSDs) checking before every call reads the file again only after it
// changed; elsewhere every check reads it.
func VerifyOpenCodeCopy(rec *OpenCodeCopy) error {
	if rec == nil || rec.Status != OpenCodeCopyKept {
		return errors.New("no kept copy")
	}
	sum, err := fileDigest(rec.Path)
	switch {
	case err != nil:
		return fmt.Errorf("the copy is missing or unreadable: %w", err)
	case sum != rec.SHA256:
		return errors.New("the copy no longer matches its recorded SHA-256")
	}
	return nil
}

// OpenCodeSource is the executable the service is configured with
// (agent.model.opencode) or finds; "" when there is none.
func OpenCodeSource(cfg *Config, env ModelEnv) string {
	if m := cfg.Agent.Model; m != nil && m.OpenCode != "" {
		return m.OpenCode
	}
	return env.FindOpenCode()
}

// OpenCodeCopyState is the copy's state for `codeye tools` and `codeye
// doctor`. It runs nothing and changes nothing: the source's release comes
// from the tool detection (res) when it detected that same executable, and
// the source's digest is read only when a copy was taken from it. nil
// without a source.
func OpenCodeCopyState(l Layout, source string, res toolfind.Result) *toolfind.OpenCodeCopy {
	if source == "" {
		return nil
	}
	st := &toolfind.OpenCodeCopy{Status: toolfind.OpenCodeCopyNone, SourcePath: source}
	if t, ok := res.Tool("opencode"); ok && t.Status == toolfind.Found && filepath.Clean(t.Path) == filepath.Clean(source) {
		st.SourceVersion = t.Version
	}
	use := UseOpenCodeCopy(l, source)
	if rec := use.Copy; rec != nil {
		st.CopyPath, st.CopyVersion, st.CopySHA256 = rec.Path, rec.Version, rec.SHA256
		if filepath.Clean(rec.SourcePath) == filepath.Clean(source) {
			st.SourceChanged, _ = OpenCodeSourceChanged(rec)
		}
	}
	switch {
	case use.Copy == nil && use.Unused && !hasRecordError(l):
		// No copy taken yet: status none (calls carry the limitation).
	case use.Unused:
		st.Status, st.Reason = toolfind.OpenCodeCopyUnused, use.Why
	case use.Copy != nil:
		st.Status = toolfind.OpenCodeCopyInUse
	}
	return st
}

func hasRecordError(l Layout) bool {
	_, err := ReadOpenCodeCopy(l)
	return err != nil
}

// OpenCodeSourceChanged reports whether the source the copy was taken from
// is no longer the executable copied (its digest differs, or it is gone).
// The service keeps the copy either way; `up` and doctor say so.
func OpenCodeSourceChanged(rec *OpenCodeCopy) (bool, string) {
	if rec == nil || rec.Status != OpenCodeCopyKept {
		return false, ""
	}
	resolved, err := filepath.EvalSymlinks(rec.SourcePath)
	if err != nil {
		return true, "missing"
	}
	sum, err := fileDigest(resolved)
	if err != nil {
		return true, "missing"
	}
	// A link that now names another file is a changed source even when the
	// other file has the same content.
	moved := rec.SourceResolved != "" && filepath.Clean(resolved) != filepath.Clean(rec.SourceResolved)
	return sum != rec.SourceSHA256 || moved, sum
}
