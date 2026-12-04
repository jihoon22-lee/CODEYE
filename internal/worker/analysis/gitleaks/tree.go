package gitleaks

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Scan of the merge-base text of a pull request (A116,
// docs/ANALYZERS.md#gitleaks): the acquisition writes the base version of
// the changed files whose removed lines the review could send into a tree
// at their base paths, and gitleaks scans it with the head scan's argv,
// configuration and report template. Nothing of the repository configures
// it: the tree holds no ignore file (Reads), and the head's
// .gitleaksignore names head lines, so it is not applied. Like the head
// scan, no secret value leaves the process; only the rule and the lines
// are kept.
//
// gitleaks skips files by rules of its own without reporting them (a
// global allowlist path, content it sniffs as binary or an archive, a file
// it cannot open), so "no finding" alone does not mean a file was read.
// Each scan therefore appends a line holding a random mark, new for every
// scan, to the end of every file of the tree, and adds one rule matching
// only that mark to the configuration. A file counts as read
// (BaseScanRun.Read) only when its mark is reported on its last line; the
// mark reports are not findings.
//
// The mark shows that the last piece of a file was read, not that every
// match in it was seen: gitleaks 8.30.1 reads a file in pieces
// (sources/file.go: a read of up to 100,000 bytes, then up to 25,000 more
// bytes until a blank line, common.go readUntilSafeBoundary) and does not
// report a match across a cut. A file of at most pieceBytes, its mark
// included, is one piece: the first read takes it whole from the open
// file (Fragments identifies archives by name, so nothing reads before
// it). So the acquisition writes no larger file (MaxFileBytes), a larger
// marked file never counts as read, and a version outside the tested
// series, whose pieces may differ, is not a scan.

var _ analysis.TreeScanner = (*Analyzer)(nil)

// treeStdoutLimit bounds the report of a tree scan: one read-mark record
// for every file read (at most domain.MaxPullRequestFiles, paths of over
// 1,000 bytes included) and the findings. A longer one is not read and the
// scan does not count.
const treeStdoutLimit = 4 << 20

// readMarkRule is the rule ID of the read mark.
const readMarkRule = "codeye-read-mark"

// pieceBytes is the first read of a file by the tested gitleaks
// (defaultBufferSize of sources/file.go in 8.30.1).
const pieceBytes = 100_000

// markLineBytes bounds what markTree appends: a newline, the mark
// ("codeyereadmark" and 32 hex digits) and its newline.
const markLineBytes = 1 + 14 + 32 + 1

// treeSeries is the gitleaks series whose pieces pieceBytes describes.
const treeSeries = "8.30."

// MaxFileBytes implements analysis.TreeScanner.
func (a *Analyzer) MaxFileBytes() int64 { return pieceBytes - markLineBytes }

// readMarkConfig is the scan configuration: Config and the read-mark rule.
func readMarkConfig(mark string) string {
	return Config + "\n[[rules]]\nid = \"" + readMarkRule + "\"\ndescription = \"CODEYE read mark: shows that a file was read whole\"\nregex = '''" + mark + "'''\n"
}

// newReadMark is a random mark no file of a repository can hold: every hex
// digit twice, in a random order (about 104 bits). Its characters are the
// same in every mark, so the entropy gitleaks reports with each mark
// record is too, and the stored report does not change from run to run.
func newReadMark() (string, error) {
	digits := []byte(strings.Repeat("0123456789abcdef", 2))
	for i := len(digits) - 1; i > 0; i-- {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		k := int(j.Int64())
		digits[i], digits[k] = digits[k], digits[i]
	}
	return "codeyereadmark" + string(digits), nil
}

// markTree appends the mark on a line of its own to every regular file of
// tree, and returns the line it is on by tree path; the line is 0 for a
// file that the mark makes larger than one piece (never read whole).
func markTree(tree, mark string) (map[string]int, error) {
	lines := map[string]int{}
	err := filepath.WalkDir(tree, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return errors.New("not a regular file")
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		add := mark + "\n"
		n := bytes.Count(data, []byte("\n")) + 1
		if len(data) > 0 && data[len(data)-1] != '\n' {
			add, n = "\n"+add, n+1
		}
		rel, err := filepath.Rel(tree, p)
		if err != nil {
			return err
		}
		if err := os.Chmod(p, 0o600); err != nil {
			return err
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		_, werr := f.WriteString(add)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		lines[filepath.ToSlash(rel)] = n
		if len(data)+len(add) > pieceBytes {
			lines[filepath.ToSlash(rel)] = 0
		}
		return werr
	})
	return lines, err
}

// Reads implements analysis.TreeScanner: gitleaks skips a path of its
// default global allowlist without reading it, and reads the ignore file
// at the scan root as its ignore list, never as text.
func (a *Analyzer) Reads(p string) bool {
	return p != IgnoreFile(".") && !Allowlisted(p)
}

// ScanTree implements analysis.TreeScanner: `gitleaks version`, then one
// scan of tree as the root "." (its cwd), the configuration, template and
// empty ignore directory written into work/conf. The scan counts only
// when gitleaks exited 0 with no finding or ExitCodeLeaks with findings,
// both streams were read whole, the report parsed line by line with its
// trailer, and every process's cleanup was confirmed; a process past
// timeout is time_budget, a report past treeStdoutLimit size_budget,
// anything else scan_failed.
func (a *Analyzer) ScanTree(ctx context.Context, runner executor.Runner, work, tree string, timeout time.Duration) source.BaseScanRun {
	out := source.BaseScanRun{Analyzer: Name}
	deadline := time.Now().Add(timeout)
	conf, tmp := filepath.Join(work, "conf"), filepath.Join(work, "tmp")
	ignore := filepath.Join(conf, "ignore")
	var cfg, tmpl string
	mark, err := newReadMark()
	ok := err == nil && os.Mkdir(conf, 0o700) == nil && os.Mkdir(ignore, 0o700) == nil && os.Mkdir(tmp, 0o700) == nil
	if ok {
		cfg, tmpl = filepath.Join(conf, "codeye-gitleaks.toml"), filepath.Join(conf, "report.tmpl")
		ok = analysis.WriteFileExclusive(cfg, []byte(readMarkConfig(mark))) == nil && analysis.WriteFileExclusive(tmpl, []byte(Template)) == nil
	}
	var marks map[string]int
	if ok {
		marks, err = markTree(tree, mark)
		ok = err == nil
	}
	if !ok {
		out.Failed = source.BaseScanFailed
		return out
	}
	env := a.tool.Env(nil)
	redact := append(govet.RedactForms([]string{work}), a.tool.Masked()...)
	spec := func(limit time.Duration, stdout int64, args ...string) executor.Spec {
		exe, argv := a.tool.Command(args...)
		return executor.Spec{Executable: exe, Args: argv, WorkspaceRoot: work, Dir: tree, TempParent: tmp, Env: env, Timeout: limit,
			StdoutLimit: stdout, StderrLimit: 64 << 10, Redact: redact}
	}
	ended := func(r executor.Result) (stop bool) {
		switch {
		case r.Cleanup == executor.CleanupUncertain:
			out.Uncertain = true
		case r.Status == executor.StatusTimedOut || r.Status == executor.StatusCancelled:
			out.Failed = source.BaseTimeBudget
		case r.Status != executor.StatusExited || r.ExitCode == nil:
			out.Failed = source.BaseScanFailed
		default:
			return false
		}
		if out.Failed == "" {
			out.Failed = source.BaseScanFailed
		}
		return true
	}
	left := func() time.Duration { return time.Until(deadline) }
	if left() <= 0 {
		out.Failed = source.BaseTimeBudget
		return out
	}
	v := runner.Run(ctx, spec(min(anypack.ProbeTimeout, left()), 64<<10, "version"))
	if ended(v) {
		return out
	}
	version, parsed := ParseVersion(v.Stdout.Data)
	if !pack.ExitedZero(&v) || !parsed {
		out.Failed = source.BaseScanFailed
		return out
	}
	out.Version = version
	if !strings.HasPrefix(version, treeSeries) {
		out.Failed = source.BaseScanFailed
		return out
	}
	if left() <= 0 {
		out.Failed = source.BaseTimeBudget
		return out
	}
	r := runner.Run(ctx, spec(left(), treeStdoutLimit, ScanArgs(".", cfg, ignore, tmpl)...))
	if ended(r) {
		return out
	}
	if r.Stdout.Truncated || r.Stdout.Incomplete {
		out.Failed = source.BaseSizeBudget
		return out
	}
	if r.Stderr.Incomplete {
		out.Failed = source.BaseScanFailed
		return out
	}
	st := parseStdout(r.Stdout.Data)
	code := *r.ExitCode
	if st.Trailer < 0 || st.Trailer != len(st.Findings) || st.ShapeErrors != 0 || st.UnparsedBytes != 0 || st.Records != len(st.Findings) ||
		(code == 0) != (len(st.Findings) == 0) || (code != 0 && code != ExitCodeLeaks) {
		out.Failed = source.BaseScanFailed
		return out
	}
	read := map[string]bool{}
	for _, f := range st.Findings {
		p := filepath.ToSlash(strings.TrimPrefix(f.File, "./"))
		if domain.ValidateEvidencePath(p) != nil {
			out.Failed, out.Hits = source.BaseScanFailed, nil
			return out
		}
		if f.Rule != readMarkRule {
			out.Hits = append(out.Hits, source.BaseHit{Path: p, Rule: f.Rule, StartLine: f.StartLine, EndLine: f.EndLine})
			continue
		}
		line, ok := marks[p]
		if !ok {
			out.Failed, out.Hits = source.BaseScanFailed, nil
			return out
		}
		if line > 0 && f.StartLine == line && f.EndLine == line {
			// Elsewhere (a file cut short, say) the mark shows nothing.
			read[p] = true
		}
	}
	out.Read = slices.Sorted(maps.Keys(read))
	return out
}
