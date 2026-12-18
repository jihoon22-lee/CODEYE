package report

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The module fixture sends four documents, one manifest and three source files.
const moduleFixtureExposedFiles = 8

// exampleStages decodes the five review example records
// (examples/review, written by the worker for the modules fixture with a
// scripted caller) the way the builder does, and adds the discovery and
// go-vet tasks they cite. required follows the review plan: documents (eligible documents exist),
// investigate and verify.
func exampleStages(t *testing.T) (map[string]*taskState, Report) {
	t.Helper()
	bodies := map[string][]byte{}
	source := &SourceIndex{entries: map[string]string{}}
	var recs []record.Record
	for _, stage := range record.Stages {
		raw, err := os.ReadFile("../../examples/review/" + stage + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := json.Compact(&b, raw); err != nil {
			t.Fatal(err)
		}
		bodies[stage] = b.Bytes()
		var r record.Record
		if err := json.Unmarshal(b.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		for _, e := range r.Evidence {
			source.entries[e.Path] = e.SHA256
		}
		recs = append(recs, r)
	}
	required := map[string]bool{"documents": true, "investigate": true, "verify": true}
	states := map[string]*taskState{}
	var obs []Observation
	for i, stage := range record.Stages {
		key := "review." + stage
		task := TaskFacts{Key: key, Status: "succeeded", Required: required[stage]}
		ctx := DecodeContext{Source: source, Snapshot: SnapshotFacts{ManifestDigest: recs[i].Snapshot}, RunID: recs[i].RunID, AttemptID: recs[i].AttemptID, Task: task}
		art := ArtifactRef{Role: "other", MediaType: record.MediaType, SHA256: domain.Digest(bodies[stage])}
		c, err := (ReviewDecoder{}).Decode(ctx, art, bodies[stage])
		if err != nil {
			t.Fatal(stage, err)
		}
		states[key] = &taskState{facts: task, review: c.Review.Accepted, reviewResult: c.Review, decodedSHA: map[string]string{record.MediaType: art.SHA256}}
		// The cited discovery and go vet artifacts, as the builder accepted them.
		for _, u := range recs[i].Upstream {
			if u.State != record.UpstreamAccepted || states[u.Source] != nil {
				continue
			}
			media := upstreamMedia(u.Source)
			if media == record.MediaType {
				continue
			}
			states[u.Source] = &taskState{facts: TaskFacts{Key: u.Source, Status: "succeeded", Required: true}, decodedSHA: map[string]string{media: u.SHA256}}
		}
		for _, o := range recs[i].Observations {
			if !slices.ContainsFunc(obs, func(x Observation) bool { return x.ID == o.ID }) {
				obs = append(obs, Observation{ID: o.ID, TaskKey: o.TaskKey, RuleID: o.RuleID, Location: &ObservationLocation{Path: o.Path, StartLine: o.StartLine}})
			}
		}
	}
	for _, k := range []string{envdoc.TaskEnvironment, envdoc.TaskDocuments, "go-vet"} {
		if states[k] == nil {
			t.Fatalf("example records do not cite %s", k)
		}
	}
	return states, Report{Inputs: Inputs{SnapshotID: "snap"}, Observations: obs}
}

func TestWorkflowReviewDecoderAndOlderBuilder(t *testing.T) {
	body, err := os.ReadFile("../../examples/review/documents-workflow.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec record.Record
	if err := json.Unmarshal(body, &rec); err != nil {
		t.Fatal(err)
	}
	entries := map[string]string{}
	for _, e := range rec.Evidence {
		entries[e.Path] = e.SHA256
	}
	ctx := DecodeContext{RunID: rec.RunID, AttemptID: rec.AttemptID, Snapshot: SnapshotFacts{ManifestDigest: rec.Snapshot},
		Task: TaskFacts{Key: "review.documents", Required: true}, Source: &SourceIndex{entries: entries}}
	art := ArtifactRef{Role: "other", MediaType: record.MediaType}
	d, ok := DefaultRegistry().lookup(art, body)
	if !ok {
		t.Fatal("new document record is unregistered")
	}
	result, err := d.Decode(ctx, art, body)
	if err != nil || result.Review == nil || !result.Review.Accepted || len(result.Review.Record.WorkflowSelections) != 1 {
		t.Fatalf("invalid workflow contribution: %+v (%v)", result, err)
	}
	ctx.Task.Key = "review.investigate"
	if _, err := d.Decode(ctx, art, body); err == nil {
		t.Fatal("workflow record accepted on the wrong task")
	}
	r := exampleReport(t)
	atBuilder(&r, "13")
	fileOnlyLedgerForTest(&r)
	if err := ValidateBuilt(r); err != nil {
		t.Fatalf("legacy document record invalid: %v", err)
	}
	i := slices.IndexFunc(r.Artifacts, func(a Artifact) bool {
		return deref(a.TaskKey) == "review.documents" && a.MediaType == record.MediaType
	})
	if i < 0 {
		t.Fatal("report example lacks document artifact")
	}
	name := d.Key().String()
	oldDecoder := r.Artifacts[i].Decoder
	r.Artifacts[i].Decoder = &name
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("old builder claimed a new artifact decoder")
	}
	atBuilder(&r, BuilderVersion)
	overview := currentOverview(r)
	r.Overview = &overview
	if err := ValidateBuilt(r); err != nil {
		t.Fatalf("current builder cannot read workflow artifact: %v", err)
	}
	docCall := slices.IndexFunc(r.Coverage.ReviewCalls, func(c ReviewCall) bool { return c.TaskKey == "review.documents" })
	if docCall < 0 {
		t.Fatal("missing primary documents call")
	}
	supplement := r.Coverage.ReviewCalls[docCall]
	supplement.Purpose = record.WorkflowSelectionPurpose
	r.Coverage.ReviewCalls = append(r.Coverage.ReviewCalls, supplement)
	countAddedCallForTest(&r)
	if err := ValidateBuilt(r); err != nil {
		t.Fatalf("current builder cannot read workflow call: %v", err)
	}
	const label = "HTTP 경로 보충 선택"
	if md := string(RenderMarkdownAt(r, strings.Repeat("0", 64), Korean, DetailFull)); !strings.Contains(md, label) {
		t.Fatal("workflow call purpose is missing from Markdown details")
	}
	if html, err := RenderHTMLAt(r, strings.Repeat("0", 64), Korean, DetailFull); err != nil || !bytes.Contains(html, []byte(label)) {
		t.Fatalf("workflow call purpose is missing from HTML details: %v", err)
	}
	r.Artifacts[i].Decoder = oldDecoder
	atBuilder(&r, "13")
	if err := ValidateBuilt(r); err == nil {
		t.Fatal("old builder claimed a new purpose for a call")
	}
}

func compose(states map[string]*taskState, r Report) (Report, AIReview, []string) {
	lim := newSet()
	composeReviews(&r, states, lim)
	return r, decideAIReview(states, r.Coverage.ReviewCalls), lim.list()
}

func taskKeys(l []AIReviewTask) []string {
	var out []string
	for _, x := range l {
		out = append(out, x.Key+"="+x.Result)
	}
	return out
}

// The required review roles come from the planned tasks: documents,
// investigate and verify here; environment and interpret are listed as
// optional and never counted.
func TestRequiredRolesFromPlan(t *testing.T) {
	states, base := exampleStages(t)
	r, ai, lim := compose(states, base)
	if ai.Status != AIReviewPerformed || ai.Reason != nil || len(lim) != 0 {
		t.Fatalf("ai %+v limitations %v", ai, lim)
	}
	if got := taskKeys(ai.RequiredTasks); !slices.Equal(got, []string{"review.documents=accepted", "review.investigate=accepted", "review.verify=accepted"}) {
		t.Fatalf("required %v", got)
	}
	if got := taskKeys(ai.OptionalTasks); !slices.Equal(got, []string{"review.environment=accepted", "review.interpret=accepted"}) {
		t.Fatalf("optional %v", got)
	}
	if len(r.Coverage.ReviewCalls) != 5 || r.Coverage.LLMExposedFiles == nil || *r.Coverage.LLMExposedFiles != moduleFixtureExposedFiles {
		t.Fatalf("calls %d exposed %v", len(r.Coverage.ReviewCalls), r.Coverage.LLMExposedFiles)
	}
	if !sentPaths(states, reviewRecordKeys(states), true)["docs/design.md"] {
		t.Fatal("the newly eligible design document did not count as exposed")
	}
	for _, c := range r.Coverage.ReviewCalls {
		if c.PackID != "review" || c.PackVersion != "2.15.0" || len(c.PackDigest) != 64 {
			t.Fatalf("call %+v", c)
		}
	}
	if len(r.Findings) != 2 {
		t.Fatalf("findings %d", len(r.Findings))
	}
	known := map[string]bool{"obs_0123456789abcdef0123": true}
	for _, f := range r.Findings {
		if err := validateFinding(f, "snap", known, nil); f.Validation != "inconclusive" || err != nil {
			t.Fatalf("finding %+v: %v", f, err)
		}
	}
	if err := validateFinding(r.Findings[1], "snap", nil, nil); err == nil {
		t.Fatal("a finding citing an unknown observation validated")
	}
	if !slices.Equal(r.Findings[1].ObservationIDs, []string{"obs_0123456789abcdef0123"}) {
		t.Fatalf("interpret finding lost its observation: %+v", r.Findings[1])
	}

	// Optional roles that were skipped keep their reason and do not count;
	// the verdict still rests on the required roles.
	states, base = exampleStages(t)
	states["review.interpret"].facts.Status = "skipped_policy"
	reason := "no_tool_observations"
	states["review.interpret"].facts.Reason = &reason
	states["review.interpret"].reviewResult = nil
	_, ai, _ = compose(states, base)
	opt := ai.OptionalTasks[1]
	if opt.Key != "review.interpret" || opt.Result != "skipped" || opt.Reason == nil || *opt.Reason != reason || opt.TaskStatus == nil || *opt.TaskStatus != "skipped_policy" {
		t.Fatalf("skipped optional role %+v", opt)
	}

	// Without documents the documents role is not required.
	states, base = exampleStages(t)
	states["review.documents"].facts.Required = false
	_, ai, _ = compose(states, base)
	if got := taskKeys(ai.RequiredTasks); ai.Status != AIReviewPerformed || !slices.Equal(got, []string{"review.investigate=accepted", "review.verify=accepted"}) {
		t.Fatalf("documents optional: %s %v", ai.Status, got)
	}
}

// A plan without a required review task is not_performed, however many
// optional roles succeeded or were skipped.
func TestNoRequiredReviewTaskIsNotPerformed(t *testing.T) {
	no := "no_environment_gap"
	states := map[string]*taskState{
		"review.environment": {facts: TaskFacts{Key: "review.environment", Status: "skipped_policy", Reason: &no}},
		"review.interpret":   {facts: TaskFacts{Key: "review.interpret", Status: "succeeded"}, review: true},
	}
	ai := decideAIReview(states, nil)
	if ai.Status != AIReviewNotPerformed || ai.Reason == nil || *ai.Reason != "review_tasks_not_planned" || len(ai.RequiredTasks) != 0 || len(ai.OptionalTasks) != 2 {
		t.Fatalf("%+v", ai)
	}
	if ai.OptionalTasks[0].Result != "skipped" || *ai.OptionalTasks[0].Reason != no {
		t.Fatalf("%+v", ai.OptionalTasks[0])
	}
	// A required role that was skipped is not accepted.
	states["review.verify"] = &taskState{facts: TaskFacts{Key: "review.verify", Status: "skipped_policy", Required: true}}
	if ai = decideAIReview(states, nil); ai.Status != AIReviewNotPerformed || ai.RequiredTasks[0].Result != "skipped" {
		t.Fatalf("%+v", ai)
	}
}

// The builder keeps a stage only if it joins what the report accepted: the
// upstream artifacts it cites, the go vet observations and, for verify, the
// candidates of the accepted upstream stages.
func TestReviewLineageRejected(t *testing.T) {
	cases := map[string]struct {
		edit func(map[string]*taskState, *Report)
		key  string
	}{
		"altered upstream candidate": {func(s map[string]*taskState, _ *Report) {
			s["review.investigate"].reviewResult.Record.Candidates[0].Title += "!"
		}, "review.verify"},
		"other discovery artifact": {func(s map[string]*taskState, _ *Report) {
			s[envdoc.TaskDocuments].decodedSHA[envdoc.MediaType] = domain.Digest([]byte("other"))
		}, "review.documents"},
		"observation not in report": {func(_ map[string]*taskState, r *Report) { r.Observations = nil }, "review.interpret"},
		"upstream stage failed": {func(s map[string]*taskState, _ *Report) {
			s["review.documents"].facts.Status = "failed"
		}, "review.investigate"},
		"verify relabels upstream evidence": {func(s map[string]*taskState, _ *Report) {
			ev := s["review.verify"].reviewResult.Record.Evidence
			for i := range ev {
				if ev[i].Origin == "context" {
					ev[i].Origin = "caller"
					ev[i].Symbol = "Forward"
					return
				}
			}
		}, "review.verify"},
		// An upstream entry relabelled as a read the verifier made is not the
		// entry: the worker records a read of exactly an upstream excerpt as
		// that entry, so this record was altered. TC-541
		"verify relabels upstream evidence as a read": {func(s map[string]*taskState, _ *Report) {
			ev := s["review.verify"].reviewResult.Record.Evidence
			for i := range ev {
				if ev[i].Origin == "context" {
					ev[i].Origin = record.OriginExplored
					return
				}
			}
		}, "review.verify"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			states, base := exampleStages(t)
			c.edit(states, &base)
			r, ai, lim := compose(states, base)
			if !has(lim, LimReviewLineage+":"+c.key) {
				t.Fatalf("limitations %v", lim)
			}
			if ai.Status == AIReviewPerformed {
				t.Fatalf("performed with a rejected stage: %+v", ai)
			}
			// The set-aside record still accounts for its calls (TC-542).
			if rec := states[c.key].reviewResult; rec != nil && rec.Record != nil {
				n := 0
				for _, call := range r.Coverage.ReviewCalls {
					if call.TaskKey == c.key {
						n++
					}
				}
				if n != len(rec.Record.Calls) || r.Coverage.LLMExposedFiles != nil {
					t.Fatalf("%d calls of %s listed, record has %d; exposure %v", n, c.key, len(rec.Record.Calls), r.Coverage.LLMExposedFiles)
				}
			}
			for _, f := range r.Findings {
				if f.Validation != "unreviewed" && c.key == "review.verify" {
					t.Fatalf("verdict kept from a rejected verify stage: %+v", f)
				}
			}
		})
	}
}
