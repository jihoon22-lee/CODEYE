//go:build linux

package run

import (
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// reportInput assembles the publisher's report input from what the fake
// agent received: the result manifest's tasks, every uploaded artifact (by
// the ID the agent returned) and the bytes of the decodable ones.
func reportInput(t *testing.T, fa *fakeAgent, m analysis.ResultManifest, manifestClient string) report.Input {
	t.Helper()
	in := report.Input{ReportID: domain.NewID(), Revision: 1, Now: time.Date(2026, 11, 18, 1, 2, 3, 0, time.UTC),
		Run:     report.RunFacts{ID: m.RunID, ProjectID: domain.NewID(), Profile: domain.ProfileStages, ScopeKind: "full"},
		Attempt: report.AttemptFacts{ID: m.AttemptID, Number: 1, Epoch: 1, CompletionStatus: "partial", Cleanup: "confirmed"}, Bodies: map[string][]byte{}}
	for _, task := range m.Tasks {
		in.Tasks = append(in.Tasks, report.TaskFacts{ID: task.TaskID, Key: task.Key, Status: string(task.Status), Required: task.Required, Reason: task.Reason, ExecutionOrdinal: 1})
	}
	reg := report.DefaultRegistry()
	for sid, cid := range fa.serverIDs {
		body := fa.artifacts[cid]
		ref := report.ArtifactRef{ID: sid, RunID: m.RunID, AttemptID: m.AttemptID, Role: fa.roles[cid], MediaType: fa.media[cid], SHA256: domain.Digest(body), SizeBytes: int64(len(body))}
		in.Artifacts = append(in.Artifacts, ref)
		switch {
		case cid == manifestClient:
			r := ref
			in.ResultManifest = &r
			in.Bodies[sid] = body
		case ref.Role == "source_manifest":
			src, err := source.DecodeManifest(body)
			if err != nil {
				t.Fatal(err)
			}
			in.SourceManifest = body
			in.Snapshot = report.SnapshotFacts{ID: m.Snapshot.ID, ManifestDigest: m.Snapshot.ManifestDigest, Consistency: src.Consistency}
		case reg.Wants(ref.MediaType):
			in.Bodies[sid] = body
		}
	}
	return in
}
