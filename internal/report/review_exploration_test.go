package report

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// exploringReport is a report whose investigation read, re-read, was refused
// and searched, and whose verification read one more range of the same file.
func exploringReport(t *testing.T) Report {
	t.Helper()
	x := &Exploration{
		Run: ExplorationCounts{Calls: 2, ToolCalls: 6, ReadsRequested: 4, ReadsServed: 3, ReadsRefused: 1, Searches: 1, LinesRead: 14, FilesRead: 1},
		Roles: []ExplorationCounts{{Role: "investigate", Calls: 1, ToolCalls: 4, ReadsRequested: 3, ReadsServed: 2, ReadsRefused: 1, Searches: 1, LinesRead: 12, FilesRead: 1},
			{Role: "verify", Calls: 1, ToolCalls: 2, ReadsRequested: 1, ReadsServed: 1, LinesRead: 4, FilesRead: 1}},
		Refusals: map[string]int{record.ToolNotInSnapshot: 1, record.ToolOutsideScope: 1}}
	digest := strings.Repeat("d", 64)
	return Report{Builder: Builder{Version: BuilderVersion}, CodeReview: &CodeReviewSection{Exploration: x},
		Coverage: Coverage{ReviewCalls: []ReviewCall{{Role: "documents", TaskKey: "review.documents"},
			{Role: "investigate", TaskKey: "review.investigate", Turns: 5, ToolCalls: 4, ToolDigest: digest},
			{Role: "verify", TaskKey: "review.verify", Turns: 3, ToolCalls: 2, ToolDigest: digest}}}}
}

// The validator ties the object to the call fields, refuses the fields in an
// older revision, and accepts older reports without them. TC-386
func TestExplorationValidation(t *testing.T) {
	for name, edit := range map[string]func(r *Report){
		"older builder":      func(r *Report) { atBuilder(r, "26") },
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
	if err := validateExploration(exploringReport(t)); err != nil {
		t.Fatal(err)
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
