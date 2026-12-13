package source

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Secrets scan of the files withheld for a secret-like name (decision
// A159, docs/SECURITY.md#소스와-네트워크). The snapshot leaves out .env,
// *.pem, credentials.json and the like by name (exclusion), so neither a
// tool nor the model ever reads them, and before this scan nothing checked
// them for secrets either. The acquisition, which is the only component
// that reads them, writes the bytes of every withheld regular file into a
// scratch tree under the acquisition root (beside, never inside, the
// snapshot and the work copy), runs the node's secrets analyzer over it
// (the BaseScanner of the merge-base scan, the head scan's configuration)
// and removes the tree before the snapshot is finalized. Only the analyzer's
// reports leave: the rule and the lines, never the value, a part of it or a
// hash. The result (WithheldScan) sits beside the manifest and a pinned
// retry reads it back (Load). The secrets analyzer task carries it into its
// envelope (obsdoc secret_named_files), where the report reads it.
//
// It never decides whether the acquisition succeeds: a missing scanner, a
// budget or a failed scan leaves the files not scanned with a reason. Only
// an unconfirmed process cleanup is ErrRecoveryRequired, and a scratch tree
// that cannot be removed fails the acquisition (its cleanup then removes the
// acquisition root), so no withheld text stays on disk unnoticed.

// WithheldScanFile is the scan result of a snapshot, beside its manifest.
const WithheldScanFile = "withheld-scan.json"

// WithheldScanVersion is the document version.
const WithheldScanVersion = "0.1"

// Why a withheld entry was not scanned, besides the BaseScanEntry reasons
// (tool_not_configured, time_budget, size_budget, path_not_read,
// scan_failed).
const (
	// WithheldUnreadable: the file could not be read (permissions, a read
	// error, a Git object that could not be read).
	WithheldUnreadable = "unreadable"
	// WithheldNotFile: a directory withheld by its name (a credential
	// directory such as .ssh, or a directory named like a secret file);
	// what is inside it is not listed.
	WithheldNotFile = "directory_not_scanned"
	// WithheldCredentialDirectory: a file inside a credential directory
	// (Git lists them one by one); only files withheld by their own name
	// are scanned.
	WithheldCredentialDirectory = "credential_directory_not_scanned"
)

// Budgets of the withheld-file scan.
const (
	defaultWithheldScanTimeout = time.Minute
	// maxWithheldScanBytes bounds the withheld text held and written.
	maxWithheldScanBytes = 16 << 20
	// maxWithheldScanFiles bounds the files listed.
	maxWithheldScanFiles = 4096
)

// WithheldScan is the scan result of the files withheld by name.
type WithheldScan struct {
	SchemaVersion string `json:"schema_version"`
	// ManifestDigest binds the result to the snapshot whose withheld
	// entries it lists.
	ManifestDigest string `json:"snapshot_manifest_digest"`
	// Analyzer and Version name the analyzer that ran ("" when none did).
	Analyzer string `json:"analyzer,omitempty"`
	Version  string `json:"version,omitempty"`
	// Files are the withheld entries by path, sorted: clean, flagged with
	// the analyzer's reports, or not scanned with the reason.
	Files []BaseScanEntry `json:"files"`
}

// withheldCandidate reports an entry the scan lists: withheld for its
// name or its credential directory.
func withheldCandidate(e Entry) bool {
	return e.ExcludedReason == "secret_file_policy" || e.ExcludedReason == "credential_directory"
}

// withheldScannable reports an entry whose bytes the scan reads.
func withheldScannable(e Entry) bool {
	return e.ExcludedReason == "secret_file_policy" && e.Kind == "file"
}

// withheldText is the text of the scannable withheld files the acquisition
// read, by path, and why the others were not read.
type withheldText struct {
	data   map[string][]byte
	reason map[string]string
	total  int64
}

func newWithheldText() *withheldText {
	return &withheldText{data: map[string][]byte{}, reason: map[string]string{}}
}

// room reports whether a file of size may still be held; when not, the
// file is recorded as over the size budget.
func (w *withheldText) room(p string, size int64, scanner BaseScanner) bool {
	limit := int64(maxWithheldScanBytes)
	if scanner != nil {
		limit = min(limit, scanner.MaxFileBytes())
	}
	if size < 0 || size > limit || w.total+size > maxWithheldScanBytes {
		w.reason[p] = BaseSizeBudget
		return false
	}
	return true
}

func (w *withheldText) add(p string, b []byte) {
	w.data[p] = b
	w.total += int64(len(b))
}

// scanWithheld scans the withheld entries of m with the text read for them
// and returns the per-entry result (nil when m withholds nothing by name).
// The text is dropped when it returns. uncertain is called when a process
// cleanup was not confirmed (ErrRecoveryRequired, the tree is kept for
// inspection like the acquisition root).
func scanWithheld(ctx context.Context, root string, m Manifest, text *withheldText, scanner BaseScanner, timeout time.Duration, uncertain func()) (result *WithheldScan, failure error) {
	defer func() { text.data, text.total = nil, 0 }()
	out := &WithheldScan{SchemaVersion: WithheldScanVersion, Files: []BaseScanEntry{}}
	index := map[string]int{}
	for _, e := range m.Entries {
		if !withheldCandidate(e) {
			continue
		}
		if len(out.Files) == maxWithheldScanFiles {
			break
		}
		f := BaseScanEntry{Path: e.Path, State: BaseNotScanned}
		switch {
		case e.Kind != "file":
			f.Reason = WithheldNotFile
		case !withheldScannable(e):
			f.Reason = WithheldCredentialDirectory
		case text.reason[e.Path] != "":
			f.Reason = text.reason[e.Path]
		case scanner == nil:
			f.Reason = BaseScannerMissing
		case !scanner.Reads(e.Path):
			f.Reason = BaseNotRead
		default:
			if _, ok := text.data[e.Path]; !ok {
				f.Reason = WithheldUnreadable
				break
			}
			index[e.Path] = len(out.Files)
		}
		out.Files = append(out.Files, f)
	}
	if len(out.Files) == 0 {
		return nil, nil
	}
	slices.SortFunc(out.Files, func(a, b BaseScanEntry) int { return strings.Compare(a.Path, b.Path) })
	for i, f := range out.Files {
		if _, ok := index[f.Path]; ok {
			index[f.Path] = i
		}
	}
	all := func(reason string) (*WithheldScan, error) {
		for _, i := range index {
			if out.Files[i].State == BaseNotScanned && out.Files[i].Reason == "" {
				out.Files[i].Reason = reason
			}
		}
		return out, nil
	}
	if len(index) == 0 {
		return out, nil
	}
	if timeout < minChangeTimeout || ctx.Err() != nil {
		return all(BaseTimeBudget)
	}
	step, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	work := filepath.Join(root, "withheld-scan")
	tree := filepath.Join(work, "tree")
	keep := false
	defer func() {
		// Withheld text must not stay beside the snapshot: a tree that
		// cannot be removed fails the acquisition, whose cleanup removes
		// its root. An unconfirmed cleanup keeps it for inspection.
		if !keep && removeScanTree(work) != nil && failure == nil {
			result, failure = nil, ErrUnavailable
		}
	}()
	if os.Mkdir(work, 0700) != nil || os.Mkdir(tree, 0700) != nil {
		return all(BaseScanFailed)
	}
	written := map[string]int{}
	for p, i := range index {
		if writeFile(tree, p, text.data[p], 0o400) != nil {
			out.Files[i].Reason = BaseScanFailed
			continue
		}
		written[p] = i
	}
	if len(written) == 0 {
		return out, nil
	}
	res := scanner.Scan(step, work, tree, time.Until(deadlineOf(step)))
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

// WithheldReasons are the reasons a withheld entry was not scanned.
var WithheldReasons = []string{BaseScannerMissing, BaseTimeBudget, BaseSizeBudget, BaseNotRead, BaseScanFailed, WithheldUnreadable, WithheldNotFile, WithheldCredentialDirectory}

// Validate checks a scan result's shape and its binding to digest.
func (w WithheldScan) Validate(digest string) error {
	bad := errors.New("withheld scan is invalid")
	if w.SchemaVersion != WithheldScanVersion || w.ManifestDigest != digest || w.Files == nil || len(w.Files) == 0 || len(w.Files) > maxWithheldScanFiles {
		return bad
	}
	return ValidateWithheldEntries(w.Files)
}

// ValidateWithheldEntries checks withheld entries: sorted unique paths, and
// findings, reasons and states that agree.
func ValidateWithheldEntries(files []BaseScanEntry) error {
	bad := errors.New("withheld entries are invalid")
	for i, f := range files {
		if domain.ValidateEvidencePath(f.Path) != nil || (i > 0 && files[i-1].Path >= f.Path) {
			return bad
		}
		switch f.State {
		case BaseClean:
			if f.Reason != "" || len(f.Findings) != 0 {
				return bad
			}
		case BaseFlagged:
			if f.Reason != "" || len(f.Findings) == 0 || len(f.Findings) > 1024 {
				return bad
			}
		case BaseNotScanned:
			if !slices.Contains(WithheldReasons, f.Reason) || len(f.Findings) != 0 {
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

// writeWithheldScan stores w beside the manifest.
func writeWithheldScan(root string, w *WithheldScan) error {
	raw, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, WithheldScanFile), raw, 0o600)
}

// LoadWithheldScan reads the withheld-file scan of a snapshot root for the
// manifest with digest; nil when the snapshot has none (it withholds
// nothing by name, or was acquired before these scans) or it does not
// validate.
func LoadWithheldScan(root, digest string) *WithheldScan {
	f, err := os.Open(filepath.Join(root, WithheldScanFile))
	if err != nil {
		return nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxChangeFileBytes+1))
	var w WithheldScan
	if err != nil || len(raw) > maxChangeFileBytes || domain.DecodeStrict(raw, &w) != nil || w.Validate(digest) != nil {
		return nil
	}
	return &w
}

// finishWithheld binds a scan result to the finalized snapshot and stores
// it.
func finishWithheld(s *Snapshot, w *WithheldScan) error {
	if w == nil {
		return nil
	}
	w.ManifestDigest = s.Digest
	if err := writeWithheldScan(s.Root, w); err != nil {
		return ErrUnavailable
	}
	s.WithheldScan = w
	return nil
}
