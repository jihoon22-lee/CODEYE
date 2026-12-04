package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Change context of a pull-request run (docs/EXECUTION.md#pr-변경-내용,
// A109). The node computes what the pull request changes from the
// repository it already fetched: the merge base of the pinned base and head
// commits and the diff from it to the head, with rename detection. It is
// the input the review gives the model about the change; it never decides
// whether the acquisition succeeds. Whatever cannot be computed leaves the
// snapshot as it is and the context records why (Unavailable).

// ChangeContextFile is the change context of a snapshot, beside its
// manifest (not part of it: the source content digest of A97 stays the
// manifest's).
const ChangeContextFile = "change-context.json"

// ChangeContextVersion is the document version.
const ChangeContextVersion = "0.1"

// Reasons a change context is unavailable (Unavailable); the review records
// change_context_unavailable:<reason>.
const (
	// ChangeBaseUnavailable: the host did not serve the pinned base commit
	// (a force-pushed or deleted base).
	ChangeBaseUnavailable = "base_unavailable"
	// ChangeMergeBaseNotFound: no common ancestor within the history the
	// node fetches (DefaultChangeHistoryDepths).
	ChangeMergeBaseNotFound = "merge_base_not_found"
	// ChangeHistoryTooLarge: fetching more history would pass the
	// acquisition's size limit.
	ChangeHistoryTooLarge = "history_too_large"
	// ChangeTimeBudget: too little of the acquisition's time remained.
	ChangeTimeBudget = "time_budget"
	// ChangeDiffFailed: git could not list the diff.
	ChangeDiffFailed = "diff_failed"
	// ChangeNotRecorded: a snapshot without (or with an unreadable) change
	// context file.
	ChangeNotRecorded = "not_recorded"
)

// Limitations of an available change context.
const (
	// ChangeFilesTruncated: more files changed than MaxChangedFiles; the
	// rest are counted only.
	ChangeFilesTruncated = "change_files_truncated"
	// ChangeHunksNotComputed: the patch passed maxPatchBytes; files keep
	// their status and counts without hunks.
	ChangeHunksNotComputed = "change_hunks_not_computed"
	// ChangeRemovedNotKept: removed lines past the per-file or total bound
	// were not kept (hunks stay).
	ChangeRemovedNotKept = "change_removed_lines_not_kept"
)

// Bounds of a change context.
const (
	MaxChangedFiles      = domain.MaxPullRequestFiles
	maxPatchBytes        = 32 << 20
	maxRemovedFileBytes  = 64 << 10
	maxRemovedTotalBytes = 4 << 20
	maxChangeFileBytes   = 48 << 20
)

// DefaultChangeHistoryDepths are the successive --deepen steps used to
// reach the merge base from the depth-1 head and base (about 1,000 commits
// on each side in all).
var DefaultChangeHistoryDepths = []int{32, 160, 832}

// ChangeContext is the change of a pull request as the node computed it.
type ChangeContext struct {
	SchemaVersion string `json:"schema_version"`
	BaseSHA       string `json:"base_sha"`
	HeadSHA       string `json:"head_sha"`
	// MergeBase is the common ancestor the diff starts from; "" when
	// Unavailable.
	MergeBase   string `json:"merge_base,omitempty"`
	Unavailable string `json:"unavailable,omitempty"`
	// FilesTotal, Added and Removed count every changed file and line,
	// including files past MaxChangedFiles.
	FilesTotal  int           `json:"files_total"`
	Added       int           `json:"added"`
	Removed     int           `json:"removed"`
	Files       []ChangedFile `json:"files"`
	Limitations []string      `json:"limitations"`
	// Digest is the SHA-256 of the canonical JSON of the context with an
	// empty Digest: the identity of the diff the node computed.
	Digest string `json:"digest"`
}

// Changed-file statuses.
const (
	ChangeAdded    = "added"
	ChangeModified = "modified"
	ChangeDeleted  = "deleted"
	ChangeRenamed  = "renamed"
	ChangeCopied   = "copied"
)

// ChangedFile is one file of the diff. Path is the head path (the base
// path for a deleted file), PreviousPath the base path of a renamed or
// copied file. Binary files and mode-only changes have no hunks.
type ChangedFile struct {
	Path         string `json:"path"`
	Status       string `json:"status"`
	PreviousPath string `json:"previous_path,omitempty"`
	Binary       bool   `json:"binary,omitempty"`
	ModeOnly     bool   `json:"mode_only,omitempty"`
	Added        int    `json:"added"`
	Removed      int    `json:"removed"`
	// HunksKnown is false when the patch was not read (ChangeHunksNotComputed).
	HunksKnown bool   `json:"hunks_known"`
	Hunks      []Hunk `json:"hunks"`
}

// BasePath is the file's path at the merge base.
func (f ChangedFile) BasePath() string {
	if f.PreviousPath != "" {
		return f.PreviousPath
	}
	return f.Path
}

// Hunk is one zero-context hunk: OldStart and OldLines on the base side,
// NewStart and NewLines on the head side (git's numbering: a side with no
// lines names the line before the change). Removed holds the removed lines'
// text when kept (RemovedKept).
type Hunk struct {
	OldStart    int      `json:"old_start"`
	OldLines    int      `json:"old_lines"`
	NewStart    int      `json:"new_start"`
	NewLines    int      `json:"new_lines"`
	RemovedKept bool     `json:"removed_kept,omitempty"`
	Removed     []string `json:"removed,omitempty"`
}

// Available reports a context with a merge base and a diff.
func (c *ChangeContext) Available() bool { return c != nil && c.Unavailable == "" && c.MergeBase != "" }

// unavailableChange is the context of a pull request whose change could
// not be computed.
func unavailableChange(base, head, reason string) *ChangeContext {
	c := &ChangeContext{SchemaVersion: ChangeContextVersion, BaseSHA: base, HeadSHA: head, Unavailable: reason, Files: []ChangedFile{}, Limitations: []string{}}
	c.Digest, _ = changeDigest(*c)
	return c
}

func changeDigest(c ChangeContext) (string, error) {
	c.Digest = ""
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	canonical, err := domain.CanonicalJSON(raw)
	if err != nil {
		return "", err
	}
	return domain.Digest(canonical), nil
}

// Seal sets the context's digest (the identity of the diff it holds).
func (c *ChangeContext) Seal() error {
	d, err := changeDigest(*c)
	c.Digest = d
	return err
}

// Validate checks a change context's shape and its digest.
func (c ChangeContext) Validate() error {
	bad := errors.New("change context is invalid")
	switch {
	case c.SchemaVersion != ChangeContextVersion || !objectID.MatchString(c.BaseSHA) || !objectID.MatchString(c.HeadSHA) || c.Files == nil || c.Limitations == nil:
		return bad
	case (c.Unavailable == "") == (c.MergeBase == "") || (c.MergeBase != "" && !objectID.MatchString(c.MergeBase)):
		return bad
	case c.Unavailable != "" && (len(c.Files) != 0 || c.FilesTotal != 0 || c.Added != 0 || c.Removed != 0):
		return bad
	case len(c.Files) > MaxChangedFiles || c.FilesTotal < len(c.Files) || c.Added < 0 || c.Removed < 0:
		return bad
	}
	for i, f := range c.Files {
		if domain.ValidateEvidencePath(f.Path) != nil || (f.PreviousPath != "" && domain.ValidateEvidencePath(f.PreviousPath) != nil) || (i > 0 && c.Files[i-1].Path >= f.Path) ||
			f.Added < 0 || f.Removed < 0 || f.Hunks == nil || (!f.HunksKnown && len(f.Hunks) != 0) {
			return bad
		}
		switch f.Status {
		case ChangeAdded, ChangeModified, ChangeDeleted:
			if f.PreviousPath != "" {
				return bad
			}
		case ChangeRenamed, ChangeCopied:
			if f.PreviousPath == "" {
				return bad
			}
		default:
			return bad
		}
		for _, h := range f.Hunks {
			if h.OldStart < 0 || h.OldLines < 0 || h.NewStart < 0 || h.NewLines < 0 || (h.OldLines == 0 && h.NewLines == 0) ||
				(h.RemovedKept && len(h.Removed) != h.OldLines) || (!h.RemovedKept && len(h.Removed) != 0) {
				return bad
			}
		}
	}
	if d, err := changeDigest(c); err != nil || d != c.Digest {
		return bad
	}
	return nil
}

// writeChangeContext stores c beside the manifest.
func writeChangeContext(root string, c *ChangeContext) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ChangeContextFile), raw, 0o600)
}

