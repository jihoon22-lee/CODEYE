// Package reportsvc publishes structured reports on the controller. It loads the
// run's structured state, re-hashes every artifact byte it reads from the
// artifact store, builds the report with internal/report and stores it in the
// same transaction that settles the run. It is safe to run repeatedly and from
// several controllers: publication is keyed by the builder input digest and
// fenced by the attempt lease epoch.
package reportsvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/artifactstore"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

// recordedStages is the small, authoritative projection for progress reads.
// Do not send text or call a missing/rejected record a worker observation.
func recordedStages(r report.Report) map[string]string {
	if r.Analysis == nil || r.Analysis.Assessment == nil {
		return nil
	}
	out := make(map[string]string, len(r.Analysis.Stages))
	for _, stage := range r.Analysis.Stages {
		if stage.Recorded {
			out[stage.ID] = stage.Status
		}
	}
	return out
}

// Store is the persistence the publisher needs.
type Store interface {
	PendingReports(ctx context.Context, limit int) ([]string, error)
	LoadPublication(ctx context.Context, runID string) (postgres.Publication, error)
	PublishReport(ctx context.Context, in postgres.ReportPublication) (postgres.ReportRecord, bool, error)
	RejectPublication(ctx context.Context, runID, attemptID string, epoch int64, expect domain.RunStatus, reason string, inputDigest *string) error
}

// Publisher publishes pending reports.
type Publisher struct {
	Store     Store
	Artifacts *artifactstore.Store
	Registry  *report.Registry
	Now       func() time.Time
	Log       *slog.Logger

	// deferred holds the attempts whose early publication waits for the
	// cleanup confirmation (see manifestClaimsCleanup), so a waiting run's
	// manifest is read once per controller, not on every pass.
	deferred sync.Map
}

// Outcome of one run's publication attempt.
type Outcome string

const (
	OutcomePublished Outcome = "published"
	OutcomeReplayed  Outcome = "replayed"
	OutcomeRejected  Outcome = "rejected"
	OutcomeSkipped   Outcome = "skipped"
)

// ErrTransient marks failures worth retrying on the next pass (I/O, DB).
var ErrTransient = errors.New("report_publication_transient")

// Reconcile publishes every pending report once. It returns how many runs it
// published and the first transient error (the rest of the batch still runs).
func (p *Publisher) Reconcile(ctx context.Context) (int, error) {
	ids, err := p.Store.PendingReports(ctx, 50)
	if err != nil {
		return 0, err
	}
	published := 0
	var first error
	for _, id := range ids {
		out, err := p.PublishRun(ctx, id)
		if err != nil {
			if first == nil {
				first = err
			}
			p.log().Warn("report publication deferred", "run_id", id, "error_class", errorClass(err))
			continue
		}
		if out == OutcomePublished {
			published++
		}
		if out != OutcomeSkipped {
			p.log().Info("report publication", "run_id", id, "outcome", string(out))
		}
	}
	return published, first
}

func (p *Publisher) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return p.Log
}

// finalStatus maps the observed run status to the builder's FinalStatus.
func finalStatus(s domain.RunStatus) (string, bool) {
	switch s {
	case domain.RunFinalizing:
		return "", true
	case domain.RunCancelRequested, domain.RunCancelling, domain.RunCancelled:
		return report.StatusCancelled, true
	case domain.RunFailed:
		return report.StatusFailed, true
	}
	return "", false
}

