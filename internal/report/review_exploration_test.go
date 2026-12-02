package report

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// exploringRecords are an investigation that read, re-read, was refused and
// searched, and a verify that read one more range of the same file.
func exploringRecords() []*record.Record {
	inv := []record.ToolCall{
		{Tool: record.ToolRead, Path: "src/a.go", StartLine: 1, EndLine: 10, EvidenceID: "e1", Bytes: 100},
		{Tool: record.ToolRead, Path: "src/a.go", StartLine: 5, EndLine: 12, EvidenceID: "e2", Bytes: 80},
		{Tool: record.ToolRead, Path: ".env", Refusal: record.ToolNotInSnapshot},
		{Tool: record.ToolSearch, Path: "src", Query: "Close", Hits: 2, HitPaths: []string{"src/b.go"}, Bytes: 60},
	}
	ver := []record.ToolCall{
		{Tool: record.ToolRead, Path: "src/a.go", StartLine: 11, EndLine: 14, EvidenceID: "e3", Bytes: 40},
		{Tool: record.ToolList, Refusal: record.ToolOutsideScope},
	}
	return []*record.Record{
		{Stage: record.StageDocuments, Calls: []record.Call{{Role: "documents"}}},
		{Stage: record.StageInvestigate, Calls: []record.Call{{Role: "investigate", Turns: 5, ToolCalls: inv, ToolDigest: record.ToolDigest(inv)}}},
		{Stage: record.StageVerify, Calls: []record.Call{{Role: "verify", Turns: 3, ToolCalls: ver, ToolDigest: record.ToolDigest(ver)}}},
	}
}

func exploringReport(t *testing.T) Report {
	t.Helper()
	recs := exploringRecords()
	r := Report{Builder: Builder{Version: BuilderVersion}, CodeReview: &CodeReviewSection{Exploration: exploration(recs)}}
	for _, rec := range recs {
		for _, c := range rec.Calls {
			r.Coverage.ReviewCalls = append(r.Coverage.ReviewCalls, ReviewCall{Role: c.Role, TaskKey: "review." + rec.Stage,
				Turns: c.Turns, ToolCalls: len(c.ToolCalls), ToolDigest: c.ToolDigest})
		}
	}
	return r
}

// The counts come from the call records: reads requested, served and
// refused, searches, and the distinct lines and files served, per role and
// for the run (the run's lines are the union). TC-386
func TestExplorationCountsFromTheRecords(t *testing.T) {
	x := exploration(exploringRecords())
	want := ExplorationCounts{Calls: 2, ToolCalls: 6, ReadsRequested: 4, ReadsServed: 3, ReadsRefused: 1, Searches: 1, LinesRead: 14, FilesRead: 1}
	if x == nil || x.Run != want || len(x.Roles) != 2 || x.Roles[0].Role != "investigate" || x.Roles[0].LinesRead != 12 ||
		x.Roles[1].Role != "verify" || x.Roles[1].LinesRead != 4 || x.Refusals[record.ToolNotInSnapshot] != 1 || x.Refusals[record.ToolOutsideScope] != 1 {
		t.Fatalf("exploration %+v", x)
	}
	if exploration(exploringRecords()[:1]) != nil {
		t.Fatal("a run without exploring calls has an exploration object")
	}
	if got := searchedPaths(exploringRecords()[1]); len(got) != 1 || got[0] != "src/b.go" {
		t.Fatalf("searched paths %v", got)
	}
	if err := validateExploration(exploringReport(t)); err != nil {
		t.Fatal(err)
	}
}

