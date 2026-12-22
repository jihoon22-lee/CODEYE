package report

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// earlierReviewRun is a run whose tasks an earlier release's worker made:
// the go vet task and review tasks, the succeeded ones with a record of that
// review attached.
func earlierReviewRun(t *testing.T, profile string, rows ...reviewRow) Input {
	t.Helper()
	f := reviewRun(t, rows...)
	f.in.Run.Profile = profile
	var rm analysis.ResultManifest
	if err := json.Unmarshal(f.in.Bodies[f.in.ResultManifest.ID], &rm); err != nil {
		t.Fatal(err)
	}
	for i := range rm.Tasks {
		media := record.MediaType
		switch key := rm.Tasks[i].Key; {
		case !strings.HasPrefix(key, "review.") || rm.Tasks[i].Status != domain.TaskSucceeded:
			continue
		case key == record.TaskScope:
			media = record.ScopeMediaType
		case strings.HasPrefix(key, record.TaskSessionPrefix):
			media = explore.SessionLogMediaType
		}
		body := canonical(t, map[string]any{"schema_version": record.SchemaVersion, "snapshot_manifest_digest": f.in.Snapshot.ManifestDigest})
		a := ArtifactRef{ID: domain.NewID(), RunID: f.runID, AttemptID: f.attempt, Role: "other", MediaType: media, SHA256: domain.Digest(body), SizeBytes: int64(len(body))}
		f.in.Artifacts = append(f.in.Artifacts, a)
		f.in.Bodies[a.ID] = body
		rm.Tasks[i].Artifacts = append(rm.Tasks[i].Artifacts, analysis.ManifestArtifact{ArtifactID: a.ID, Role: a.Role, MediaType: a.MediaType, SHA256: a.SHA256, SizeBytes: a.SizeBytes})
	}
	f.setManifest(t, rm)
	return f.in
}

// TC-1808: a run that an earlier release's worker was still making when the
// controller was upgraded ends with a report of its tools' results. The
// records of its review are named as not read, never as damaged or missing,
// and the report is partial and says the AI review gave no result; it never
// says the review was not requested.
func TestRunOfAnEarlierReleaseReviewKeepsItsToolResults(t *testing.T) {
	excerpt := []reviewRow{{key: "review.scope", status: "succeeded"}, {key: "review.documents", status: "succeeded", required: true},
		{key: "review.investigate", status: "succeeded", required: true}, {key: "review.triage.t001", status: "succeeded"}, {key: "review.verify", status: "succeeded", required: true}}
	direct := []reviewRow{{key: "review.session.d01", status: "succeeded", required: true}, {key: "review.recheck.r001", status: "succeeded"}}
	for name, c := range map[string]struct {
		profile string
		rows    []reviewRow
	}{
		"excerpt review":             {"deep-review", excerpt},
		"direct review":              {"deep-review", direct},
		"with tests":                 {"with-tests", excerpt},
		"a failed and a skipped one": {"deep-review", append(slices.Clone(excerpt[:3]), reviewRow{key: "review.verify", status: "failed", reason: "model_unavailable", required: true}, reviewRow{key: "review.contract", status: "skipped_policy", reason: "dependency_failed"})},
	} {
		t.Run(name, func(t *testing.T) {
			in := earlierReviewRun(t, c.profile, c.rows...)
			tools := build(t, newFixture(t, goVet(t)).in, DefaultRegistry())
			r := build(t, in, DefaultRegistry())
			if r.Status != StatusPartial || r.QualityVerdict != VerdictInconclusive || len(r.Observations) != len(tools.Observations) || len(r.Findings) != len(tools.Findings) || len(r.Findings) == 0 {
				t.Fatalf("%s %s with %d of %d observations and %d of %d findings", r.Status, r.QualityVerdict, len(r.Observations), len(tools.Observations), len(r.Findings), len(tools.Findings))
			}
			if !has(r.Limitations, LimReviewRecordsNotRead) || !has(r.Limitations, LimAIReviewNotPerformed) {
				t.Errorf("limitations %v", r.Limitations)
			}
			for _, l := range r.Limitations {
				if code, _ := splitCode(l); slices.Contains([]string{LimArtifactMissing, LimArtifactRejected, LimUnrecognizedArtifact}, code) {
					t.Errorf("the review's records read as damaged: %s", l)
				}
			}
			if ai := r.Coverage.AIReview; ai.Status != AIReviewNotPerformed || len(ai.RequiredTasks) == 0 || ai.RequiredTasks[0].Result != "result_missing" || r.Coverage.LLMExposedFiles != nil {
				t.Errorf("AI review %+v exposed %v", ai, r.Coverage.LLMExposedFiles)
			}
			if r.Secrets == nil || r.Secrets.ModelInput != ScreenNotRead {
				t.Errorf("secrets %+v", r.Secrets)
			}
			body, err := Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := OpenStored(body, domain.Digest(body)); err != nil {
				t.Fatal(err)
			}
			md := string(RenderMarkdown(r, Digest(body), Korean))
			if !strings.Contains(md, mdText(Korean.Labels["code."+LimReviewRecordsNotRead])) && !strings.Contains(md, "앞 배포판의 AI 검토로 돌던 실행") {
				t.Error("the Markdown does not say the review's records were not read")
			}
			if _, err := RenderHTML(r, Digest(body), Korean); err != nil {
				t.Fatal(err)
			}
		})
	}
}