// LoadChangeContext reads the change context of a pull request's snapshot
// root (a pinned retry): an unavailable context (ChangeNotRecorded) when
// the snapshot has none (acquired before change contexts), the file cannot
// be read or it does not validate against the pinned commits.
func LoadChangeContext(root, base, head string) *ChangeContext {
	f, err := os.Open(filepath.Join(root, ChangeContextFile))
	if err != nil {
		return unavailableChange(base, head, ChangeNotRecorded)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxChangeFileBytes+1))
	var c ChangeContext
	if err != nil || len(raw) > maxChangeFileBytes || domain.DecodeStrict(raw, &c) != nil || c.Validate() != nil || c.BaseSHA != base || c.HeadSHA != head {
		return unavailableChange(base, head, ChangeNotRecorded)
	}
	return &c
}

// computeChange computes the change context of base..head in the bare
// repository of an acquisition. run executes git there (its failures that
// leave cleanup unconfirmed mark the acquisition for recovery, as every
// other git command of the acquisition does); started and timeout are the
// acquisition's. A step that cannot be taken ends the context with a
// reason instead of failing the acquisition.
func computeChange(ctx context.Context, run func(io.Reader, int64, ...string) ([]byte, error), location, base, head string, depths []int, started time.Time, timeout time.Duration, size func() int64, sizeLimit int64) (*ChangeContext, error) {
	// A step starts only while half of the acquisition's time remains, so
	// the change context never takes the time the snapshot needed.
	timeLeft := func() bool { return time.Since(started) < timeout/2 && ctx.Err() == nil }
	stop := func(err error, reason string) (*ChangeContext, error) {
		if errors.Is(err, ErrRecoveryRequired) {
			return nil, err
		}
		return unavailableChange(base, head, reason), nil
	}
	if !timeLeft() {
		return unavailableChange(base, head, ChangeTimeBudget), nil
	}
	fetch := func(args ...string) error {
		_, err := run(nil, 8192, append([]string{"fetch", "--no-tags", "--no-recurse-submodules"}, args...)...)
		return err
	}
	if err := fetch("--depth=1", "--", location, base); err != nil {
		return stop(err, ChangeBaseUnavailable)
	}
	if got, err := run(nil, 256, "rev-parse", "--verify", base+"^{commit}"); err != nil || strings.TrimSpace(string(got)) != base {
		return stop(err, ChangeBaseUnavailable)
	}
	mergeBase := func() (string, error) {
		out, err := run(nil, 256, "merge-base", base, head)
		if err != nil {
			return "", err
		}
		id := strings.TrimSpace(string(out))
		if !objectID.MatchString(id) {
			return "", ErrUnavailable
		}
		return id, nil
	}
	mb, err := mergeBase()
	for _, depth := range depths {
		if err == nil || errors.Is(err, ErrRecoveryRequired) {
			break
		}
		if !timeLeft() {
			return unavailableChange(base, head, ChangeTimeBudget), nil
		}
		if size() > sizeLimit {
			return unavailableChange(base, head, ChangeHistoryTooLarge), nil
		}
		if ferr := fetch("--deepen="+strconv.Itoa(depth), "--", location, head, base); ferr != nil {
			if errors.Is(ferr, ErrLimit) && !errors.Is(ferr, ErrRecoveryRequired) {
				return unavailableChange(base, head, ChangeHistoryTooLarge), nil
			}
			return stop(ferr, ChangeMergeBaseNotFound)
		}
		mb, err = mergeBase()
	}
	if err != nil {
		return stop(err, ChangeMergeBaseNotFound)
	}
	if !timeLeft() {
		return unavailableChange(base, head, ChangeTimeBudget), nil
	}
	c, err := diffChange(run, base, head, mb)
	if err != nil {
		return stop(err, ChangeDiffFailed)
	}
	return c, nil
}

