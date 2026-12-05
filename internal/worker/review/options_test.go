package review

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// optionsCaller is a scripted caller whose attempts run with options.
type optionsCaller struct {
	*scriptedCaller
	opts opencode.ReviewOptions
}

func (c optionsCaller) ReviewOptions(string) opencode.ReviewOptions { return c.opts }

// investigateExchange names the exchange a whole-run investigation request
// belongs to by its contract.
func investigateExchange(q opencode.Request) string {
	switch {
	case strings.Contains(q.Instructions, "already_reported does not list"):
		return record.DefectPerspectivesPurpose
	case strings.Contains(q.Instructions, "Return no candidates, strengths or leads"):
		return record.ContractComparisonsPurpose
	}
	return ""
}

// optionScript answers the defect exchange with validScript's candidate
// citing the first lines of gateway.go with a range of its own, the
// comparison exchange with an unknown comparison per contract, and the
// perspectives exchange first with an output of the wrong shape, then with a
// candidate on the same narrowed lines (a duplicate under the line test) and
// one new candidate.
func optionScript(t *testing.T, comparison func(n int) opencode.Reply) map[string]func(int, opencode.Request) opencode.Reply {
	script := validScript(t)
	first := script["investigate"]
	purposes := map[string]int{}
	script["investigate"] = func(n int, q opencode.Request) opencode.Reply {
		p := investigateExchange(q)
		purposes[p]++
		in := decodeAs[investigateInput](t, q)
		switch p {
		case record.ContractComparisonsPurpose:
			if comparison != nil {
				return comparison(purposes[p])
			}
			var out []map[string]any
			for i, c := range in.Documents.Contracts {
				out = append(out, map[string]any{"contract_index": i + 1, "applies_to": c.AppliesTo, "status": "unknown",
					"reason": "계약을 정하는 분기를 발췌에서 찾지 못했다.", "document_evidence_ids": c.EvidenceIDs, "code_evidence_ids": []string{}})
			}
			return asJSON(map[string]any{"contract_comparisons": out})
		case record.DefectPerspectivesPurpose:
			if purposes[p] == 1 {
				return opencode.Reply{Output: json.RawMessage(`{"candidates":{}}`)}
			}
			gw, other := "", ""
			for _, e := range in.Scope.Excerpts {
				switch {
				case e.Path == "gateway.go" && gw == "":
					gw = cite(e)
				case e.Path != "gateway.go" && record.SourceKind(e.Path) == "code" && other == "":
					other = cite(e)
				}
			}
			cand := func(title, ev string) map[string]any {
				return map[string]any{"title": title, "condition": "호출이 실패한 뒤 다시 호출되는 경우", "mechanism": "오류 경로에서 상태를 되돌리지 않는다.",
					"impact": "다음 호출이 이전 상태를 본다.", "improvement": "오류 경로에서 상태를 정리한다.", "counterpoint": "호출자가 상태를 다시 만들 수 있다.", "evidence_ids": []string{ev}}
			}
			if r, ok := gatewayLines(in, 0, 2); ok {
				gw = r
			}
			return asJSON(map[string]any{"candidates": []map[string]any{cand("같은 줄의 같은 원인", gw), cand("오류 경로에서 상태가 남음", other)}})
		}
		if r, ok := gatewayLines(in, 0, 2); ok {
			return asJSON(map[string]any{"candidates": []map[string]any{defectCandidate("Forward가 결제 호출에도 재시도를 적용할 수 있음", r)}})
		}
		return first(n, q)
	}
	return script
}

// gatewayLines cites lines from..to (0-based, inside the excerpt) of the
// request's gateway.go excerpt as a range of its own.
func gatewayLines(in investigateInput, from, to int) (string, bool) {
	for _, e := range in.Scope.Excerpts {
		if e.Path == "gateway.go" && e.Start+to <= e.End {
			return fmt.Sprintf("%s:%d-%d", e.ID, e.Start+from, e.Start+to), true
		}
	}
	return "", false
}

