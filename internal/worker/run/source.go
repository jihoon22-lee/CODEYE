package run

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

func (w *worker) limits() source.Limits {
	l := w.hello.Limits
	if l.MaxFiles <= 0 || l.MaxFileBytes <= 0 || l.MaxTotalBytes < l.MaxFileBytes || l.Retries < 0 || l.Retries > 5 {
		return source.DefaultLimits()
	}
	return source.Limits{MaxFiles: l.MaxFiles, MaxFileBytes: l.MaxFileBytes, MaxTotalBytes: l.MaxTotalBytes, Retries: l.Retries}
}

// acquire fixes the attempt input: a pinned retry only Loads the cached
// snapshot (never re-acquires); otherwise source acquisition reads local or Git
// source. The intent is journaled before any acquisition call (Git runs subprocesses that are
// not individually journaled). It returns a reason code on failure.
func (w *worker) acquire(a *attempt) string {
	job := a.job
	if err := w.startIntent(a, workerproto.IntentSourceAcquireStarted, "", 0); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			// The opening record may exist even though acquisition never ran.
			w.finishAcquisition(a, nodeproto.ReasonSourceUnavailable)
		}
		return nodeproto.ReasonSourceUnavailable
	}
	var (
		s      source.Snapshot
		err    error
		reason string
	)
	switch {
	case job.Snapshot != nil:
		reason = nodeproto.ReasonSnapshotUnavailable
		if job.Snapshot.Root == "" {
			err = source.ErrUnavailable
			break
		}
		s, err = source.Load(a.ctx, job.Snapshot.Root, job.Snapshot.ManifestDigest)
		if err == nil && job.PullRequest != nil && job.PullRequest.ChangeContext {
			// A pinned retry takes the change its acquisition computed,
			// with the scan of its merge-base text (none: not recorded), and
			// applies the base settings it read.
			s.Change = source.LoadChangeContext(s.Root, job.PullRequest.BaseSHA, job.PullRequest.HeadSHA)
			if job.PullRequest.RemovedScan && s.Change.Available() {
				s.BaseScan = source.LoadBaseScan(s.Root, s.Change.Digest)
			}
			if job.RepositorySettings {
				s.BaseSettings = source.LoadBaseSettings(s.Root, job.PullRequest.BaseSHA)
			}
		}
		if err == nil {
			dest := filepath.Join(w.hello.DataRoot, "ws-"+job.Attempt.ID)
			if err = source.CloneWorkspace(a.ctx, s, dest); err == nil {
				s.WorkspaceDir = dest
			}
		}
		if errors.Is(err, source.ErrIntegrity) {
			reason = nodeproto.ReasonSnapshotIntegrityFailed
		}
	case job.Source.Kind == "local":
		if err = source.CheckProtected(job.Source.ApprovedRoot, job.Source.RelativePath, job.Source.ProtectedDirs); err == nil {
			// The files withheld for a secret-like name are scanned for
			// secrets while they are read, never copied (A159).
			s, err = source.AcquireLocalScanned(a.ctx, job.Source.ApprovedRoot, job.Source.RelativePath, w.hello.DataRoot, w.limits(), w.baseScanner(a))
		}
		reason = sourceReason(err)
	case job.Source.Kind == "git":
		if w.hello.GitExecutable == "" || job.Source.AllowedHost == "" || (w.hello.Offline && github.PublicHost(job.Source.AllowedHost)) {
			err, reason = source.ErrUnsupported, nodeproto.ReasonSourceUnsupported
			break
		}
		opts := source.GitOptions{Executable: w.hello.GitExecutable, AllowedHost: job.Source.AllowedHost, AllowedLocalRoot: job.Source.AllowedLocalRoot, Timeout: 10 * time.Minute, CABundle: w.hello.CABundle}
		personal := job.Source.CredentialKind != ""
		token, why := fetchToken(job.Source, w.hello.GitCredentialFile)
		if why != "" {
			err, reason = source.ErrUnavailable, why
			break
		}
		opts.Token = token
		a.anyProc.Store(true)
		// The files withheld for a secret-like name are scanned for secrets
		// before the repository is removed (A159).
		opts.ScanWithheld, opts.BaseScanner = true, w.baseScanner(a)
		branch := job.Source.Branch
		if pr := job.PullRequest; pr != nil {
			// A pull request names its own head; the project's branch is not fetched.
			opts.PullRequest, opts.ExpectSHA, branch = pr.Number, pr.HeadSHA, ""
			if pr.ChangeContext {
				// Only a controller that reads change contexts gets records
				// with one.
				opts.BaseSHA, opts.BaseSettings = pr.BaseSHA, job.RepositorySettings
				// The merge-base text is scanned with the node's secrets
				// analyzer before any removed line may be sent (A116).
				opts.ScanBase = pr.RemovedScan
				opts.BaseScanner = w.baseScanner(a)
			}
		}
		s, err = source.AcquireGit(a.ctx, job.Source.RepositoryURL, branch, w.hello.DataRoot, w.limits(), opts)
		reason = sourceReason(err)
		if personal {
			reason = personalReason(err, reason)
		}
	default:
		err, reason = source.ErrUnsupported, nodeproto.ReasonSourceUnsupported
	}
	result := "ok"
	if err != nil {
		var limit *source.LimitError
		if errors.As(err, &limit) {
			w.log("warn", reason, limit.Error())
		}
		result = reason
		if errors.Is(err, source.ErrRecoveryRequired) {
			a.uncertain.Store(true)
			result = "recovery_required"
		}
	}
	w.finishAcquisition(a, result)
	if err != nil {
		return reason
	}
	a.snapshot = s
	if a.workspace == "" {
		a.workspace = s.WorkspaceDir
	}
	return ""
}

