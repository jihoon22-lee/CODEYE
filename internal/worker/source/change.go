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

// Change context of a pull-request run (docs/REVIEW.md#노드의-계산,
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
// reach the merge base from the depth-1 head and base, each double the
// last (about 1,000 commits on each side in all; commits only, no trees).
var DefaultChangeHistoryDepths = []int{32, 64, 128, 256, 512}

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

// changeLimits are the change context's own budgets, apart from the
// snapshot's: a deadline that ends well before the acquisition's and the
// bytes its git steps may add to the repository.
type changeLimits struct {
	timeout time.Duration
	bytes   int64
}

const (
	// defaultChangeTimeout bounds the change steps; they never take more
	// than half of what remains of the acquisition's time either.
	defaultChangeTimeout = 2 * time.Minute
	// minChangeTimeout: with less, the change context is not attempted.
	minChangeTimeout = time.Second
	// maxChangeHistoryBytes bounds what the change steps may fetch, at most
	// half of the snapshot's soft fetch limit.
	maxChangeHistoryBytes = 256 << 20
	// renameLimit bounds git's rename detection (diff -l).
	renameLimit = "-l1000"
	// maxHunksPerFile and maxHunksTotal bound the hunks a context keeps; a
	// file past them keeps its counts only (ChangeHunksNotComputed).
	maxHunksPerFile = 1000
	maxHunksTotal   = 50000
)

// changeBudget derives the change context's budgets for an acquisition
// that started at started.
func changeBudget(started time.Time, o GitOptions, fetchLimit int64) changeLimits {
	t := defaultChangeTimeout
	if o.ChangeTimeout > 0 {
		t = o.ChangeTimeout
	}
	t = min(t, (o.Timeout-time.Since(started))/2)
	n := min(int64(maxChangeHistoryBytes), fetchLimit/2)
	if o.ChangeHistoryBytes > 0 {
		n = o.ChangeHistoryBytes
	}
	return changeLimits{timeout: t, bytes: n}
}

