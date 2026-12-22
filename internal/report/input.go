package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gograph"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

// ErrInvalidInput wraps every input the builder refuses. It is deterministic:
// the same input is refused again, so callers must not retry it.
var ErrInvalidInput = errors.New("report_input_invalid")

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

// RunFacts are the run row facts. FinalStatus is empty while the run is
// finalizing (the builder decides), or the terminal run status (failed,
// cancelled) for a report-only publication that cannot change the run.
type RunFacts struct {
	ID, ProjectID, Profile, ScopeKind string
	FinalStatus                       string
	ScopePaths                        []string
}

// SnapshotFacts are the run's fixed snapshot.
type SnapshotFacts struct {
	ID, ManifestDigest, Consistency string
	SourceSHA                       *string
}

// AttemptFacts are the attempt row whose accepted completion is reported.
type AttemptFacts struct {
	ID               string
	Number, Epoch    int64
	CompletionStatus string
	Cleanup          string
	Reason           *string
}

// TaskFacts are a DB task row (the authority for status) plus the ordinal of
// its execution row in this attempt (0 when the task never had one). Stage
// is the stored task stage (tasks.stage); "" when the worker recorded none,
// and it is never inferred from the key.
type TaskFacts struct {
	ID, Key, Status  string
	Required         bool
	Reason           *string
	ExecutionOrdinal int64
	Stage            string
}

// ArtifactRef is a finalized artifact row of the attempt.
type ArtifactRef struct {
	ID, RunID, AttemptID, Role, MediaType, SHA256 string
	SizeBytes                                     int64
}

// Input is everything Build may read. The publisher fills Bodies only with
// bytes it read from the artifact store and re-hashed against the row.
type Input struct {
	Project  *ProjectInfo
	ReportID string
	Revision int
	Now      time.Time
	Run      RunFacts
	Snapshot SnapshotFacts
	Attempt  AttemptFacts
	Tasks    []TaskFacts
	// SourceManifest are the snapshot manifest bytes (sha256 == Snapshot.ManifestDigest).
	SourceManifest []byte
	// ResultManifest is the attempt's result_manifest artifact, nil if none.
	ResultManifest *ArtifactRef
	Artifacts      []ArtifactRef
	Bodies         map[string][]byte
	// Reviews are the project's latest human dispositions per fingerprint.
	// Build stamps those in effect at Now on matching findings.
	Reviews []ReviewFact
	// PullRequest is the pin of a pull-request run (nil for every other
	// run): the report then carries the pull_request section.
	PullRequest *domain.PullRequest
	// SourceCredential is the credential the attempt that fetched the
	// snapshot used (nil when not recorded: a folder source, a run claimed
	// before it was recorded).
	SourceCredential *SourceCredential
}

// MaxDecodedBytes bounds the artifact bytes the publisher loads for decoding.
const MaxDecodedBytes = 32 << 20

// TaskExecutionID is the report form of the server task_executions key.
func TaskExecutionID(attempt, task string, ordinal int64) string {
	return attempt + "/" + task + "/" + strconv.FormatInt(ordinal, 10)
}

func builderAtLeast(version string, minimum int) bool {
	n, err := strconv.Atoi(version)
	return err == nil && n >= minimum && strconv.Itoa(n) == version
}

// InputDigest identifies the builder input for idempotent publication. It
// excludes ReportID, Revision and Now, so a reconcile pass after a crash or a
// second controller computes the same value.
func InputDigest(in Input) string {
	var b strings.Builder
	w := func(parts ...string) {
		for _, p := range parts {
			b.WriteString(p)
			b.WriteByte(0)
		}
		b.WriteByte('\n')
	}
	w(BuilderID, BuilderVersion, SchemaVersion)
	w("run", in.Run.ID, in.Run.Profile, in.Run.ScopeKind, in.Run.FinalStatus)
	if len(in.Run.ScopePaths) != 0 {
		w(append([]string{"scope_paths"}, in.Run.ScopePaths...)...)
	}
	if p := in.Project; p != nil {
		w("project", p.Name, p.Source, p.StartedAt, p.FinishedAt)
	}
	w("snapshot", in.Snapshot.ID, in.Snapshot.ManifestDigest, in.Snapshot.Consistency, deref(in.Snapshot.SourceSHA))
	if c := in.SourceCredential; c != nil {
		w("source_credential", c.Kind, c.Host)
	}
	w("attempt", in.Attempt.ID, strconv.FormatInt(in.Attempt.Number, 10), strconv.FormatInt(in.Attempt.Epoch, 10), in.Attempt.CompletionStatus, in.Attempt.Cleanup, deref(in.Attempt.Reason))
	tasks := append([]TaskFacts(nil), in.Tasks...)
	sort.Slice(tasks, func(a, c int) bool { return tasks[a].ID < tasks[c].ID })
	for _, t := range tasks {
		w("task", t.ID, t.Key, t.Status, strconv.FormatBool(t.Required), deref(t.Reason), strconv.FormatInt(t.ExecutionOrdinal, 10), t.Stage)
	}
	if in.ResultManifest != nil {
		w("result_manifest", in.ResultManifest.ID, in.ResultManifest.SHA256)
	}
	arts := append([]ArtifactRef(nil), in.Artifacts...)
	sort.Slice(arts, func(a, c int) bool { return arts[a].ID < arts[c].ID })
	for _, a := range arts {
		w("artifact", a.ID, a.Role, a.MediaType, a.SHA256, strconv.FormatInt(a.SizeBytes, 10))
	}
	writeReviews(w, in.Reviews)
	if in.PullRequest != nil {
		// Only pull-request runs have this line, so every other input keeps
		// its digest.
		raw, _ := in.PullRequest.Marshal()
		w("pull_request", domain.Digest(raw))
	}
	return domain.Digest([]byte(b.String()))
}