func (w *worker) finishAcquisition(a *attempt, result string) {
	id, epoch := a.ref()
	w.finishJournal(a, &workerproto.Intent{AttemptID: id, Epoch: epoch, Kind: workerproto.IntentSourceAcquireDone, Result: result})
}

// baseScanner is the secrets analyzer the acquisition scans a pull
// request's merge-base text with: the node's configured one of the job's
// analysis handler, run on the executor (not journaled one by one: the
// acquisition's intent covers it, as it covers the acquisition's other
// processes). Nil when the handler has none; every file is then not
// scanned (tool_not_configured).
func (w *worker) baseScanner(a *attempt) source.BaseScanner {
	if w.registry == nil {
		return nil
	}
	h, ok := w.registry.Lookup(nodeproto.AnalysisCapability(a.job.Profile))
	if !ok {
		return nil
	}
	ts := analysis.TreeScannerOf(h)
	if ts == nil {
		return nil
	}
	return treeScanner{scanner: ts, runner: w.runner, onStart: func() { a.anyProc.Store(true) }}
}

// treeScanner runs an analysis.TreeScanner for the acquisition.
type treeScanner struct {
	scanner analysis.TreeScanner
	runner  executor.Runner
	onStart func()
}

func (t treeScanner) Reads(p string) bool { return t.scanner.Reads(p) }

func (t treeScanner) MaxFileBytes() int64 { return t.scanner.MaxFileBytes() }

func (t treeScanner) Scan(ctx context.Context, work, tree string, timeout time.Duration) source.BaseScanRun {
	t.onStart()
	return t.scanner.ScanTree(ctx, t.runner, work, tree, timeout)
}

// fetchToken is the token a Git fetch sends: for a personal-token job the
// owner's personal token, or no fetch at all with the reason (A128): never
// the platform token, never anonymous. Any other job reads the platform
// file's entry for the host ("" is anonymous).
func fetchToken(src workerproto.JobSource, platformFile string) (string, string) {
	if src.CredentialKind != "" {
		return personalToken(src)
	}
	return source.ReadHostToken(platformFile, src.AllowedHost), ""
}

// personalToken reads the host's entry of the owner's token file the agent
// named for this job, or says why the fetch cannot use it.
func personalToken(src workerproto.JobSource) (string, string) {
	if src.CredentialKind != workerproto.CredentialPersonal || src.CredentialFile == "" {
		return "", nodeproto.ReasonPersonalTokenNotAvailableOnNode
	}
	token, err := github.UserHostToken(src.CredentialFile, src.AllowedHost)
	if err != nil {
		return "", nodeproto.ReasonGitPersonalTokenUnavailable
	}
	return token, ""
}

// personalReason names a personal-token fetch's authentication failure:
// the host refused the token (401) or did not show the repository to its
// account (not found, 403). Other failures keep their reason.
func personalReason(err error, reason string) string {
	switch {
	case errors.Is(err, source.ErrAuthRefused):
		return nodeproto.ReasonGitPersonalTokenRejected
	case errors.Is(err, source.ErrAuthRequired):
		return nodeproto.ReasonGitPersonalTokenNoAccess
	}
	return reason
}
