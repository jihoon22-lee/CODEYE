package gitleaks

import (
	"context"
	"os"
	"path/filepath"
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

var _ analysis.TreeScanner = (*Analyzer)(nil)

// treeStdoutLimit bounds the report of a tree scan (about 7,000
// findings); a longer one is not read and the scan does not count.
const treeStdoutLimit = 1 << 20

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
	ok := os.Mkdir(conf, 0o700) == nil && os.Mkdir(ignore, 0o700) == nil && os.Mkdir(tmp, 0o700) == nil
	if ok {
		cfg, tmpl = filepath.Join(conf, "codeye-gitleaks.toml"), filepath.Join(conf, "report.tmpl")
		ok = analysis.WriteFileExclusive(cfg, []byte(Config)) == nil && analysis.WriteFileExclusive(tmpl, []byte(Template)) == nil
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
	for _, f := range st.Findings {
		p := filepath.ToSlash(strings.TrimPrefix(f.File, "./"))
		if domain.ValidateEvidencePath(p) != nil {
			out.Failed, out.Hits = source.BaseScanFailed, nil
			return out
		}
		out.Hits = append(out.Hits, source.BaseHit{Path: p, Rule: f.Rule, StartLine: f.StartLine, EndLine: f.EndLine})
	}
	return out
}