func deref(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

// --- decoder registry (extension seam) ---------------------------------------

// DecoderKey selects the artifacts a decoder owns: media type and the
// document's top-level schema_version, and its "kind" when Kind is not empty.
// The artifact role is deliberately not part of the key (review documents
// arrive with role "other").
type DecoderKey struct {
	MediaType, SchemaVersion, Kind string
}

func (k DecoderKey) String() string {
	s := k.MediaType + ";schema_version=" + k.SchemaVersion
	if k.Kind != "" {
		s += ";kind=" + k.Kind
	}
	return s
}

// ExecutionRef is one execution of the task as recorded by the worker in the
// result manifest, with its stream artifacts resolved to attempt artifacts.
type ExecutionRef struct {
	ID             string // report execution ID "<task_key>/<name>"
	Manifest       analysis.ManifestExecution
	Stdout, Stderr *ArtifactRef
}

// SourceIndex looks up included file entries of the snapshot manifest.
type SourceIndex struct {
	entries map[string]string // path -> sha256 of included file/lfs_pointer entries
	files   int
	// shipped is record.ShippedSourceIn of the run: its reviewable scope holds
	// shipped code.
	shipped bool
}

// shippedSource is the expectation of a review record decoder.
func (s *SourceIndex) shippedSource() *bool { return &s.shipped }

// Lookup returns the manifest sha256 of an included file entry.
func (s *SourceIndex) Lookup(path string) (string, bool) {
	sha, ok := s.entries[path]
	return sha, ok
}

// DecodeContext is what a decoder may read. It never offers I/O.
type DecodeContext struct {
	RunID, AttemptID string
	Snapshot         SnapshotFacts
	Task             TaskFacts
	TaskExecutionID  string
	Executions       map[string]ExecutionRef // by execution name
	Source           *SourceIndex
}

// Contribution is what one accepted artifact adds to the report. Findings must
// reference only their own evidence, observations in this contribution and
// artifacts of the attempt; the builder re-validates everything.
type Contribution struct {
	Observations []Observation
	Findings     []Finding
	Tool         *ToolCoverage
	// Review is set only by review decoders. Accepted means the
	// decoder validated the review result bytes against the evidence catalog.
	Review      *ReviewResult
	Limitations []string
	// Analyzer is the envelope identity an analyzer decoder read (ecosystem
	// and purpose); the sections group tool rows by it and never parse task
	// keys or analyzer IDs. It adds nothing to the pre-existing fields.
	Analyzer *AnalyzerIdentity
	// Discovery is the accepted env.discover/docs.discover document; only
	// the sections read it.
	Discovery *envdoc.Document
	// Scope is the accepted review scope artifact of review.scope; only the
	// code review ledger reads it.
	Scope *record.ScopeDoc
	// Dependencies is the accepted record of a deps.* task; only the
	// environment section reads it.
	Dependencies *depdoc.Record
	// SecretNamedFiles is a secrets analyzer's envelope list of the files
	// the snapshot withholds for a secret-like name, as the acquisition
	// scanned them (A159); nil when the envelope has none.
	SecretNamedFiles []source.BaseScanEntry
	// SessionLog is the tool log of a direct review session or recheck
	// (SessionLogDecoder); only composeDirect reads it.
	SessionLog *SessionLogRef
	// Stage is the record of an analysis stage (StageRecordDecoder); only
	// composeStages reads it.
	Stage *stageRecord
}

// AnalyzerIdentity is the decoded envelope identity of one analyzer task.
// Purpose is PurposeDiagnostics, PurposeMetrics or PurposeSecrets.
type AnalyzerIdentity struct {
	OmittedModules                         []string
	ID, Ecosystem, Purpose, Tool, RulePack string
	// UnitsNotAnalyzed are the units an accepted succeeded task left out,
	// whole or their test files (Go packages that do not type-check, A155).
	UnitsNotAnalyzed []obsdoc.UnitGap
	// CompilerVersions are the TypeScript version the repository pins and
	// the one the task checked with, when they differ
	// (jsts.LimCompilerVersionDiffers, A163); nil otherwise.
	CompilerVersions *[2]string
	// Toolchain are the Go version the module asks for and the one the node
	// runs, read from the recorded go command error of a task that ended
	// toolchain_unavailable (A166); nil when the record names no pair.
	Toolchain *[2]string
}

// ReviewResult is a decoded model review artifact of one task.
type ReviewResult struct {
	Accepted bool
	Record   *record.Record
}

// ArtifactDecoder turns one verified artifact into a contribution. Decode must
// be deterministic and must not perform I/O. Any error rejects the artifact:
// its task's results are excluded and the report records the rejection.
type ArtifactDecoder interface {
	Key() DecoderKey
	Decode(ctx DecodeContext, art ArtifactRef, body []byte) (Contribution, error)
}

// Registry is an explicit set of decoders.
type Registry struct {
	byKey map[DecoderKey]ArtifactDecoder
}

// NewRegistry validates keys; duplicates are an error.
func NewRegistry(ds ...ArtifactDecoder) (*Registry, error) {
	r := &Registry{byKey: map[DecoderKey]ArtifactDecoder{}}
	for _, d := range ds {
		if d == nil {
			return nil, errors.New("report: nil decoder")
		}
		k := d.Key()
		if k.MediaType == "" || k.SchemaVersion == "" {
			return nil, errors.New("report: decoder key needs media type and schema version")
		}
		if _, dup := r.byKey[k]; dup {
			return nil, fmt.Errorf("report: duplicate decoder %s", k)
		}
		r.byKey[k] = d
	}
	return r, nil
}

// DefaultRegistry handles tool observations (go vet v0.1 and the generic
// analyzer envelope, docs/ANALYZERS.md), snapshot-bound review records,
// discovery documents and the records of the analysis stages.
func DefaultRegistry() *Registry {
	r, err := NewRegistry(GoVetDecoder{}, AnalyzerDecoder{}, ReviewDecoder{}, SliceReviewDecoder{}, ContractReviewDecoder{}, WorkflowReviewDecoder{}, WorkflowReadingDecoder{}, CitedReviewDecoder{}, TriageReviewDecoder{}, LeadsReviewDecoder{}, SessionReviewDecoder{}, SessionLogDecoder{}, ScopeDecoder{}, PriorityScopeDecoder{}, PlannedScopeDecoder{}, EnvironmentDecoder{}, DependenciesDecoder{}, StageRecordDecoder{})
	if err != nil {
		panic(err)
	}
	return r
}

// lookup finds the decoder for an artifact by peeking at the document header.
func (r *Registry) lookup(art ArtifactRef, body []byte) (ArtifactDecoder, bool) {
	if r == nil || body == nil || !strings.HasSuffix(art.MediaType, "+json") {
		return nil, false
	}
	var head struct {
		SchemaVersion string `json:"schema_version"`
		Kind          string `json:"kind"`
	}
	if json.NewDecoder(bytes.NewReader(body)).Decode(&head) != nil || head.SchemaVersion == "" {
		return nil, false
	}
	if d, ok := r.byKey[DecoderKey{art.MediaType, head.SchemaVersion, head.Kind}]; ok {
		return d, true
	}
	d, ok := r.byKey[DecoderKey{art.MediaType, head.SchemaVersion, ""}]
	return d, ok
}

// Wants reports whether some decoder could own artifacts of this media type,
// so the publisher loads only bytes a decoder may read.
func (r *Registry) Wants(mediaType string) bool {
	if mediaType == resultdoc.MediaType || mediaType == sourceexcerpt.MediaType || mediaType == gograph.MediaType {
		return true
	}
	if r == nil {
		return false
	}
	for k := range r.byKey {
		if k.MediaType == mediaType {
			return true
		}
	}
	return false
}