// computeChange computes the change context of base..head in the bare
// repository of an acquisition whose snapshot is already extracted. Its git
// steps run under their own deadline and size budget (runner.runChange):
// a step stopped by either ends the context as time_budget or
// history_too_large and the acquisition keeps its snapshot. Only a stop
// whose process cleanup is unconfirmed, or a stop of the acquisition
// itself, is ErrRecoveryRequired (uncertain is called), as for every other
// git command. History is deepened without trees (--filter=tree:0) until
// the merge base is found; the diff then fetches the objects it needs from
// the same remote (a promisor). A host that refuses filters serves whole
// history, which the size budget bounds.
func computeChange(ctx context.Context, runner gitRunner, uncertain func(), location, base, head string, depths []int, b changeLimits) (*ChangeContext, error) {
	if b.timeout < minChangeTimeout || ctx.Err() != nil {
		return unavailableChange(base, head, ChangeTimeBudget), nil
	}
	step, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	start := dirSize(runner.repo)
	over := func() bool { return dirSize(runner.repo)-start > b.bytes }
	run := func(input io.Reader, max int64, args ...string) ([]byte, error) {
		out, err := runner.runChange(ctx, step, over, input, max, args...)
		if errors.Is(err, ErrRecoveryRequired) {
			uncertain()
		}
		return out, err
	}
	stop := func(err error, reason string) (*ChangeContext, error) {
		switch {
		case errors.Is(err, ErrRecoveryRequired):
			return nil, err
		case errors.Is(err, errChangeSize):
			reason = ChangeHistoryTooLarge
		case errors.Is(err, errChangeTime):
			reason = ChangeTimeBudget
		}
		return unavailableChange(base, head, reason), nil
	}
	// The remote becomes the repository's promisor, so a filtered fetch is
	// allowed and the diff can fetch the objects it lacks.
	for _, kv := range [][2]string{{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"}, {"remote.origin.url", location},
		{"remote.origin.promisor", "true"}, {"remote.origin.partialclonefilter", "tree:0"}} {
		if _, err := run(nil, 256, "config", kv[0], kv[1]); err != nil {
			return stop(err, ChangeDiffFailed)
		}
	}
	fetch := func(args ...string) error {
		_, err := run(nil, 8192, append([]string{"fetch", "--no-tags", "--no-recurse-submodules", "--filter=tree:0"}, args...)...)
		return err
	}
	if err := fetch("--depth=1", "origin", base); err != nil {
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
		if err == nil || errors.Is(err, ErrRecoveryRequired) || errors.Is(err, errChangeSize) || errors.Is(err, errChangeTime) {
			break
		}
		if ferr := fetch("--deepen="+strconv.Itoa(depth), "origin", head, base); ferr != nil {
			return stop(ferr, ChangeMergeBaseNotFound)
		}
		mb, err = mergeBase()
	}
	if err != nil {
		return stop(err, ChangeMergeBaseNotFound)
	}
	c, err := diffChange(run, base, head, mb)
	if err != nil {
		return stop(err, ChangeDiffFailed)
	}
	return c, nil
}

// diffArgs are the options every listing of the diff shares. No external
// diff driver or text conversion runs; the bare repository has no
// attributes file. Rename detection is bounded (renameLimit).
var diffArgs = []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", renameLimit, "--no-abbrev", "--full-index"}

// maxListingBytes bounds the raw listing and counts alone.
const maxListingBytes = 64 << 20

// diffChange lists merge-base..head with one git diff that writes the raw
// listing, the counts and the zero-context patch together; when the patch
// is too large, a second one writes the listing and counts alone and no
// file has hunks.
func diffChange(run func(io.Reader, int64, ...string) ([]byte, error), base, head, mb string) (*ChangeContext, error) {
	c := &ChangeContext{SchemaVersion: ChangeContextVersion, BaseSHA: base, HeadSHA: head, MergeBase: mb, Files: []ChangedFile{}, Limitations: []string{}}
	out, err := run(nil, maxListingBytes+maxPatchBytes, append(append([]string{}, diffArgs...), "--raw", "--numstat", "-p", "-z", "-U0", mb, head)...)
	withPatch := true
	if errors.Is(err, ErrLimit) && !errors.Is(err, ErrRecoveryRequired) {
		withPatch = false
		c.Limitations = append(c.Limitations, ChangeHunksNotComputed)
		out, err = run(nil, maxListingBytes, append(append([]string{}, diffArgs...), "--raw", "--numstat", "-z", mb, head)...)
	}
	if err != nil {
		return nil, err
	}
	entries, patch, err := parseDiffOutput(out, withPatch)
	if err != nil {
		return nil, err
	}
	files := make([]ChangedFile, len(entries))
	for i, e := range entries {
		files[i] = e.file
	}
	if withPatch && applySections(entries, files, parseSections(patch)) {
		c.Limitations = append(c.Limitations, ChangeHunksNotComputed)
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
	if capHunks(files) && !slices.Contains(c.Limitations, ChangeHunksNotComputed) {
		c.Limitations = append(c.Limitations, ChangeHunksNotComputed)
	}
	keepRemoved(files, &c.Limitations)
	c.Files = files
	if err = fitChangeFile(c); err != nil {
		return nil, err
	}
	return c, nil
}

// rawEntry is one file of the raw listing with the object IDs that name
// its two sides (all zeros for a side that does not exist).
type rawEntry struct {
	file         ChangedFile
	oldID, newID string
	typeChanged  bool
}

// zeroID is git's ID of a missing side.
var zeroID = strings.Repeat("0", 40)

// parseDiffOutput splits `git diff --raw --numstat [-p] -z` output: the raw
// records (":<old mode> <new mode> <old oid> <new oid> <status>[score]" NUL
// path NUL [new path NUL]), one numstat record per raw record
// ("<added>\t<removed>\t<path>" NUL, or "<added>\t<removed>\t" NUL old NUL
// new NUL; "-" counts are a binary file), and with the patch one more NUL
// and the patch text.
func parseDiffOutput(out []byte, withPatch bool) ([]rawEntry, []byte, error) {
	pos := 0
	token := func() (string, bool) {
		if pos >= len(out) {
			return "", false
		}
		end := bytes.IndexByte(out[pos:], 0)
		if end < 0 {
			return "", false
		}
		t := string(out[pos : pos+end])
		pos += end + 1
		return t, true
	}
	var entries []rawEntry
	for pos < len(out) && out[pos] == ':' {
		head, _ := token()
		parts := strings.Fields(strings.TrimPrefix(head, ":"))
		if len(parts) != 5 || len(parts[4]) == 0 || !objectID.MatchString(parts[2]) || !objectID.MatchString(parts[3]) {
			return nil, nil, ErrUnavailable
		}
		e := rawEntry{file: ChangedFile{Hunks: []Hunk{}}, oldID: parts[2], newID: parts[3]}
		first, ok := token()
		if !ok {
			return nil, nil, ErrUnavailable
		}
		f := &e.file
		switch parts[4][0] {
		case 'A':
			f.Status, f.Path = ChangeAdded, first
		case 'D':
			f.Status, f.Path = ChangeDeleted, first
		case 'M', 'T':
			f.Status, f.Path = ChangeModified, first
			f.ModeOnly = parts[0] != parts[1] && parts[2] == parts[3]
			e.typeChanged = parts[4][0] == 'T'
		case 'R', 'C':
			second, ok := token()
			if !ok {
				return nil, nil, ErrUnavailable
			}
			f.Status, f.PreviousPath, f.Path = ChangeRenamed, first, second
			if parts[4][0] == 'C' {
				f.Status = ChangeCopied
			}
		default:
			return nil, nil, ErrUnavailable
		}
		if !utf8.ValidString(f.Path) || !utf8.ValidString(f.PreviousPath) || domain.ValidateEvidencePath(f.Path) != nil ||
			(f.PreviousPath != "" && domain.ValidateEvidencePath(f.PreviousPath) != nil) {
			return nil, nil, ErrUnsupported
		}
		// A submodule or link side has no text lines: the file has no hunks.
		for _, m := range parts[:2] {
			if strings.HasPrefix(m, "160000") || m == "120000" {
				f.Binary = true
			}
		}
		entries = append(entries, e)
	}
	for i := range entries {
		rec, ok := token()
		parts := strings.SplitN(rec, "\t", 3)
		if !ok || len(parts) != 3 {
			return nil, nil, ErrUnavailable
		}
		if parts[2] == "" {
			// A rename: the two paths follow.
			if _, ok1 := token(); !ok1 {
				return nil, nil, ErrUnavailable
			}
			if _, ok2 := token(); !ok2 {
				return nil, nil, ErrUnavailable
			}
		}
		f := &entries[i].file
		if parts[0] == "-" && parts[1] == "-" {
			f.Binary = true
			continue
		}
		a, err1 := strconv.Atoi(parts[0])
		r, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || a < 0 || r < 0 {
			return nil, nil, ErrUnavailable
		}
		f.Added, f.Removed = a, r
	}
	if !withPatch || len(entries) == 0 {
		if pos != len(out) {
			return nil, nil, ErrUnavailable
		}
		return entries, nil, nil
	}
	if sep, ok := token(); !ok || sep != "" {
		return nil, nil, ErrUnavailable
	}
	return entries, out[pos:], nil
}

// section is one "diff --git" section of the patch: the object IDs of its
// index line (none for a pure rename or a mode-only change) and its hunks.
// Paths in its headers are never read.
type section struct {
	oldID, newID string
	hunks        []Hunk
	bad          bool
}

// parseSections reads the zero-context patch into its sections. A line a
// section cannot hold makes that section bad (its file keeps counts only);
// it never fails the whole patch.
func parseSections(patch []byte) []section {
	var out []section
	var cur *section
	inHeader := false
	for _, line := range bytes.Split(patch, []byte{'\n'}) {
		s := string(line)
		switch {
		case strings.HasPrefix(s, "diff --git "):
			out = append(out, section{})
			cur, inHeader = &out[len(out)-1], true
		case cur == nil:
			// Nothing precedes the first section.
		case strings.HasPrefix(s, "@@ "):
			h, ok := parseHunkHeader(s)
			if !ok {
				cur.bad = true
				continue
			}
			cur.hunks = append(cur.hunks, h)
			inHeader = false
		case inHeader && strings.HasPrefix(s, "index "):
			ids, _, _ := strings.Cut(strings.TrimPrefix(s, "index "), " ")
			o, n, ok := strings.Cut(ids, "..")
			if !ok || !objectID.MatchString(o) || !objectID.MatchString(n) {
				cur.bad = true
				continue
			}
			cur.oldID, cur.newID = o, n
		case inHeader:
			// mode, rename, copy, similarity, ---/+++ and "Binary files" lines.
		case strings.HasPrefix(s, "-") && len(cur.hunks) > 0:
			h := &cur.hunks[len(cur.hunks)-1]
			h.Removed = append(h.Removed, s[1:])
		case strings.HasPrefix(s, "+") || strings.HasPrefix(s, `\`) || s == "":
		default:
			cur.bad = true
		}
	}
	return out
}

// applySections gives each file the hunks of the section whose index line
// names its two objects (in listing order among files with the same pair,
// which then have the same hunks). A type change is listed once and
// patched as two sections, a deletion and an addition; its file is a link
// or submodule side and has no hunks. A file whose section is missing,
// bad or inconsistent with its counts keeps its counts only; reports
// whether any did.
func applySections(entries []rawEntry, files []ChangedFile, sections []section) bool {
	byIDs := map[[2]string][]int{}
	for i, e := range entries {
		byIDs[[2]string{e.oldID, e.newID}] = append(byIDs[[2]string{e.oldID, e.newID}], i)
		if e.typeChanged {
			byIDs[[2]string{e.oldID, zeroID}] = append(byIDs[[2]string{e.oldID, zeroID}], i)
			byIDs[[2]string{zeroID, e.newID}] = append(byIDs[[2]string{zeroID, e.newID}], i)
		}
	}
	got := make([]*section, len(files))
	bad := make([]bool, len(files))
	for k := range sections {
		sec := &sections[k]
		if sec.oldID == "" {
			// A pure rename or a mode-only change: no hunks to place.
			continue
		}
		key := [2]string{sec.oldID, sec.newID}
		q := byIDs[key]
		if len(q) == 0 {
			continue
		}
		i := q[0]
		byIDs[key] = q[1:]
		if entries[i].typeChanged || files[i].Binary {
			continue
		}
		if got[i] != nil || sec.bad {
			bad[i] = true
		}
		got[i] = sec
	}
	degraded := false
	for i := range files {
		f := &files[i]
		f.Hunks = []Hunk{}
		if f.Binary {
			f.HunksKnown = false
			continue
		}
		if got[i] == nil && !bad[i] && f.Added == 0 && f.Removed == 0 {
			// Nothing changed in the text (a pure rename, a mode change, an
			// empty file).
			f.HunksKnown = true
			continue
		}
		if got[i] == nil || bad[i] || !consistent(*f, got[i].hunks) {
			f.HunksKnown = false
			degraded = true
			continue
		}
		f.Hunks = append([]Hunk{}, got[i].hunks...)
		for j := range f.Hunks {
			f.Hunks[j].RemovedKept = f.Hunks[j].OldLines > 0
		}
		f.HunksKnown = true
	}
	return degraded
}

// consistent reports hunks whose removed text and line counts agree with
// the file's counts.
func consistent(f ChangedFile, hunks []Hunk) bool {
	added, removed := 0, 0
	for _, h := range hunks {
		if len(h.Removed) != h.OldLines {
			return false
		}
		added += h.NewLines
		removed += h.OldLines
	}
	return added == f.Added && removed == f.Removed
}

// capHunks keeps at most maxHunksPerFile hunks of a file and maxHunksTotal
// in all; a file past them keeps its counts only. Reports whether any did.
func capHunks(files []ChangedFile) bool {
	total, capped := 0, false
	for i := range files {
		n := len(files[i].Hunks)
		if n > maxHunksPerFile || total+n > maxHunksTotal {
			files[i].Hunks, files[i].HunksKnown, capped = []Hunk{}, false, true
			continue
		}
		total += n
	}
	return capped
}

// fitChangeFile seals c and makes its stored form fit maxChangeFileBytes,
// the bound LoadChangeContext reads: removed text goes first, then every
// file's hunks. One bound for writing and reading, so a pinned retry reads
// what the first attempt used.
func fitChangeFile(c *ChangeContext) error {
	for step := 0; ; step++ {
		if err := c.Seal(); err != nil {
			return err
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if len(raw) <= maxChangeFileBytes {
			return nil
		}
		switch step {
		case 0:
			for i := range c.Files {
				for j := range c.Files[i].Hunks {
					c.Files[i].Hunks[j].RemovedKept, c.Files[i].Hunks[j].Removed = false, nil
				}
			}
			if !slices.Contains(c.Limitations, ChangeRemovedNotKept) {
				c.Limitations = append(c.Limitations, ChangeRemovedNotKept)
			}
		case 1:
			for i := range c.Files {
				c.Files[i].Hunks, c.Files[i].HunksKnown = []Hunk{}, false
			}
			if !slices.Contains(c.Limitations, ChangeHunksNotComputed) {
				c.Limitations = append(c.Limitations, ChangeHunksNotComputed)
			}
		default:
			return ErrLimit
		}
	}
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