// defectCandidate is a valid investigation candidate citing ev.
func defectCandidate(title string, ev ...string) map[string]any {
	return map[string]any{"title": title, "condition": "호출이 실패한 뒤 다시 호출되는 경우", "mechanism": "오류 경로에서 상태를 되돌리지 않는다.",
		"impact": "다음 호출이 이전 상태를 본다.", "improvement": "오류 경로에서 상태를 정리한다.", "counterpoint": "호출자가 상태를 다시 만들 수 있다.", "evidence_ids": ev}
}

// TC-853: the second defect exchange drops a candidate only by the line
// test of A108 (record.NarrowedOverlap) against the first exchange's
// narrowed lines, and records each drop. A first candidate that cited
// gateway.go by a whole excerpt blocks nothing; a new candidate whose
// narrowed lines share at least 2/5 of the union with a first candidate's
// is dropped whatever its cause; one on adjacent lines that do not overlap
// is kept (the report's fold and verification are what remain for it).
func TestPerspectivesDuplicateRule(t *testing.T) {
	type answer struct {
		title    string
		from, to int
	}
	cases := []struct {
		name          string
		first         func(investigateInput) string // the first exchange's gateway.go citation
		answers       []answer
		dropped, kept int
	}{
		{"whole excerpt cited first blocks nothing", func(in investigateInput) string { return excerptID(in.Scope.Excerpts, "gateway.go") },
			[]answer{{"다른 원인: 마지막 줄의 오류 무시", 3, 3}}, 0, 1},
		{"same cause on overlapping narrowed lines", func(in investigateInput) string { r, _ := gatewayLines(in, 1, 3); return r },
			[]answer{{"같은 원인을 다시 씀", 2, 4}}, 1, 0},
		{"a different cause on overlapping narrowed lines is dropped too", func(in investigateInput) string { r, _ := gatewayLines(in, 1, 3); return r },
			[]answer{{"다른 원인: 잠금 없이 상태를 읽음", 1, 2}}, 1, 0},
		{"same cause on adjacent lines that do not overlap", func(in investigateInput) string { r, _ := gatewayLines(in, 1, 2); return r },
			[]answer{{"같은 원인, 옆 줄", 3, 4}}, 0, 1},
		{"overlap below 2/5 of the union", func(in investigateInput) string { r, _ := gatewayLines(in, 0, 3); return r },
			[]answer{{"한 줄만 겹침", 3, 6}}, 0, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			j := modulesJob(t, nil)
			script := validScript(t)
			var perspective investigateInput
			script["investigate"] = func(n int, q opencode.Request) opencode.Reply {
				in := decodeAs[investigateInput](t, q)
				if _, ok := gatewayLines(in, 0, 6); !ok {
					t.Fatal("gateway.go excerpt shorter than the cases need")
				}
				if investigateExchange(q) == record.DefectPerspectivesPurpose {
					perspective = in
					var out []map[string]any
					for _, a := range c.answers {
						r, _ := gatewayLines(in, a.from, a.to)
						out = append(out, defectCandidate(a.title, r))
					}
					return asJSON(map[string]any{"candidates": out})
				}
				return asJSON(map[string]any{"candidates": []map[string]any{defectCandidate("Forward가 결제 호출에도 재시도를 적용할 수 있음", c.first(in))}})
			}
			f := &scriptedCaller{script: script}
			_, res := runRole(t, j, vetStub{obs: gatewayObservation}, optionsCaller{f, opencode.ReviewOptions{InvestigationPerspectives: true}}, "1.27.4")
			if res["review.investigate"].Status != "succeeded" {
				t.Fatalf("investigate %+v", res["review.investigate"])
			}
			inv := readRecord(t, j, "investigate")
			pass := inv.Passes[0]
			if pass.State != record.PassAccepted || pass.Duplicates != c.dropped || pass.Kept != c.kept || len(pass.Dropped) != c.dropped || len(inv.Candidates) != 1+c.kept {
				t.Fatalf("pass %+v candidates %d", pass, len(inv.Candidates))
			}
			for _, d := range pass.Dropped {
				if d.Matched != "investigate_1" || d.Title != c.answers[0].title || len(d.Ranges) != 1 || !d.Ranges[0].Narrowed || d.Ranges[0].Path != "gateway.go" {
					t.Fatalf("dropped %+v", d)
				}
			}
			// The request lists the first candidate with the lines the rule
			// compares: its narrowed lines, or the file it cited whole.
			got := perspective.AlreadyReported
			if len(got) != 1 {
				t.Fatalf("already reported %+v", got)
			}
			if c.name == "whole excerpt cited first blocks nothing" {
				if len(got[0].Lines) != 0 || !slices.Equal(got[0].Files, []string{"gateway.go"}) {
					t.Fatalf("whole excerpt listed as %+v", got[0])
				}
			} else if len(got[0].Lines) != 1 || got[0].Lines[0].Path != "gateway.go" || len(got[0].Files) != 0 {
				t.Fatalf("narrowed lines listed as %+v", got[0])
			}
		})
	}
}