// The validator ties the object to the call fields, refuses the fields in an
// older revision, and accepts older reports without them. TC-386
func TestExplorationValidation(t *testing.T) {
	for name, edit := range map[string]func(r *Report){
		"older builder":      func(r *Report) { r.Builder.Version = "26" },
		"object missing":     func(r *Report) { r.CodeReview.Exploration = nil },
		"calls differ":       func(r *Report) { r.CodeReview.Exploration.Run.Calls = 3 },
		"served over asked":  func(r *Report) { r.CodeReview.Exploration.Run.ReadsServed = 9 },
		"lines past the sum": func(r *Report) { r.CodeReview.Exploration.Run.LinesRead = 17 },
		"role sum":           func(r *Report) { r.CodeReview.Exploration.Roles[1].ReadsRequested = 2 },
		"unknown refusal":    func(r *Report) { r.CodeReview.Exploration.Refusals["nope"] = 1 },
		"bad digest":         func(r *Report) { r.Coverage.ReviewCalls[1].ToolDigest = "x" },
		"wrong role":         func(r *Report) { r.Coverage.ReviewCalls[0].Turns = 1 },
		"object without calls": func(r *Report) {
			for i := range r.Coverage.ReviewCalls {
				r.Coverage.ReviewCalls[i].Turns, r.Coverage.ReviewCalls[i].ToolCalls, r.Coverage.ReviewCalls[i].ToolDigest = 0, 0, ""
			}
		},
	} {
		r := exploringReport(t)
		edit(&r)
		if err := validateExploration(r); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	old := Report{Builder: Builder{Version: "26"}, CodeReview: &CodeReviewSection{}, Coverage: Coverage{ReviewCalls: []ReviewCall{{Role: "investigate"}}}}
	if err := validateExploration(old); err != nil {
		t.Fatalf("an older report without exploration: %v", err)
	}
}

// The section renders the counts in Korean with the refusal codes worded.
// TC-386
func TestExplorationRendering(t *testing.T) {
	parts := explorationParts(Korean, *exploringReport(t).CodeReview.Exploration)
	var text []string
	for _, p := range parts {
		text = append(text, p.Heading)
		text = append(text, p.Paras...)
		if p.Table != nil {
			for _, row := range p.Table.Rows {
				for _, c := range row {
					text = append(text, c.Text)
				}
			}
		}
	}
	all := strings.Join(text, "\n")
	for _, want := range []string{"모델 직접 읽기", "읽기 요청 4개 중 3개를 보냈고 1개를 거부했습니다", "요청으로 읽은 줄 14줄, 파일 1개", "스냅샷에 없는 파일", "실행 범위 밖"} {
		if !strings.Contains(all, want) {
			t.Errorf("rendering lacks %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "%!") || strings.Contains(all, "explore.") {
		t.Errorf("unrendered label or format:\n%s", all)
	}
}

// What a model call was sent by its tools counts as sent whatever the
// task's outcome: the explored ranges and the files a search showed lines
// of, also of a failed or cancelled record. Without explored, as before,
// only an accepted record's planned excerpts count.
func TestExposureCountsEveryExploringRecord(t *testing.T) {
	calls := []record.ToolCall{
		{Tool: record.ToolRead, Path: "src/a.go", StartLine: 1, EndLine: 2, EvidenceID: "e1", Bytes: 10},
		{Tool: record.ToolSearch, Query: "x", Hits: 1, HitPaths: []string{"src/b.go"}, HitLines: [][]int{{4}}, Bytes: 20},
	}
	for _, status := range []domain.TaskStatus{domain.TaskFailed, domain.TaskCancelled, domain.TaskTimedOut} {
		rec := &record.Record{Stage: record.StageInvestigate, Outcome: record.OutcomeFailed,
			Calls:    []record.Call{{Role: "investigate", RequestDigest: strings.Repeat("1", 64), Turns: 2, ToolCalls: calls, ToolDigest: record.ToolDigest(calls)}},
			Evidence: []record.Excerpt{{ID: "e1", Path: "src/a.go", Start: 1, End: 2, Origin: record.OriginExplored}, {ID: "p1", Path: "src/c.go", Start: 1, End: 1}}}
		states := map[string]*taskState{"review.investigate": {facts: TaskFacts{Status: string(status)}, review: true, reviewResult: &ReviewResult{Record: rec}}}
		sent := sentPaths(states, []string{"review.investigate"}, true)
		if !sent["src/a.go"] || !sent["src/b.go"] || sent["src/c.go"] {
			t.Fatalf("%s: sent %v", status, sent)
		}
		if planned := sentPaths(states, []string{"review.investigate"}, false); len(planned) != 0 {
			t.Fatalf("%s: planned %v", status, planned)
		}
	}
}

// A reduced record's searches that could not be stored still count in the
// exposure: the files its SearchShown names join the searched files.
func TestSearchShownCountsAsSearched(t *testing.T) {
	rec := exploringRecords()[1]
	rec.SearchShown = []record.ShownLines{{Path: "src/c.go", Lines: []int{3}}, {Path: "src/d.go"}}
	got := searchedPaths(rec)
	for _, p := range []string{"src/b.go", "src/c.go", "src/d.go"} {
		if !strings.Contains(strings.Join(got, ","), p) {
			t.Fatalf("searched paths %v lack %s", got, p)
		}
	}
}