// diffArgs are the options every listing of the diff shares, so the raw
// listing, the counts and the patch name the same files in the same order.
// No external diff driver or text conversion runs; the bare repository has
// no attributes file.
var diffArgs = []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--no-abbrev"}

// diffChange lists merge-base..head.
func diffChange(run func(io.Reader, int64, ...string) ([]byte, error), base, head, mb string) (*ChangeContext, error) {
	c := &ChangeContext{SchemaVersion: ChangeContextVersion, BaseSHA: base, HeadSHA: head, MergeBase: mb, Files: []ChangedFile{}, Limitations: []string{}}
	raw, err := run(nil, 64<<20, append(append([]string{}, diffArgs...), "--raw", "-z", mb, head)...)
	if err != nil {
		return nil, err
	}
	files, err := parseRaw(raw)
	if err != nil {
		return nil, err
	}
	num, err := run(nil, 64<<20, append(append([]string{}, diffArgs...), "--numstat", "-z", mb, head)...)
	if err != nil {
		return nil, err
	}
	if err = applyNumstat(files, num); err != nil {
		return nil, err
	}
	patch, err := run(nil, maxPatchBytes, append(append([]string{}, diffArgs...), "-U0", mb, head)...)
	switch {
	case errors.Is(err, ErrLimit) && !errors.Is(err, ErrRecoveryRequired):
		c.Limitations = append(c.Limitations, ChangeHunksNotComputed)
	case err != nil:
		return nil, err
	default:
		if err = applyPatch(files, patch, &c.Limitations); err != nil {
			return nil, err
		}
	}
	c.FilesTotal = len(files)
	for _, f := range files {
		c.Added += f.Added
		c.Removed += f.Removed
	}
	sortChanged(files)
	if len(files) > MaxChangedFiles {
		files = files[:MaxChangedFiles]
		c.Limitations = append(c.Limitations, ChangeFilesTruncated)
	}
	keepRemoved(files, &c.Limitations)
	c.Files = files
	if c.Digest, err = changeDigest(*c); err != nil {
		return nil, err
	}
	return c, nil
}