// TC-863: a split investigation's defect exchange that answers comparisons
// (and a probe) its contract does not ask for keeps its candidates: the
// comparisons are left out and counted with a limitation, the task and its
// verification go on as without the split. When a repair is sent for
// another fault, it names the out-of-place field.
func TestDefectExchangeComparisonsAreLeftOut(t *testing.T) {
	for _, repair := range []bool{false, true} {
		j := modulesJob(t, nil)
		script := optionScript(t, nil)
		first := script["investigate"]
		script["investigate"] = func(n int, q opencode.Request) opencode.Reply {
			if investigateExchange(q) != "" {
				return first(n, q)
			}
			in := decodeAs[investigateInput](t, q)
			gw, _ := gatewayLines(in, 0, 2)
			cand := defectCandidate("Forward가 결제 호출에도 재시도를 적용할 수 있음", gw)
			if repair && !strings.Contains(string(q.Input), `"repair"`) {
				cand["mechanism"] = "" // a fault of form: asks a repair
			}
			comparison := map[string]any{"contract_index": 1, "applies_to": "svc", "status": "unknown", "reason": "확인하지 못했다.", "document_evidence_ids": []string{}, "code_evidence_ids": []string{}}
			return asJSON(map[string]any{"candidates": []map[string]any{cand}, "contract_comparisons": []map[string]any{comparison, comparison},
				"contract_probe": map[string]any{"contract_index": 1}})
		}
		f := &scriptedCaller{script: script}
		_, res := runRole(t, j, vetStub{obs: gatewayObservation}, optionsCaller{f, opencode.ReviewOptions{InvestigationSplit: true}}, "1.27.4")
		if res["review.investigate"].Status != "succeeded" || res["review.verify"].Status != "succeeded" {
			t.Fatalf("repair %v: investigate %+v verify %+v", repair, res["review.investigate"], res["review.verify"])
		}
		inv := readRecord(t, j, "investigate")
		if len(inv.Candidates) != 1 || inv.OutOfPlaceComparisons != 3 || !slices.Contains(inv.Limitations, record.LimComparisonsOutOfPlace) ||
			!slices.Contains(inv.Calls[len(slices.DeleteFunc(slices.Clone(inv.Calls), func(c record.Call) bool { return c.Purpose != "" }))-1].OutputErrors, record.ErrComparisonOutOfPlace) {
			t.Fatalf("repair %v: candidates %d out of place %d limitations %v calls %+v", repair, len(inv.Candidates), inv.OutOfPlaceComparisons, inv.Limitations, inv.Calls)
		}
		var repairs int
		for _, q := range f.requests {
			if q.Role == record.StageInvestigate && investigateExchange(q) == "" && strings.Contains(string(q.Input), `"repair"`) {
				repairs++
				in := decodeAs[investigateInput](t, q)
				named := 0
				for _, it := range in.Repair.Items {
					if it.Error == record.ErrComparisonOutOfPlace && (it.Field == "contract_comparisons" || it.Field == "contract_probe") {
						named++
					}
				}
				if named != 3 {
					t.Fatalf("the repair names %d out-of-place items: %+v", named, in.Repair.Items)
				}
			}
		}
		if (repairs == 1) != repair {
			t.Fatalf("repair %v: %d repair requests", repair, repairs)
		}
	}
}