// PublishRun builds and stores the report of one run's current attempt.
func (p *Publisher) PublishRun(ctx context.Context, runID string) (Outcome, error) {
	pub, err := p.Store.LoadPublication(ctx, runID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrConflict) {
			return OutcomeSkipped, nil
		}
		return "", fmt.Errorf("%w: load: %v", ErrTransient, err)
	}
	final, ok := finalStatus(pub.Run.Status)
	a := pub.Attempt
	// A finished attempt whose cleanup the node could not confirm is
	// published like a finalizing run (the builder adds the cleanup_uncertain
	// limitation); its run stays recovery_required until a person or the node
	// confirms the cleanup (A140).
	unconfirmed := pub.Run.Status == domain.RunRecoveryRequired && a.FinishedUnconfirmed()
	if unconfirmed {
		if _, wait := p.deferred.Load(a.ID); wait {
			return OutcomeSkipped, nil
		}
		wait, err := p.manifestClaimsCleanup(pub)
		if err != nil {
			return "", err
		}
		if wait {
			p.deferred.Store(a.ID, struct{}{})
			return OutcomeSkipped, nil
		}
		final, ok = "", true
	}
	if !ok || (!unconfirmed && (a.Status != "released" || a.Cleanup != "confirmed")) || pub.Snapshot.ManifestDigest == nil {
		return OutcomeSkipped, nil
	}
	reject := func(reason string, digest *string) (Outcome, error) {
		err := p.Store.RejectPublication(ctx, runID, a.ID, a.Epoch, pub.Run.Status, reason, digest)
		switch {
		case err == nil:
			return OutcomeRejected, nil
		case errors.Is(err, domain.ErrStaleAttempt):
			return OutcomeSkipped, nil
		}
		return "", fmt.Errorf("%w: reject: %v", ErrTransient, err)
	}
	if p.Artifacts == nil {
		return "", fmt.Errorf("%w: artifact store not configured", ErrTransient)
	}
	if pub.SourceManifest == nil {
		return reject("source_manifest_unavailable", nil)
	}
	src, ok, err := p.read(*pub.SourceManifest)
	if err != nil {
		return "", err
	}
	if !ok {
		return reject("source_manifest_integrity_failed", nil)
	}
	project := &report.ProjectInfo{Name: pub.ProjectName, Source: pub.SourceLocation}
	if pub.StartedAt != nil {
		project.StartedAt = pub.StartedAt.UTC().Format(time.RFC3339Nano)
	}
	if pub.FinishedAt != nil {
		project.FinishedAt = pub.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	in := report.Input{Project: project, ReportID: domain.NewID(), Revision: pub.NextRevision, Now: p.now(),
		Run:      report.RunFacts{AnalysisRevision: pub.AnalysisRevision, ID: pub.Run.ID, ProjectID: pub.Run.ProjectID, Profile: pub.Profile, ScopeKind: pub.ScopeKind, FinalStatus: final, ScopePaths: pub.ScopePaths},
		Snapshot: report.SnapshotFacts{ID: pub.Snapshot.ID, ManifestDigest: *pub.Snapshot.ManifestDigest, Consistency: pub.Snapshot.Consistency, SourceSHA: pub.Snapshot.SourceSHA},
		Attempt: report.AttemptFacts{ID: a.ID, Number: a.Number, Epoch: a.Epoch, Cleanup: a.Cleanup, Reason: a.CompletionReason,
			CompletionStatus: "not_recorded"},
		SourceManifest: src, Bodies: map[string][]byte{}, PullRequest: pub.PullRequest}
	if c := pub.SourceCredential; c != nil {
		in.SourceCredential = &report.SourceCredential{Kind: c.Kind, Host: c.Host}
	}
	if a.CompletionStatus != nil {
		in.Attempt.CompletionStatus = *a.CompletionStatus
	}
	for _, rv := range pub.Reviews {
		in.Reviews = append(in.Reviews, reviewFact(rv))
	}
	for _, t := range pub.Tasks {
		if t.Key == nil {
			return reject("task_key_missing", nil)
		}
		facts := report.TaskFacts{ID: t.ID, Key: *t.Key, Status: t.Status, Required: t.Required, Reason: t.Reason, ExecutionOrdinal: t.ExecutionOrdinal}
		if t.Stage != nil {
			facts.Stage = *t.Stage
		}
		in.Tasks = append(in.Tasks, facts)
	}
	for _, art := range pub.Artifacts {
		ref := report.ArtifactRef{ID: art.ID, RunID: art.RunID, AttemptID: art.AttemptID, Role: art.Role, MediaType: art.MediaType, SHA256: art.SHA256, SizeBytes: art.SizeBytes}
		in.Artifacts = append(in.Artifacts, ref)
		isManifest := a.ResultManifestID != nil && *a.ResultManifestID == art.ID
		if isManifest {
			r := ref
			in.ResultManifest = &r
		}
		if (art.MediaType == resultdoc.MediaType && (art.Role != "other" || art.SizeBytes > resultdoc.MaxBytes)) || (!isManifest && !p.Registry.Wants(art.MediaType)) {
			continue
		}
		body, ok, err := p.read(art)
		if err != nil {
			return "", err
		}
		// Bytes that no longer match their row are left out: the builder then
		// reports the document as missing/rejected instead of trusting it.
		if ok {
			in.Bodies[art.ID] = body
		}
	}
	if a.ResultManifestID != nil && in.ResultManifest == nil {
		return reject("result_manifest_not_attempt_artifact", nil)
	}
	readGoTestFailureBodies(&in, pub.Artifacts, p.read)
	digest := report.InputDigest(in)
	built, err := report.Build(in, p.Registry)
	if err != nil {
		if errors.Is(err, report.ErrInvalidInput) {
			return reject("report_input_invalid", &digest)
		}
		return "", fmt.Errorf("%w: build: %v", ErrTransient, err)
	}
	body, err := report.Marshal(built)
	if err != nil {
		return reject("report_input_invalid", &digest)
	}
	_, created, err := p.Store.PublishReport(ctx, postgres.ReportPublication{ReportID: built.ID, RunID: runID, AttemptID: a.ID, Epoch: a.Epoch, ResultManifestID: a.ResultManifestID,
		InputDigest: digest, Revision: built.Revision, SchemaVersion: report.SchemaVersion, BuilderVersion: report.BuilderVersion,
		Status: built.Status, QualityVerdict: built.QualityVerdict, Body: body, ExpectRunStatus: pub.Run.Status,
		RecordedStages: recordedStages(built), Checklist: checklistOf(pub, built)})
	switch {
	case err == nil && created:
		return OutcomePublished, nil
	case err == nil:
		return OutcomeReplayed, nil
	case errors.Is(err, domain.ErrStaleAttempt), errors.Is(err, domain.ErrNotFound):
		return OutcomeSkipped, nil
	case errors.Is(err, domain.ErrConflict):
		return "", fmt.Errorf("%w: revision taken concurrently", ErrTransient)
	}
	return "", fmt.Errorf("%w: publish: %v", ErrTransient, err)
}

