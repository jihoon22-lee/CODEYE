package review

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// exploringVerifyCaller is scriptedCaller with model direct reading on for
// the verify role only: before the first verify answer, its tools read
// read() (path and lines) through the request's source, as an exploring
// model would. With fail, that call then ends with the reason fail and no
// answer, as a call ended past the exploration budget.
type exploringVerifyCaller struct {
	scriptedCaller
	read   func() (string, int, int)
	fail   string
	served []explore.Served
}

func (c *exploringVerifyCaller) Exploration(_, role string) (bool, explore.Budget) {
	return role == record.StageVerify, explore.Budget{}.Resolved()
}

func (c *exploringVerifyCaller) Review(ctx context.Context, r executor.Runner, q opencode.Request) opencode.Reply {
	if q.Explore == nil || q.Role != record.StageVerify || c.calls(record.StageVerify) > 0 {
		return c.scriptedCaller.Review(ctx, r, q)
	}
	srv, err := explore.Start(q.Explore, explore.Budget{}, nil)
	if err != nil {
		panic(err)
	}
	p, start, end := c.read()
	if out, refused := callExploreTool(nil, srv, "codeye_read_source", map[string]any{"path": p, "start_line": start, "end_line": end}); refused {
		panic("read refused: " + out)
	}
	log := srv.Close()
	c.served = log.Served
	reply := c.scriptedCaller.Review(ctx, r, q)
	if c.fail != "" {
		reply.Output, reply.Reason = nil, c.fail
	}
	reply.Exploration = &opencode.Exploration{Turns: 2, Calls: log.Calls, Served: log.Served, Digest: explore.Digest(log.Calls)}
	return reply
}

// strengthOfALongUnit is TestVerifyLeavesAStrengthRangeWithoutItsUnit's
// review: the candidate cites a.go, a strength cites lines of b.go, one
// long unit (154 lines) of a file no candidate cites, which the verify
// request does not resend. verify answers with verifyAnswer; unit is b.go's
// unit as investigate sent it.
func strengthOfALongUnit(t *testing.T, unit *record.Excerpt, verifyAnswer func(n int, in verifyInput) opencode.Reply) (map[string]string, map[string]func(int, opencode.Request) opencode.Reply) {
	tree := map[string]string{"go.mod": "module example.org/billing\n\ngo 1.23\n", "a.go": longGoFile(40), "b.go": goFileOf(154, "\tn = clamp(n + %d)\n")}
	script := coverageScript(t)
	script["investigate"] = func(_ int, q opencode.Request) opencode.Reply {
		in := decodeAs[investigateInput](t, q)
		var a record.Excerpt
		for _, e := range in.Scope.Excerpts {
			switch e.Path {
			case "a.go":
				a = e
			case "b.go":
				*unit = e
			}
		}
		if unit.End-unit.Start+1 <= record.MaxCitedLines {
			t.Fatalf("b.go not sent as one long unit: %+v", *unit)
		}
		return asJSON(map[string]any{"candidates": []record.CandidateText{billingCandidate("누적 보정", a.ID+":5-13")},
			"strengths": []record.Strength{{Title: "단일 보정 함수", Benefit: "보정이 한 곳에 모인다.", Scope: ".", EvidenceIDs: []string{unit.ID + ":5-13"}}}})
	}
	script["verify"] = func(n int, q opencode.Request) opencode.Reply {
		in := decodeAs[verifyInput](t, q)
		if slices.ContainsFunc(in.Scope.Excerpts, func(e record.Excerpt) bool { return e.ID == unit.ID }) {
			t.Fatal("verify resent the unit; the case needs it left to the read")
		}
		return verifyAnswer(n, in)
	}
	return tree, script
}