// parseRaw reads `git diff --raw -z`: ":<old mode> <new mode> <old oid>
// <new oid> <status>[score]" NUL path NUL [new path NUL].
func parseRaw(raw []byte) ([]ChangedFile, error) {
	fields := bytes.Split(raw, []byte{0})
	var out []ChangedFile
	for i := 0; i < len(fields); i++ {
		head := string(fields[i])
		if head == "" {
			continue
		}
		parts := strings.Fields(strings.TrimPrefix(head, ":"))
		if !strings.HasPrefix(head, ":") || len(parts) != 5 || len(parts[4]) == 0 || i+1 >= len(fields) {
			return nil, ErrUnavailable
		}
		f := ChangedFile{Hunks: []Hunk{}}
		first := string(fields[i+1])
		i++
		switch parts[4][0] {
		case 'A':
			f.Status, f.Path = ChangeAdded, first
		case 'D':
			f.Status, f.Path = ChangeDeleted, first
		case 'M', 'T':
			f.Status, f.Path = ChangeModified, first
			f.ModeOnly = parts[0] != parts[1] && parts[2] == parts[3]
		case 'R', 'C':
			if i+1 >= len(fields) {
				return nil, ErrUnavailable
			}
			f.Status, f.PreviousPath, f.Path = ChangeRenamed, first, string(fields[i+1])
			if parts[4][0] == 'C' {
				f.Status = ChangeCopied
			}
			i++
		default:
			return nil, ErrUnavailable
		}
		if !utf8.ValidString(f.Path) || !utf8.ValidString(f.PreviousPath) || domain.ValidateEvidencePath(f.Path) != nil ||
			(f.PreviousPath != "" && domain.ValidateEvidencePath(f.PreviousPath) != nil) {
			return nil, ErrUnsupported
		}
		// A submodule or link change has no text lines.
		if strings.HasPrefix(parts[0], "160000") || strings.HasPrefix(parts[1], "160000") || parts[0] == "120000" || parts[1] == "120000" {
			f.Binary = true
		}
		out = append(out, f)
	}
	return out, nil
}

// applyNumstat reads `git diff --numstat -z` in the raw listing's order:
// "<added>\t<removed>\t<path>" NUL, or for a rename "<added>\t<removed>\t"
// NUL old NUL new NUL. "-" counts are a binary file.
func applyNumstat(files []ChangedFile, num []byte) error {
	fields := bytes.Split(num, []byte{0})
	k := 0
	for i := 0; i < len(fields); i++ {
		rec := string(fields[i])
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\t", 3)
		if len(parts) != 3 || k >= len(files) {
			return ErrUnavailable
		}
		if parts[2] == "" {
			i += 2 // rename: the two paths follow
		}
		f := &files[k]
		k++
		if parts[0] == "-" && parts[1] == "-" {
			f.Binary = true
			continue
		}
		a, err1 := strconv.Atoi(parts[0])
		r, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || a < 0 || r < 0 {
			return ErrUnavailable
		}
		f.Added, f.Removed = a, r
	}
	if k != len(files) {
		return ErrUnavailable
	}
	return nil
}

