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
//	<state>/opencode/copy.json    the record (OpenCodeCopy)
//	<state>/opencode/bin/opencode the copy, read and execute only (0500)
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

// openCodeCopyPath is where the copy of source lives: the source's own file
// name (opencode, opencode.exe) under bin/.
func (l Layout) openCodeCopyPath(source string) string {
	return filepath.Join(l.openCodeCopyBin(), filepath.Base(source))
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
	return n == 2 && string(head) == "#!", nil
}

// TakeOpenCodeCopy copies source into the state directory when it answers
// --version with an OpenCode release. The new copy is written under a
// temporary name in the copy's directory and must have the source's digest
// and answer the same release there; only then is it renamed over the copy
// in place and the record written. Nothing is downloaded.
//
// On a failure an existing kept copy and its record stay as they are (the
// error is returned, so a failed refresh does not read as success); without
// one, a record of status failed is written so that calls go to the source
// with LimOpenCodeCopyUnused. The temporary file is always removed.
func TakeOpenCodeCopy(ctx context.Context, l Layout, source string) (*OpenCodeCopy, error) {
	prev, _ := ReadOpenCodeCopy(l)
	keepPrev := prev != nil && prev.Status == OpenCodeCopyKept
	rec := &OpenCodeCopy{Status: OpenCodeCopyFailed, SourcePath: source, TakenAt: time.Now().UTC()}
	fail := func(reason string, err error) (*OpenCodeCopy, error) {
		if keepPrev {
			return prev, fmt.Errorf("%s (the copy in use is kept): %w", reason, err)
		}
		rec.Reason = reason
		_ = writeOpenCodeCopyRecord(l, rec)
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
	if script, err := launcherScript(resolved); err != nil {
		return fail("source unreadable", err)
	} else if script && !CopyLauncherScripts {
		return fail("the source is a launcher script, not the OpenCode executable; copying it pins nothing", errors.New(resolved))
	}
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
	dest := l.openCodeCopyPath(source)
	if err := replaceFile(tmpPath, dest); err != nil {
		return fail("cannot put the copy in place", err)
	}
	if keepPrev && prev.Path != "" && filepath.Clean(prev.Path) != filepath.Clean(dest) {
		_ = os.Remove(prev.Path)
	}
	rec.Status, rec.Path, rec.Version, rec.SHA256, rec.Reason = OpenCodeCopyKept, dest, copyVersion, sum, ""
	if err := writeOpenCodeCopyRecord(l, rec); err != nil {
		return rec, fmt.Errorf("cannot write the copy's record: %w", err)
	}
	return rec, nil
}

// replaceFile renames from over to. Windows cannot rename over a file that
// is read-only or running; the old copy is moved aside first there.
func replaceFile(from, to string) error {
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(to); err == nil {
			_ = os.Chmod(to, 0o700)
			old := to + ".old"
			_ = os.Remove(old)
			if err := os.Rename(to, old); err != nil {
				return err
			}
			if err := os.Rename(from, to); err != nil {
				_ = os.Rename(old, to)
				return err
			}
			return nil
		}
	}
	return os.Rename(from, to)
}

func writeOpenCodeCopyRecord(l Layout, rec *OpenCodeCopy) error {
	if err := os.MkdirAll(l.OpenCodeCopyDir(), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp := l.OpenCodeCopyRecord() + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.OpenCodeCopyRecord())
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
// record the source is used as it is (no copy was ever taken: an install
// before the copy existed, or one that `up`/`start` has not prepared yet).
func UseOpenCodeCopy(l Layout, source string) OpenCodeCopyUse {
	use := OpenCodeCopyUse{Executable: source}
	rec, err := ReadOpenCodeCopy(l)
	if l.Root == "" || (rec == nil && err == nil) {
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
			use.Unused, use.Why = true, "the copy is missing or unreadable"
		case sum != rec.SHA256:
			use.Unused, use.Why = true, "the copy no longer matches its recorded SHA-256"
		default:
			use.Executable = rec.Path
		}
	}
	return use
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
	case use.Unused:
		st.Status, st.Reason = toolfind.OpenCodeCopyUnused, use.Why
	case use.Copy != nil:
		st.Status = toolfind.OpenCodeCopyInUse
	}
	return st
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