// A verify with model direct reading reads exactly an excerpt an upstream
// record holds and the verify request did not resend: the long unit of a
// file no candidate cites. The read's evidence ID is that excerpt's ID, so
// the verify record keeps the upstream entry unchanged (origin context),
// its tool call still names the read, a verdict may cite inside the read,
// and the task and the report keep the verification instead of failing it
// with review_lineage_mismatch. The verdict first cites the read without a
// range, so the format repair follows the read as well. TC-540
func TestExploringVerifyReadsAnUpstreamUnit(t *testing.T) {
	var unit record.Excerpt
	tree, script := strengthOfALongUnit(t, &unit, func(n int, in verifyInput) opencode.Reply {
		at := unit.ID + ":20-30"
		if n == 1 {
			at = unit.ID
		}
		return answerAll(in, func(c record.Candidate) []string { return []string{c.Evidence[0], at} })
	})
	j := treeJob(t, tree)
	caller := &exploringVerifyCaller{scriptedCaller: scriptedCaller{script: script}, read: func() (string, int, int) { return unit.Path, unit.Start, unit.End }}
	r, res := reportAt(t, &j, secretsStub{}, caller, Budget{}, &exampleIDs{n: 0x904})
	if s := res["review.verify"]; s.Status != domain.TaskSucceeded {
		t.Fatalf("verify %+v", s)
	}
	if len(caller.served) != 1 || caller.served[0].EvidenceID != unit.ID {
		t.Fatalf("the read served %+v, want the unit %s", caller.served, unit.ID)
	}
	requireReviewCounted(t, r)
	v := requireUpstreamEntries(t, j, record.StageVerify, record.StageInvestigate)
	if i := slices.IndexFunc(v.Evidence, func(e record.Excerpt) bool { return e.ID == unit.ID }); i < 0 || v.Evidence[i].Origin != unit.Origin {
		t.Fatalf("the read is not recorded as the upstream entry: %+v", v.Evidence)
	}
	if len(v.Calls) != 2 || len(v.Calls[0].ToolCalls) != 1 || v.Calls[0].ToolCalls[0].EvidenceID != unit.ID || v.Calls[1].Attempt != 2 {
		t.Fatalf("verify calls %+v", v.Calls)
	}
	narrowed := record.ExcerptID(j.Snapshot.Digest, unit.Path, unit.SHA256, 20, 30)
	if !slices.ContainsFunc(v.Verifications, func(x record.Verification) bool { return slices.Contains(x.SupportingEvidence, narrowed) }) {
		t.Fatalf("verifications do not cite inside the read: %+v", v.Verifications)
	}
	x := r.CodeReview.Exploration
	if x == nil || !slices.ContainsFunc(x.Roles, func(c report.ExplorationCounts) bool { return c.Role == record.StageVerify && c.ReadsServed == 1 }) {
		t.Fatalf("exploration %+v", x)
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateBuilt(report.Project(r, false)); err != nil {
		t.Fatalf("code-free export: %v", err)
	}
}

// The verify call that read the upstream unit ends without an answer (past
// its exploration budget). The failed record keeps the read as the
// upstream entry, so the report keeps the record's lineage and lists the
// call with its outcome and its read. TC-540
func TestFailedExploringVerifyKeepsItsCallInTheReport(t *testing.T) {
	var unit record.Excerpt
	tree, script := strengthOfALongUnit(t, &unit, func(int, verifyInput) opencode.Reply {
		return opencode.Reply{Reason: "model_unavailable"}
	})
	j := treeJob(t, tree)
	caller := &exploringVerifyCaller{scriptedCaller: scriptedCaller{script: script}, read: func() (string, int, int) { return unit.Path, unit.Start, unit.End },
		fail: opencode.ReasonExplorationBudget}
	r, res := reportAt(t, &j, secretsStub{}, caller, Budget{}, &exampleIDs{n: 0x906})
	if s := res["review.verify"]; s.Status != domain.TaskFailed || s.Reason != opencode.ReasonExplorationBudget {
		t.Fatalf("verify %+v", s)
	}
	for _, l := range r.Limitations {
		if strings.HasPrefix(l, report.LimReviewLineage) {
			t.Fatalf("report set aside the failed verify record: %v", r.Limitations)
		}
	}
	v := readRecord(t, j, record.StageVerify)
	if v.Accepted() || len(v.Calls) != 1 || !slices.ContainsFunc(v.Evidence, func(e record.Excerpt) bool { return e.ID == unit.ID && e.Origin == unit.Origin }) {
		t.Fatalf("failed verify record %s %+v", v.Outcome, v.Calls)
	}
	if !slices.ContainsFunc(r.Coverage.ReviewCalls, func(c report.ReviewCall) bool {
		return c.TaskKey == "review.verify" && c.Outcome == opencode.ReasonExplorationBudget && c.ToolCalls == 1 && c.RequestDigest != ""
	}) {
		t.Fatalf("the failed verify call is not listed: %+v", r.Coverage.ReviewCalls)
	}
	if x := r.CodeReview.Exploration; x == nil || !slices.ContainsFunc(x.Roles, func(c report.ExplorationCounts) bool { return c.Role == record.StageVerify && c.ReadsServed == 1 }) {
		t.Fatalf("exploration %+v", x)
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
}

// A read of exactly the lines of a cited range of the investigation (the
// strength's range, whose unit verify did not resend) is not recorded as
// that range: the record could not hold it beside the excerpt it lies in.
// It stays explored and the lineage check fails the task as before; the
// failed record is still written with its call and the read. The lineage protection stays (TC-541).
func TestExploringVerifyReadOfAnUpstreamCitedRangeStaysRefused(t *testing.T) {
	var unit record.Excerpt
	tree, script := strengthOfALongUnit(t, &unit, func(_ int, in verifyInput) opencode.Reply {
		return answerAll(in, func(c record.Candidate) []string { return []string{c.Evidence[0]} })
	})
	j := treeJob(t, tree)
	caller := &exploringVerifyCaller{scriptedCaller: scriptedCaller{script: script}, read: func() (string, int, int) { return unit.Path, 5, 13 }}
	_, res := reportAt(t, &j, secretsStub{}, caller, Budget{}, &exampleIDs{n: 0x907})
	if s := res["review.verify"]; s.Status != domain.TaskFailed || s.Reason != reasonLineageMismatch {
		t.Fatalf("verify %+v", s)
	}
	strength := record.ExcerptID(j.Snapshot.Digest, unit.Path, unit.SHA256, 5, 13)
	if len(caller.served) != 1 || caller.served[0].EvidenceID != strength {
		t.Fatalf("the read served %+v, want the strength's range", caller.served)
	}
	v := readRecord(t, j, record.StageVerify)
	if v.Accepted() || len(v.Calls) != 1 || len(v.Calls[0].ToolCalls) != 1 ||
		!slices.ContainsFunc(v.Evidence, func(e record.Excerpt) bool { return e.ID == strength && e.Origin == record.OriginExplored }) {
		t.Fatalf("failed verify record %s %+v %+v", v.Outcome, v.Calls, v.Evidence)
	}
}

// The report sets the failed verify record of a read of exactly an upstream
// cited range aside for its lineage (review_lineage_mismatch:review.verify):
// none of its content reaches the findings, the exposure count stays
// unknown, but the call that was made is listed under review.verify with
// the outcome it recorded and its read, the exploration counts it and the
// request bytes include it. TC-542
func TestReportCountsTheCallsOfASetAsideVerify(t *testing.T) {
	var unit record.Excerpt
	tree, script := strengthOfALongUnit(t, &unit, func(_ int, in verifyInput) opencode.Reply {
		return answerAll(in, func(c record.Candidate) []string { return []string{c.Evidence[0]} })
	})
	j := treeJob(t, tree)
	caller := &exploringVerifyCaller{scriptedCaller: scriptedCaller{script: script}, read: func() (string, int, int) { return unit.Path, 5, 13 }}
	r, res := reportAt(t, &j, secretsStub{}, caller, Budget{}, &exampleIDs{n: 0x908})
	if s := res["review.verify"]; s.Status != domain.TaskFailed || s.Reason != reasonLineageMismatch {
		t.Fatalf("verify %+v", s)
	}
	if !slices.Contains(r.Limitations, report.LimReviewLineage+":review.verify") {
		t.Fatalf("the verify record was not set aside: %v", r.Limitations)
	}
	if r.Coverage.LLMExposedFiles != nil {
		t.Fatalf("exposure %d with a record set aside", *r.Coverage.LLMExposedFiles)
	}
	for _, f := range r.Findings {
		if strings.HasPrefix(f.ID, "review_") && f.Validation != "unreviewed" {
			t.Fatalf("a verdict of the set-aside record reached finding %s: %s", f.ID, f.Validation)
		}
	}
	v := readRecord(t, j, record.StageVerify)
	var listed []report.ReviewCall
	for _, c := range r.Coverage.ReviewCalls {
		if c.TaskKey == "review.verify" {
			listed = append(listed, c)
		}
	}
	if len(listed) != len(v.Calls) || len(listed) != 1 || listed[0].Outcome != v.Calls[0].Outcome || listed[0].RequestDigest != v.Calls[0].RequestDigest ||
		listed[0].Role != record.StageVerify || listed[0].PackDigest != v.Calls[0].PackDigest || listed[0].ToolCalls != 1 || listed[0].ToolDigest != v.Calls[0].ToolDigest {
		t.Fatalf("listed verify calls %+v, record %+v", listed, v.Calls)
	}
	if x := r.CodeReview.Exploration; x == nil || !slices.ContainsFunc(x.Roles, func(c report.ExplorationCounts) bool {
		return c.Role == record.StageVerify && c.ReadsServed == 1 && c.LinesRead == 9
	}) {
		t.Fatalf("exploration %+v", x)
	}
	inv := readRecord(t, j, record.StageInvestigate)
	least := v.Calls[0].RequestBytes
	for _, c := range inv.Calls {
		least += c.RequestBytes
	}
	if b := r.CodeReview.RequestBytes; b == nil || *b < least {
		t.Fatalf("request bytes %v, want at least %d", b, least)
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateBuilt(report.Project(r, false)); err != nil {
		t.Fatalf("code-free export: %v", err)
	}
}

// The served range is recorded as an upstream entry only when it is that
// entry's place: the same path, blob and lines. A cited range is not
// substituted (a read of exactly its lines is not the excerpt it lies in),
// and an entry that differs from every upstream variant is refused by the
// lineage check as before. TC-541
func TestCarriedVariantKeepsTheProtection(t *testing.T) {
	snapshot, sha := strings.Repeat("5", 64), strings.Repeat("a", 64)
	id := record.ExcerptID(snapshot, "b.go", sha, 1, 154)
	unit := record.Excerpt{ID: id, Path: "b.go", SHA256: sha, Start: 1, End: 154, Kind: "code", Origin: "context"}
	read := record.Excerpt{ID: id, Path: "b.go", SHA256: sha, Start: 1, End: 154, Kind: "code", Origin: record.OriginExplored}
	cited := record.Excerpt{ID: record.ExcerptID(snapshot, "b.go", sha, 5, 13), Path: "b.go", SHA256: sha, Start: 5, End: 13, Kind: "code", Origin: record.OriginCited}
	readCited := cited
	readCited.Origin = record.OriginExplored
	inv := record.Record{Evidence: []record.Excerpt{unit, cited}}
	s := &roleStage{carried: map[string][]record.Excerpt{unit.ID: {unit}, cited.ID: {cited}}}
	if got, ok := s.carriedVariant(read); !ok || got != unit {
		t.Fatalf("read of the unit: %+v %v", got, ok)
	}
	if _, ok := s.carriedVariant(readCited); ok {
		t.Fatal("a read of a cited range was recorded as the cited range")
	}
	// An entry with the unit's ID but another place is not that entry.
	forged := read
	forged.End = 150
	if _, ok := s.carriedVariant(forged); ok {
		t.Fatal("an entry of another place was recorded as the unit")
	}
	for name, e := range map[string]record.Excerpt{
		"relabelled as a read": read,
		"other lines":          forged,
		"other kind":           func() record.Excerpt { x := unit; x.Kind = "test"; return x }(),
		"other blob":           func() record.Excerpt { x := unit; x.SHA256 = strings.Repeat("b", 64); return x }(),
	} {
		if record.CarriesUpstreamEvidence(record.Record{Evidence: []record.Excerpt{e}}, inv) {
			t.Errorf("%s: the lineage check accepted an altered upstream entry", name)
		}
	}
	if !record.CarriesUpstreamEvidence(record.Record{Evidence: []record.Excerpt{unit}}, inv) {
		t.Fatal("the unchanged entry was refused")
	}
}