// applyPatch reads `git diff -U0` in the raw listing's order: every file
// starts with "diff --git"; hunks start with "@@ -a[,b] +c[,d] @@" and
// carry "-" lines (removed) and "+" lines (added). Paths in the headers
// are not read (the raw listing names the files).
func applyPatch(files []ChangedFile, patch []byte, lims *[]string) error {
	k := -1
	var cur *Hunk
	inHeader := false
	lines := bytes.Split(patch, []byte{'\n'})
	for _, line := range lines {
		s := string(line)
		switch {
		case strings.HasPrefix(s, "diff --git "):
			k++
			if k >= len(files) {
				return ErrUnavailable
			}
			files[k].HunksKnown = !files[k].Binary
			cur, inHeader = nil, true
		case k < 0:
			if s != "" {
				return ErrUnavailable
			}
		case strings.HasPrefix(s, "@@ "):
			h, ok := parseHunkHeader(s)
			if !ok {
				return ErrUnavailable
			}
			files[k].Hunks = append(files[k].Hunks, h)
			cur, inHeader = &files[k].Hunks[len(files[k].Hunks)-1], false
		case inHeader:
			// index, mode, rename, ---/+++ and "Binary files" lines.
		case cur != nil && strings.HasPrefix(s, "-"):
			cur.Removed = append(cur.Removed, s[1:])
		case cur != nil && (strings.HasPrefix(s, "+") || strings.HasPrefix(s, `\`)):
		case s == "":
		default:
			return ErrUnavailable
		}
	}
	if k != len(files)-1 && !(k == -1 && len(files) == 0) {
		return ErrUnavailable
	}
	for i := range files {
		if files[i].Binary {
			files[i].HunksKnown, files[i].Hunks = false, []Hunk{}
			continue
		}
		if !files[i].HunksKnown {
			// A file with no patch section (none expected) keeps counts only.
			continue
		}
		for j := range files[i].Hunks {
			h := &files[i].Hunks[j]
			if len(h.Removed) != h.OldLines {
				return ErrUnavailable
			}
			h.RemovedKept = h.OldLines > 0
		}
	}
	return nil
}

func parseHunkHeader(s string) (Hunk, bool) {
	rest := strings.TrimPrefix(s, "@@ ")
	spec, _, ok := strings.Cut(rest, " @@")
	if !ok {
		return Hunk{}, false
	}
	oldSpec, newSpec, ok := strings.Cut(spec, " ")
	if !ok || !strings.HasPrefix(oldSpec, "-") || !strings.HasPrefix(newSpec, "+") {
		return Hunk{}, false
	}
	parse := func(v string) (int, int, bool) {
		a, b, has := strings.Cut(v, ",")
		start, err := strconv.Atoi(a)
		if err != nil || start < 0 {
			return 0, 0, false
		}
		n := 1
		if has {
			if n, err = strconv.Atoi(b); err != nil || n < 0 {
				return 0, 0, false
			}
		}
		return start, n, true
	}
	os, ol, ok1 := parse(oldSpec[1:])
	ns, nl, ok2 := parse(newSpec[1:])
	if !ok1 || !ok2 || (ol == 0 && nl == 0) {
		return Hunk{}, false
	}
	return Hunk{OldStart: os, OldLines: ol, NewStart: ns, NewLines: nl}, true
}

func sortChanged(files []ChangedFile) {
	slices.SortStableFunc(files, func(a, b ChangedFile) int { return strings.Compare(a.Path, b.Path) })
}

// keepRemoved bounds the removed text a context keeps: a file's removed
// lines at most maxRemovedFileBytes, all files at most
// maxRemovedTotalBytes, in path order; text past a bound is dropped hunk by
// hunk and the context says so.
func keepRemoved(files []ChangedFile, lims *[]string) {
	total := 0
	dropped := false
	for i := range files {
		size := 0
		for j := range files[i].Hunks {
			h := &files[i].Hunks[j]
			if !h.RemovedKept {
				continue
			}
			n := 0
			for _, l := range h.Removed {
				n += len(l) + 1
			}
			if size+n > maxRemovedFileBytes || total+n > maxRemovedTotalBytes || !utf8.ValidString(strings.Join(h.Removed, "\n")) {
				h.RemovedKept, h.Removed = false, nil
				dropped = true
				continue
			}
			size += n
			total += n
		}
	}
	if dropped {
		*lims = append(*lims, ChangeRemovedNotKept)
	}
}