// reviewFact is what the builder reads of a judgement a person made.
func reviewFact(r postgres.FindingReview) report.ReviewFact {
	return report.ReviewFact{Fingerprint: r.Fingerprint, Version: r.Version, Disposition: r.Disposition, PathPrefix: r.PathPrefix, ExpiresAt: r.ExpiresAt, FindingID: r.FindingID}
}

func (p *Publisher) now() time.Time {
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

// read returns the artifact bytes and whether they match the row (size and
// sha256). A missing file or I/O error is transient; mismatching bytes are
// reported as ok=false.
// manifestClaimsCleanup reports whether the attempt's result manifest says
// its cleanup was confirmed although the attempt's is uncertain (the agent's
// journal, read after the worker wrote the manifest, found what the worker
// did not). The builder refuses such a manifest against an uncertain attempt
// and would publish the task rows alone, so the report waits for the cleanup
// confirmation and is then built as for any finalizing run (A140). A manifest
// that cannot be read or decoded is left to the builder as before.
func (p *Publisher) manifestClaimsCleanup(pub postgres.Publication) (bool, error) {
	if p.Artifacts == nil {
		return false, fmt.Errorf("%w: artifact store not configured", ErrTransient)
	}
	for _, art := range pub.Artifacts {
		if art.ID != *pub.Attempt.ResultManifestID {
			continue
		}
		body, ok, err := p.read(art)
		if err != nil || !ok {
			return false, err
		}
		var m struct {
			CleanupState string `json:"cleanup_state"`
		}
		return json.Unmarshal(body, &m) == nil && m.CleanupState == "confirmed", nil
	}
	return false, nil
}

func (p *Publisher) read(a postgres.ArtifactRecord) ([]byte, bool, error) {
	if a.SizeBytes > report.MaxDecodedBytes {
		return nil, false, nil
	}
	f, err := p.Artifacts.Open(a.StorageKey)
	if err != nil {
		if errors.Is(err, artifactstore.ErrIntegrity) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("%w: open artifact: %v", ErrTransient, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, a.SizeBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("%w: read artifact: %v", ErrTransient, err)
	}
	if int64(len(b)) != a.SizeBytes || domain.Digest(b) != a.SHA256 {
		return nil, false, nil
	}
	return b, true, nil
}

func errorClass(err error) string {
	for _, e := range []error{ErrTransient, domain.ErrConflict, domain.ErrInvalid, domain.ErrNotFound, context.DeadlineExceeded, context.Canceled} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "unknown"
}
