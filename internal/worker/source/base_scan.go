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

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Secrets scan of the merge-base text of a pull request (A116,
// docs/REVIEW.md#pr-변경-내용). The review sends the lines a pull request
// removed, which only the merge base holds and the head's secrets analysis
// never read. Before the acquisition drops its bare repository, the node
// writes the merge-base version of every changed file whose removed lines
// could be sent into a scratch tree at its base path and runs the node's
// secrets analyzer over it (BaseScanner, the configuration of the head
// scan). The result, per file, sits beside the change context
// (BaseScanFile) and a pinned retry reads it back. It never decides
// whether the acquisition succeeds: a missing scanner, a budget or a failed
// scan leaves the file not scanned, and the review then sends none of its
// removed lines. Only an unconfirmed process cleanup is ErrRecoveryRequired,
// as for every git step.

// removeScanTree removes the scan's work directory (a variable for the
// tests of a tree that cannot be removed).
var removeScanTree = Remove

// BaseScanFile is the scan result of a snapshot, beside the change context.
const BaseScanFile = "change-base-scan.json"

// BaseScanVersion is the document version.
const BaseScanVersion = "0.1"

// States of a file's merge-base text (BaseScanEntry.State).
const (
	// BaseClean: the secrets analyzer showed that it read the whole file
	// (BaseScanRun.Read) and reported nothing in it.
	BaseClean = "clean"
	// BaseFlagged: the secrets analyzer reported the file (Findings).
	BaseFlagged = "flagged"
	// BaseNotScanned: the file was not scanned (Reason).
	BaseNotScanned = "not_scanned"
)

// Why the merge-base text of a file was not scanned (BaseScanEntry.Reason).
const (
	// BaseScannerMissing: the node has no usable secrets analyzer.
	BaseScannerMissing = "tool_not_configured"
	// BaseTimeBudget: the scan's own deadline passed.
	BaseTimeBudget = "time_budget"
	// BaseSizeBudget: the file, or all files together, passed the scan's
	// size budget (a file also when the analyzer would not read it as one
	// piece, BaseScanner.MaxFileBytes), or reading the base objects passed
	// its fetch budget.
	BaseSizeBudget = "size_budget"
	// BaseBlobUnavailable: git could not read the file at the merge base.
	BaseBlobUnavailable = "blob_unavailable"
	// BaseNotRead: the analyzer did not read the file: a path it skips (its
	// default allowlist, or the ignore file it reads at the scan root), or
	// a file whose reading the scan could not show (one it skipped by its
	// content, for example).
	BaseNotRead = "path_not_read"
	// BaseScanFailed: the analyzer did not run to its end, or its report
	// could not be read whole.
	BaseScanFailed = "scan_failed"
	// BaseNotRecorded: the snapshot has no (or an unreadable) scan result,
	// or it does not list the file.
	BaseNotRecorded = "not_recorded"
)

// BaseScan is the scan result of a snapshot's merge-base text.
type BaseScan struct {
	SchemaVersion string `json:"schema_version"`
	// ChangeDigest binds the result to the change context it scanned.
	ChangeDigest string `json:"change_digest"`
	// Analyzer and Version name the analyzer that ran ("" when none did).
	Analyzer string `json:"analyzer,omitempty"`
	Version  string `json:"version,omitempty"`
	// Files are the files whose removed lines the review could send, by
	// base path, sorted.
	Files []BaseScanEntry `json:"files"`
}

// BaseScanEntry is the merge-base text of one file.
type BaseScanEntry struct {
	Path     string        `json:"path"`
	State    string        `json:"state"`
	Reason   string        `json:"reason,omitempty"`
	Findings []BaseFinding `json:"findings,omitempty"`
}

// BaseFinding is one analyzer report: the rule and the base-side lines,
// never the matched text.
type BaseFinding struct {
	Rule      string `json:"rule"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// Verdict is the state of a base path and, when not scanned, why. A nil
// scan, or one that does not list the path, is not recorded.
func (b *BaseScan) Verdict(p string) (string, string) {
	if b != nil {
		for _, f := range b.Files {
			if f.Path == p {
				return f.State, f.Reason
			}
		}
	}
	return BaseNotScanned, BaseNotRecorded
}

// BaseScanner is the node's secrets analyzer as the acquisition uses it.
type BaseScanner interface {
	// Reads reports whether the analyzer reads a file at path p of a tree
	// it scans.
	Reads(p string) bool
	// MaxFileBytes is the largest file the analyzer reads as one piece, so
	// that no match can fall across a cut; a larger base file is not
	// written and not scanned (BaseSizeBudget).
	MaxFileBytes() int64
	// Scan scans tree (inside work, its own scratch directory) within
	// timeout.
	Scan(ctx context.Context, work, tree string, timeout time.Duration) BaseScanRun
}

// BaseScanRun is how one scan ended.
type BaseScanRun struct {
	// Failed is why its result cannot be used (BaseTimeBudget,
	// BaseSizeBudget, BaseScannerMissing or BaseScanFailed); "" when the
	// analyzer ran to its end and its whole report was read.
	Failed string
	// Uncertain: the cleanup of a process it started was not confirmed.
	Uncertain bool
	// Analyzer and Version name the analyzer.
	Analyzer, Version string
	// Hits are its reports by tree path (slash-separated).
	Hits []BaseHit
	// Read are the tree paths the analyzer showed it read whole. A file
	// it gave no sign of reading is never clean, whatever it did not
	// report: "no report" is not "read and nothing found".
	Read []string
}

// BaseHit is one report of a scan.
type BaseHit struct {
	Path, Rule         string
	StartLine, EndLine int
}

// Budgets of the base scan, apart from the snapshot's and the change
// context's.
const (
	// defaultBaseScanTimeout bounds the scan (reading the base objects and
	// the analyzer); it never takes more than half of what remains of the
	// acquisition's time either.
	defaultBaseScanTimeout = time.Minute
	// maxBaseScanBytes bounds the base text written for the analyzer.
	maxBaseScanBytes = 64 << 20
	// maxBaseScanFiles bounds the files scanned (the change context's).
	maxBaseScanFiles = MaxChangedFiles
)

// baseLimits are the base scan's budgets.
type baseLimits struct {
	timeout time.Duration
	// fetch bounds what reading the base objects may add to the
	// repository (a promisor fetches the blobs the diff did not).
	fetch int64
	// text bounds the base text in all, file each file.
	text, file int64
}

// baseBudget derives the base scan's budgets for an acquisition that
// started at started.
func baseBudget(started time.Time, o GitOptions, fetchLimit int64, l Limits) baseLimits {
	t := defaultBaseScanTimeout
	if o.BaseScanTimeout > 0 {
		t = o.BaseScanTimeout
	}
	t = min(t, (o.Timeout-time.Since(started))/2)
	text := int64(maxBaseScanBytes)
	if o.BaseScanBytes > 0 {
		text = o.BaseScanBytes
	}
	return baseLimits{timeout: t, fetch: min(int64(maxChangeHistoryBytes), fetchLimit/2), text: text, file: l.MaxFileBytes}
}

// BaseCandidates are the base paths whose removed lines the review could
// send: files the pull request does not delete, with text hunks and
// removed lines the context kept, sorted and distinct (a copied file and
// its source share one).
func BaseCandidates(c *ChangeContext) []string {
	var out []string
	for _, f := range c.Files {
		if f.Status == ChangeDeleted || f.Binary || !f.HunksKnown || !slices.ContainsFunc(f.Hunks, func(h Hunk) bool { return h.RemovedKept }) {
			continue
		}
		out = append(out, f.BasePath())
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// scanBase scans the merge-base text of the candidates of c in the bare
// repository of an acquisition, before the repository is removed. Its git
// steps run under the scan's own deadline and fetch budget
// (runner.runChange), the analyzer under what remains of that deadline. A
// scan stopped by a budget, without a scanner or with a failed analyzer
// ends with the files not scanned; only an unconfirmed cleanup is
// ErrRecoveryRequired (uncertain is called).
func scanBase(ctx context.Context, runner gitRunner, uncertain func(), c *ChangeContext, root string, scanner BaseScanner, b baseLimits) (result *BaseScan, failure error) {
	out := &BaseScan{SchemaVersion: BaseScanVersion, ChangeDigest: c.Digest, Files: []BaseScanEntry{}}
	paths := BaseCandidates(c)
	for _, p := range paths {
		out.Files = append(out.Files, BaseScanEntry{Path: p, State: BaseNotScanned})
	}
	if len(paths) == 0 {
		return out, nil
	}
	all := func(reason string) (*BaseScan, error) {
		for i := range out.Files {
			if out.Files[i].State == BaseNotScanned && out.Files[i].Reason == "" {
				out.Files[i].Reason = reason
			}
		}
		return out, nil
	}
	if len(paths) > maxBaseScanFiles {
		return all(BaseSizeBudget)
	}
	if scanner == nil {
		return all(BaseScannerMissing)
	}
	if b.timeout < minChangeTimeout || ctx.Err() != nil {
		return all(BaseTimeBudget)
	}
	step, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	start := dirSize(runner.repo)
	over := func() bool { return dirSize(runner.repo)-start > b.fetch }
	run := func(input io.Reader, max int64, args ...string) ([]byte, error) {
		out, err := runner.runChange(ctx, step, over, input, max, args...)
		if errors.Is(err, ErrRecoveryRequired) {
			uncertain()
		}
		return out, err
	}
	stopped := func(err error) (*BaseScan, error) {
		switch {
		case errors.Is(err, ErrRecoveryRequired):
			return nil, err
		case errors.Is(err, errChangeSize):
			return all(BaseSizeBudget)
		case errors.Is(err, errChangeTime):
			return all(BaseTimeBudget)
		}
		return all(BaseBlobUnavailable)
	}
	// The objects: "<merge base>:<path>" names the base version of a path.
	var read []int
	var names strings.Builder
	for i, p := range paths {
		if !scanner.Reads(p) {
			out.Files[i].Reason = BaseNotRead
			continue
		}
		read = append(read, i)
		names.WriteString(c.MergeBase + ":" + p + "\n")
	}
	if len(read) == 0 {
		return out, nil
	}
	listing, err := run(strings.NewReader(names.String()), int64(len(read))*256, "cat-file", "--batch-check")
	if err != nil {
		return stopped(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(listing), "\n"), "\n")
	if len(lines) != len(read) {
		return all(BaseBlobUnavailable)
	}
	var ids []string
	var fetch []int
	var total int64
	for k, i := range read {
		parts := strings.Fields(lines[k])
		if len(parts) != 3 || !objectID.MatchString(parts[0]) || parts[1] != "blob" {
			out.Files[i].Reason = BaseBlobUnavailable
			continue
		}
		size, err := strconv.ParseInt(parts[2], 10, 64)
		switch {
		case err != nil || size < 0:
			out.Files[i].Reason = BaseBlobUnavailable
			continue
		case size > b.file || size > scanner.MaxFileBytes() || total+size > b.text:
			out.Files[i].Reason = BaseSizeBudget
			continue
		}
		total += size
		ids = append(ids, parts[0])
		fetch = append(fetch, i)
	}
	if len(fetch) == 0 {
		return out, nil
	}
	batch, err := run(strings.NewReader(strings.Join(ids, "\n")+"\n"), total+int64(len(ids))*256, "cat-file", "--batch")
	if err != nil {
		return stopped(err)
	}
	work := filepath.Join(root, "base-scan")
	tree := filepath.Join(work, "tree")
	keep := false
	defer func() {
		// An unconfirmed cleanup keeps the tree for inspection, as the
		// acquisition keeps its root (with the bare repository) marked
		// recovery-required. Otherwise base text must not stay beside the
		// snapshot unnoticed: a tree that cannot be removed fails the
		// acquisition, whose own cleanup removes its root.
		if !keep && removeScanTree(work) != nil && failure == nil {
			result, failure = nil, ErrUnavailable
		}
	}()
	if os.Mkdir(work, 0700) != nil || os.Mkdir(tree, 0700) != nil {
		return all(BaseScanFailed)
	}
	written := map[string]int{}
	reader := bytes.NewBuffer(batch)
	for k, i := range fetch {
		data, ok := nextBlob(reader, ids[k])
		if !ok {
			return all(BaseBlobUnavailable)
		}
		if writeFile(tree, paths[i], data, 0o400) != nil {
			// Two base paths one file system cannot tell apart.
			out.Files[i].Reason = BaseScanFailed
			continue
		}
		written[paths[i]] = i
	}
	if reader.Len() != 0 {
		return all(BaseBlobUnavailable)
	}
	left := time.Until(deadlineOf(step))
	if left < minChangeTimeout {
		return all(BaseTimeBudget)
	}
	res := scanner.Scan(step, work, tree, left)
	if res.Uncertain {
		keep = true
		uncertain()
		return nil, ErrRecoveryRequired
	}
	out.Analyzer, out.Version = res.Analyzer, res.Version
	if res.Failed != "" {
		return all(res.Failed)
	}
	for _, h := range res.Hits {
		if _, ok := written[h.Path]; !ok || h.Rule == "" || h.StartLine < 1 || h.EndLine < h.StartLine {
			// A report about a file it was not given: nothing it said can
			// be trusted.
			return all(BaseScanFailed)
		}
	}
	shown := map[string]bool{}
	for _, p := range res.Read {
		if _, ok := written[p]; !ok {
			return all(BaseScanFailed)
		}
		shown[p] = true
	}
	for _, h := range res.Hits {
		f := &out.Files[written[h.Path]]
		f.State = BaseFlagged
		f.Findings = append(f.Findings, BaseFinding{Rule: h.Rule, StartLine: h.StartLine, EndLine: h.EndLine})
	}
	for p, i := range written {
		f := &out.Files[i]
		switch {
		case f.State != BaseNotScanned:
		case shown[p]:
			f.State = BaseClean
		default:
			// Fail closed: the analyzer may skip a file by rules of its own
			// (content sniffing, size, allowlists) without saying so.
			f.Reason = BaseNotRead
		}
		slices.SortFunc(f.Findings, func(a, b BaseFinding) int {
			if a.StartLine != b.StartLine {
				return a.StartLine - b.StartLine
			}
			if a.EndLine != b.EndLine {
				return a.EndLine - b.EndLine
			}
			return strings.Compare(a.Rule, b.Rule)
		})
	}
	return out, nil
}

// deadlineOf is ctx's deadline (now when it has none).
func deadlineOf(ctx context.Context) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Now()
}

// nextBlob reads one "<id> blob <size>\n<data>\n" record of cat-file --batch.
func nextBlob(reader *bytes.Buffer, id string) ([]byte, bool) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, false
	}
	parts := strings.Fields(line)
	if len(parts) != 3 || parts[0] != id || parts[1] != "blob" {
		return nil, false
	}
	size, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || size < 0 || size >= int64(reader.Len()) {
		return nil, false
	}
	data := make([]byte, size)
	if _, err = io.ReadFull(reader, data); err != nil {
		return nil, false
	}
	if d, err := reader.ReadByte(); err != nil || d != '\n' {
		return nil, false
	}
	return data, true
}

// Validate checks a scan result's shape and its binding to digest.
func (b BaseScan) Validate(digest string) error {
	bad := errors.New("base scan is invalid")
	if b.SchemaVersion != BaseScanVersion || b.ChangeDigest != digest || b.Files == nil || len(b.Files) > maxBaseScanFiles {
		return bad
	}
	for i, f := range b.Files {
		if domain.ValidateEvidencePath(f.Path) != nil || (i > 0 && b.Files[i-1].Path >= f.Path) {
			return bad
		}
		switch f.State {
		case BaseClean:
			if f.Reason != "" || len(f.Findings) != 0 {
				return bad
			}
		case BaseFlagged:
			if f.Reason != "" || len(f.Findings) == 0 {
				return bad
			}
		case BaseNotScanned:
			if !slices.Contains([]string{BaseScannerMissing, BaseTimeBudget, BaseSizeBudget, BaseBlobUnavailable, BaseNotRead, BaseScanFailed}, f.Reason) || len(f.Findings) != 0 {
				return bad
			}
		default:
			return bad
		}
		for _, x := range f.Findings {
			if x.Rule == "" || len(x.Rule) > 128 || x.StartLine < 1 || x.EndLine < x.StartLine {
				return bad
			}
		}
	}
	return nil
}

// writeBaseScan stores b beside the change context.
func writeBaseScan(root string, b *BaseScan) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, BaseScanFile), raw, 0o600)
}

// LoadBaseScan reads the base scan of a pull request's snapshot root (a
// pinned retry) for the change context with digest; nil when the snapshot
// has none (acquired before base scans) or it does not validate, which
// leaves every file not recorded (Verdict).
func LoadBaseScan(root, digest string) *BaseScan {
	f, err := os.Open(filepath.Join(root, BaseScanFile))
	if err != nil {
		return nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxChangeFileBytes+1))
	var b BaseScan
	if err != nil || len(raw) > maxChangeFileBytes || domain.DecodeStrict(raw, &b) != nil || b.Validate(digest) != nil {
		return nil
	}
	return &b
}