// TC-864: a cancellation during a purpose exchange keeps the investigation's record:
// a failed record that holds the accepted comparison exchange (its output
// discarded) and the cancelled exchange as a pass without its result, with
// every call accounted for and no review_record_failed.
func TestCancelDuringAPurposeExchangeKeepsTheRecord(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	j := modulesJob(t, nil)
	script := optionScript(t, nil)
	first := script["investigate"]
	script["investigate"] = func(n int, q opencode.Request) opencode.Reply {
		if investigateExchange(q) == record.DefectPerspectivesPurpose {
			cancel()
		}
		return first(n, q)
	}
	opts := opencode.ReviewOptions{InvestigationSplit: true, InvestigationPerspectives: true}
	h, err := discovery.Wrap(Handler{Static: vetStub{obs: gatewayObservation}, Caller: optionsCaller{&scriptedCaller{script: script}, opts}},
		discovery.Config{Observer: discovery.StaticObserver{Versions: map[string]string{"go": "1.27.4"}}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.Plan(WithAttemptSourceIndex(t.Context(), j), j)
	if err != nil {
		t.Fatal(err)
	}
	var res analysis.TaskResult
	for _, task := range plan {
		if task.Key == "review.investigate" {
			res = h.Run(WithAttemptSourceIndex(ctx, j), j, task, nil)
			break
		}
		h.Run(WithAttemptSourceIndex(t.Context(), j), j, task, nil)
	}
	if res.Status != domain.TaskCancelled || slices.Contains(res.Limitations, "review_record_failed") || len(res.Artifacts) != 1 {
		t.Fatalf("investigate %+v", res)
	}
	inv := readRecord(t, j, "investigate")
	if inv.Outcome != record.OutcomeFailed || len(inv.Passes) != 2 || inv.Passes[0].State != record.PassAccepted ||
		inv.Passes[1].Purpose != record.DefectPerspectivesPurpose || inv.Passes[1].State != record.PassFailed || inv.Passes[1].Reason != "cancelled" ||
		inv.Passes[1].Calls != 1 || !slices.Contains(inv.Limitations, record.LimDefectPerspectivesPassUnavailable) {
		t.Fatalf("record %s passes %+v limitations %v", inv.Outcome, inv.Passes, inv.Limitations)
	}
}

// TC-866: a supplementary instruction asks only for what the output
// contract of every request it is attached to can carry: each JSON field it
// names in backquotes (a key of some contract) is a key of each of those
// contracts. A field one contract has and another lacks (partial_support of
// the follow-up review) would make a strict decoder reject the whole output
// of the other request.
func TestSupplementsAskOnlyWhatTheContractCarries(t *testing.T) {
	contracts := map[string]string{"investigate": investigateContract, "comparisons": comparisonsContract, "contract": contractOutput,
		"verify": verifyContract, "triage": triageContract, "interpret": interpretContract, "leads": investigateContract + investigateLeadsContract}
	attached := map[string][]string{
		reviewpack.ContractComparisonFile: {"investigate", "comparisons", "contract"},
		reviewpack.SnapshotAnswersFile:    {"verify", "triage"},
		reviewpack.DiagnosticCauseFile:    {"interpret", "triage", "verify"},
		reviewpack.LeadsConditionsFile:    {"leads"},
	}
	keys := map[string]bool{}
	key := regexp.MustCompile(`"([a-z_]+)":`)
	for _, c := range contracts {
		for _, m := range key.FindAllStringSubmatch(c, -1) {
			keys[m[1]] = true
		}
	}
	keys["partial_support"] = true // the follow-up review's field, named by its schema
	quoted := regexp.MustCompile("`([a-z_]+)`")
	for file, roles := range attached {
		text := readPrompt(t, file)
		for _, m := range quoted.FindAllStringSubmatch(text, -1) {
			if !keys[m[1]] {
				continue // a value (inconclusive) or an input field, not an output key
			}
			for _, r := range roles {
				if !strings.Contains(contracts[r], `"`+m[1]+`":`) {
					t.Errorf("%s asks for %s, which the %s contract does not carry", file, m[1], r)
				}
			}
		}
	}
	text := readPrompt(t, reviewpack.ContractComparisonFile)
	for _, want := range []string{"`reason`", "`code_evidence_ids`"} {
		if !strings.Contains(text, want) {
			t.Errorf("the comparison supplement does not name %s", want)
		}
	}
}

// readPrompt reads an instruction file of the review pack.
func readPrompt(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "prompts", "review", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TC-851, TC-853: with investigation_split and investigation_perspectives the
// whole-run investigation is one task of three exchanges in one record: the
// defect exchange (defect instructions, no comparisons), the comparison
// exchange over the same excerpts, and the second defect exchange that lists
// the first exchange's candidates, is repaired once, and whose candidate on
// the same lines is dropped before verification. The calls number on, carry
// their purposes, and the passes count what each did.
func TestSplitAndPerspectivesInOneInvestigation(t *testing.T) {
	j := modulesJob(t, nil)
	f := &scriptedCaller{script: optionScript(t, nil)}
	opts := opencode.ReviewOptions{InvestigationSplit: true, InvestigationPerspectives: true}
	plan, res := runRole(t, j, vetStub{obs: gatewayObservation}, optionsCaller{f, opts}, "1.27.4")
	for _, r := range rows(plan, res) {
		if r.key == "review.investigate" && r.status != "succeeded" {
			t.Fatalf("investigate %+v", r)
		}
	}
	inv := readRecord(t, j, "investigate")
	if !slices.Equal(inv.ReviewOptions, []string{record.OptionInvestigationPerspectives, record.OptionInvestigationSplit}) {
		t.Fatalf("options %v", inv.ReviewOptions)
	}
	if len(inv.Passes) != 2 || inv.Passes[0].Purpose != record.ContractComparisonsPurpose || inv.Passes[0].State != record.PassAccepted || inv.Passes[0].Calls != 1 ||
		inv.Passes[1].Purpose != record.DefectPerspectivesPurpose || inv.Passes[1].State != record.PassAccepted || inv.Passes[1].Calls != 2 ||
		inv.Passes[1].Returned != 2 || inv.Passes[1].Duplicates != 1 || inv.Passes[1].Kept != 1 || len(inv.Passes[1].Dropped) != 1 || inv.Passes[1].Dropped[0].Matched != "investigate_1" {
		t.Fatalf("passes %+v", inv.Passes)
	}
	var purposes []string
	for i, c := range inv.Calls {
		if c.Attempt != i+1 {
			t.Fatalf("call %d attempt %d", i, c.Attempt)
		}
		purposes = append(purposes, c.Purpose)
	}
	if !slices.Equal(purposes, []string{"", record.ContractComparisonsPurpose, record.DefectPerspectivesPurpose, record.DefectPerspectivesPurpose}) {
		t.Fatalf("purposes %v", purposes)
	}
	if !slices.Contains(inv.Calls[0].PackFiles, reviewpack.DefectsFile) || !slices.Contains(inv.Calls[1].PackFiles, reviewpack.ContractsFile) ||
		!slices.Contains(inv.Calls[2].PackFiles, reviewpack.PerspectivesFile) || slices.Contains(inv.Calls[0].PackFiles, "investigate.md") {
		t.Fatalf("pack files %v / %v / %v", inv.Calls[0].PackFiles, inv.Calls[1].PackFiles, inv.Calls[2].PackFiles)
	}
	if len(inv.Candidates) != 2 || inv.Candidates[1].ID != "investigate_2" || len(inv.ContractComparisons) == 0 {
		t.Fatalf("candidates %d comparisons %d", len(inv.Candidates), len(inv.ContractComparisons))
	}
	// The three exchanges sent the same excerpts; only the comparison
	// exchange offered locations, only the perspectives listed candidates.
	var investigates []investigateInput
	for _, q := range f.requests {
		if q.Role == record.StageInvestigate && !strings.Contains(string(q.Input), `"repair"`) {
			investigates = append(investigates, decodeAs[investigateInput](t, q))
		}
	}
	if len(investigates) != 3 {
		t.Fatalf("%d investigate requests", len(investigates))
	}
	ids := func(in investigateInput) []string {
		var out []string
		for _, e := range in.Scope.Excerpts {
			out = append(out, e.ID)
		}
		return out
	}
	for _, in := range investigates[1:] {
		if !slices.Equal(ids(in), ids(investigates[0])) {
			t.Fatal("an exchange sent other excerpts than the defect exchange")
		}
	}
	if len(investigates[0].AlreadyReported) != 0 || len(investigates[1].AlreadyReported) != 0 || len(investigates[2].AlreadyReported) != 1 ||
		investigates[2].AlreadyReported[0].Title != inv.Candidates[0].Title || len(investigates[2].AlreadyReported[0].Lines) == 0 {
		t.Fatalf("already reported %+v", investigates[2].AlreadyReported)
	}
	if investigates[2].Scope.LeadLimit != 0 || investigates[1].Scope.LeadLimit != 0 || len(investigates[2].NavigationCandidates) != 0 {
		t.Fatal("a purpose exchange offered leads or locations")
	}
	for _, q := range f.requests {
		if q.Role == record.StageInvestigate && investigateExchange(q) == "" && strings.Contains(q.Instructions, `"contract_comparisons":[`) {
			t.Fatal("the defect exchange's contract asks for comparisons")
		}
	}
	// Both investigation candidates reach the verification.
	ver := readRecord(t, j, "verify")
	got := 0
	for _, c := range ver.Candidates {
		if strings.HasPrefix(c.ID, "investigate_") {
			got++
		}
	}
	if got != 2 {
		t.Fatalf("verify got %d investigation candidates", got)
	}
	for _, stage := range []string{"environment", "documents", "interpret", "verify"} {
		if r := readRecord(t, j, stage); !slices.Equal(r.ReviewOptions, inv.ReviewOptions) {
			t.Fatalf("%s options %v", stage, r.ReviewOptions)
		}
	}
}

// TC-852: a comparison exchange that fails leaves the task accepted on the
// defect exchange with its limitation and no comparisons; without a
// contract the exchange is not sent and that is no failure.
func TestComparisonPassEndsWithoutItsResult(t *testing.T) {
	j := modulesJob(t, nil)
	f := &scriptedCaller{script: optionScript(t, func(int) opencode.Reply { return opencode.Reply{Reason: "model_unavailable"} })}
	_, res := runRole(t, j, vetStub{obs: gatewayObservation}, optionsCaller{f, opencode.ReviewOptions{InvestigationSplit: true}}, "1.27.4")
	if res["review.investigate"].Status != "succeeded" {
		t.Fatalf("investigate %+v", res["review.investigate"])
	}
	inv := readRecord(t, j, "investigate")
	if len(inv.Passes) != 1 || inv.Passes[0].State != record.PassFailed || inv.Passes[0].Reason != "model_unavailable" || inv.Passes[0].Calls != 1 ||
		!slices.Contains(inv.Limitations, record.LimContractComparisonPassUnavailable) || inv.ContractComparisons != nil || len(inv.Candidates) != 1 {
		t.Fatalf("record %+v %v", inv.Passes, inv.Limitations)
	}
	// No contract: not sent, no limitation.
	j = modulesJob(t, nil)
	script := optionScript(t, nil)
	docs := script["documents"]
	script["documents"] = func(n int, q opencode.Request) opencode.Reply {
		var out map[string]any
		_ = json.Unmarshal(docs(n, q).Output, &out)
		out["contracts"], out["conflicts"], out["questions"] = []any{}, []any{}, []any{}
		return asJSON(out)
	}
	f = &scriptedCaller{script: script}
	runRole(t, j, vetStub{obs: gatewayObservation}, optionsCaller{f, opencode.ReviewOptions{InvestigationSplit: true}}, "1.27.4")
	inv = readRecord(t, j, "investigate")
	if len(inv.Passes) != 1 || !reflect.DeepEqual(inv.Passes[0], record.Pass{Purpose: record.ContractComparisonsPurpose, State: record.PassNotSent, Reason: record.PassNoContracts}) ||
		slices.Contains(inv.Limitations, record.LimContractComparisonPassUnavailable) {
		t.Fatalf("record %+v %v", inv.Passes, inv.Limitations)
	}
}

// TC-854: the purpose exchanges count under their own ledger keys with their
// own bound, outside the call ceiling: the scope artifact keeps the
// whole-run bound 15 and its calls_before_slices leaves them out.
func TestPurposeCallBounds(t *testing.T) {
	purpose := record.PurposeTask("review.investigate", record.ContractComparisonsPurpose)
	if record.TaskMaxCalls(purpose) != record.PurposeMaxCalls || record.TaskMaxCalls("review.investigate") != record.RoleMaxCalls ||
		!record.IsPurposeTask(purpose) || record.IsPurposeTask("review.investigate") || record.IsPurposeTask("review.investigate/other") {
		t.Fatal("purpose bound")
	}
	j := modulesJob(t, nil)
	f := &scriptedCaller{script: optionScript(t, nil)}
	runRole(t, j, vetStub{obs: gatewayObservation}, optionsCaller{f, opencode.ReviewOptions{InvestigationSplit: true, InvestigationPerspectives: true}}, "1.27.4")
	doc, err := record.DecodeScope(mustRead(t, scopePath(j)), scopeExpect(j))
	if err != nil {
		t.Fatal(err)
	}
	purposeCalls := 0
	for _, c := range readRecord(t, j, "investigate").Calls {
		if c.Purpose != "" {
			purposeCalls++
		}
	}
	// The scope task follows every whole-run role: their counted calls,
	// the purpose exchanges' left out, are calls_before_slices.
	whole := 0
	for line := range strings.SplitSeq(string(mustRead(t, callsPath(j))), "\n") {
		if slices.Contains([]string{"review.environment", "review.documents", "review.investigate", "review.interpret", record.TaskLeads, "review.verify"}, line) {
			whole++
		}
	}
	if purposeCalls == 0 || doc.Budget.WholeRunMaxCalls != record.WholeRunMaxCalls || doc.Budget.CallsBeforeSlices != whole {
		t.Fatalf("budget %+v, %d whole-run calls, %d purpose calls", doc.Budget, whole, purposeCalls)
	}
}

// TC-858: review_supplements attaches each supplementary instruction to the
// requests it is for and to no other: the diagnostic cause to the
// interpretation (and the verification of its candidates), the snapshot
// answers to the verification, the contract comparison form to the
// whole-run investigation that compares contracts; the files are in each
// call's pack_files and digest.
func TestSupplementsAttachByRole(t *testing.T) {
	j := modulesJob(t, nil)
	f := &scriptedCaller{script: validScript(t)}
	runRole(t, j, vetStub{obs: gatewayObservation}, optionsCaller{f, opencode.ReviewOptions{ReviewSupplements: true}}, "1.27.4")
	want := map[string][]string{
		"environment": {}, "documents": {},
		"investigate": {reviewpack.ContractComparisonFile},
		"interpret":   {reviewpack.DiagnosticCauseFile},
		"verify":      {reviewpack.DiagnosticCauseFile, reviewpack.SnapshotAnswersFile},
	}
	for stage, files := range want {
		r := readRecord(t, j, stage)
		var got []string
		for _, p := range r.Calls[0].PackFiles {
			if slices.Contains(reviewpack.OptionFiles, p) {
				got = append(got, p)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, files) && !(len(got) == 0 && len(files) == 0) {
			t.Errorf("%s: %v, want %v", stage, got, files)
		}
	}
	for _, q := range f.requests {
		if q.Role == record.StageEnvironment && strings.Contains(q.Instructions, "보충 지침") {
			t.Fatal("the environment request carries a supplement")
		}
	}
}

// TC-860: a run with all four options reaches the report: coverage.ai_review
// lists them, the code review section counts what each did from the records
// (the passes, the maps, the supplement calls), the Markdown and HTML show
// them, and the purpose calls are listed under the whole-run investigation.
// The run's investigation record and report are the options examples.
func TestAllOptionsReachTheReport(t *testing.T) {
	j := mapJob(t)
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000881", "0195f3a0-0000-7000-8000-000000000882"
	pinExampleSnapshot(t, &j)
	f := &scriptedCaller{script: optionScript(t, nil)}
	all := opencode.ReviewOptions{InvestigationSplit: true, InvestigationPerspectives: true, RepositoryMap: true, ReviewSupplements: true}
	h, err := discovery.Wrap(Handler{Static: exampleStatic(t), Caller: optionsCaller{f, all}, Budget: Budget{RequestBytes: 80000}}, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithAttemptSourceIndex(t.Context(), j)
	plan, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]analysis.TaskResult{}
	for _, task := range plan {
		results[task.Key] = h.Run(ctx, j, task, nil)
	}
	inv := readRecord(t, j, "investigate")
	if len(inv.Passes) != 2 || inv.RepositoryMap == nil || inv.RepositoryMap.State != record.MapSent {
		t.Fatalf("investigation %+v %+v", inv.Passes, inv.RepositoryMap)
	}
	in := exampleInput(t, j, h, plan, results, &exampleIDs{n: 0x880})
	r, err := report.Build(in, report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Coverage.AIReview.ReviewOptions, record.ReviewOptionNames) || r.CodeReview == nil || r.CodeReview.ReviewOptions == nil {
		t.Fatalf("report options %v", r.Coverage.AIReview.ReviewOptions)
	}
	x := r.CodeReview.ReviewOptions
	if len(x.Passes) != 2 || x.Passes[0].Accepted != 1 || x.Passes[1].Kept != 1 || x.Passes[1].Duplicates != 1 || x.RepositoryMap == nil || x.RepositoryMap.States[record.MapSent] == 0 ||
		x.Supplements == nil || x.Supplements.Calls[reviewpack.SnapshotAnswersFile] == 0 {
		t.Fatalf("counts %+v", x)
	}
	purposes := 0
	for _, c := range r.Coverage.ReviewCalls {
		if c.Purpose == record.ContractComparisonsPurpose || c.Purpose == record.DefectPerspectivesPurpose {
			purposes++
			if c.TaskKey != "review.investigate" {
				t.Fatalf("purpose call under %s", c.TaskKey)
			}
		}
	}
	if purposes != 3 {
		t.Fatalf("%d purpose calls listed", purposes)
	}
	md := string(report.RenderMarkdownAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull))
	html, err := report.RenderHTMLAt(r, strings.Repeat("0", 64), report.Korean, report.DetailFull)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{md, string(html)} {
		if !strings.Contains(out, "비교 후보 설정") || !strings.Contains(out, "관점별 두 번째 결함 탐색") || !strings.Contains(out, "저장소 지도") {
			t.Fatal("the rendering lacks the options")
		}
	}
	storeOptionsExample(t, "investigate.json", mustRead(t, recordPath(j, "investigate")))
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	storeOptionsExample(t, "report.json", raw)
}

// storeOptionsExample writes or compares an options example.
func storeOptionsExample(t *testing.T, name string, raw []byte) {
	t.Helper()
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	// Outside examples/review: the pinned default requests stay exactly the
	// requests of before the options.
	dir := filepath.Join(exampleDir, "..", "options")
	p := filepath.Join(dir, name)
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") != "1" {
		compareStoredExample(t, p, pretty.Bytes())
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, pretty.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
