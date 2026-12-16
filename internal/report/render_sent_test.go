package report

import (
	"html"
	"strconv"
	"strings"
	"testing"
)

// noModelRun is the stored example as a run with no model configured: the
// AI review did not run, every call record was never sent (no request
// digest) and the gap count leaves out the gaps that only say so.
func noModelRun(t *testing.T) Report {
	t.Helper()
	r := exampleReport(t)
	reason, status := "model_not_configured", "unsupported"
	r.Coverage.AIReview = AIReview{Status: AIReviewNotPerformed, Reason: strPtr("review_results_not_accepted"),
		RequiredTasks: []AIReviewTask{{Key: "review.investigate", TaskStatus: &status, Result: "not_succeeded", Reason: &reason}}}
	for i := range r.Coverage.ReviewCalls {
		c := &r.Coverage.ReviewCalls[i]
		c.RequestDigest, c.Model, c.Version, c.Outcome, c.Effort = "", "", "", "model_not_configured", ""
	}
	counted, aiOnly := CountedGaps(r)
	if len(aiOnly) == 0 || len(counted) == len(r.Gaps) {
		t.Fatal("the example has no gap that only says the AI review did not run")
	}
	areas := *r.Summary.Areas
	areas.Gaps = len(counted)
	r.Summary.Areas = &areas
	return r
}

// outputs are the Markdown and HTML exports at both detail levels.
func outputs(t *testing.T, r Report) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range []string{DetailSummary, DetailFull} {
		out["markdown-"+d] = string(RenderMarkdownAt(r, "", Korean, d))
		h, err := RenderHTMLAt(r, "", Korean, d)
		if err != nil {
			t.Fatal(err)
		}
		out["html-"+d] = string(h)
	}
	return out
}

// TC-1399: a graded revision shows one gap count wherever a gap count is
// shown: the coverage line, the overview sentence, the state table and the
// gaps section. The gaps that only say the AI review did not run are one
// separate line and stay listed in their own fold.
func TestOneGapCountEverywhere(t *testing.T) {
	r := noModelRun(t)
	all, shown := len(r.Gaps), r.Summary.Areas.Gaps
	_, aiOnly := CountedGaps(r)
	for name, out := range outputs(t, r) {
		md := strings.HasPrefix(name, "markdown")
		esc := func(s string) string {
			if md {
				return mdText(s)
			}
			return html.EscapeString(s)
		}
		if strings.Contains(out, esc(tf(Korean, "attention.analysis_gaps", all))) || !strings.Contains(out, esc(tf(Korean, "attention.analysis_gaps", shown))) {
			t.Errorf("%s: the coverage line does not count %d gaps", name, shown)
		}
		if strings.Contains(out, esc(Korean.Label("count.gaps.gaps")+" "+strconv.Itoa(all))) {
			t.Errorf("%s: the state table counts %d gaps", name, all)
		}
		if !strings.Contains(out, esc(tf(Korean, "gaps.ai_only", len(aiOnly)))) {
			t.Errorf("%s: the gaps that only say the AI review did not run are not reachable", name)
		}
		if strings.HasSuffix(name, DetailSummary) {
			if strings.Contains(out, esc("분석 공백 "+strconv.Itoa(all)+"건(")) ||
				!strings.Contains(out, esc(tf(Korean, "gaps.ai_only_line", len(aiOnly)))) {
				t.Errorf("%s: the overview sentence does not count %d gaps apart from %d", name, shown, len(aiOnly))
			}
		}
	}
	// A run whose AI review ran counts every gap, as before.
	ran := exampleReport(t)
	if _, aiOnly := CountedGaps(ran); len(aiOnly) != 0 {
		t.Fatal("a run with its AI review has gaps apart")
	}
	if md := string(RenderMarkdownAt(ran, "", Korean, DetailSummary)); !strings.Contains(md, mdText(tf(Korean, "attention.analysis_gaps", len(ran.Gaps)))) {
		t.Error("the coverage line of a run with its AI review does not count every gap")
	}
}

// section is the text of one section of an output, from its anchor to the
// next section's.
func section(out, id, next string) string {
	start := strings.Index(out, `id="`+id+`"`)
	if start < 0 {
		return ""
	}
	end := strings.Index(out[start:], `id="`+next+`"`)
	if end < 0 {
		return out[start:]
	}
	return out[start : start+end]
}

// TC-1400: when the AI review did not run, the AI section's first visible
// line says so with its status words ("실행 안 함 · 모델 없음" without a
// model); the sentence that the review found nothing and the request counts
// are not shown. A review that ran keeps its layout.
func TestAISectionSaysTheReviewDidNotRun(t *testing.T) {
	r := noModelRun(t)
	want := Korean.Label("reading.ai_no_model")
	if aiNotRunText(Korean, r) != want {
		t.Fatalf("status words %q", aiNotRunText(Korean, r))
	}
	for name, out := range outputs(t, r) {
		cr := section(out, SectionCodeReview, SectionGaps)
		esc := mdText
		if strings.HasPrefix(name, "html") {
			esc = html.EscapeString
		}
		if cr == "" || !strings.Contains(cr, esc(want)) {
			t.Fatalf("%s: the AI section lacks %q", name, want)
		}
		if strings.HasPrefix(name, "markdown") {
			body := strings.TrimSpace(cr[strings.Index(cr, "## "):])
			lines := strings.Split(body, "\n")
			if len(lines) < 3 || lines[2] != mdText(want) {
				t.Errorf("%s: the AI section's first line is %q", name, lines)
			}
		}
		for _, key := range []string{"review.reading_no_evidence", "review.reading_none", "review.reading_actions"} {
			if strings.Contains(cr, esc(Korean.Label(key))) {
				t.Errorf("%s: the AI section that did not run shows %q", name, Korean.Label(key))
			}
		}
		if strings.Contains(cr, esc(tf(Korean, "review.reading_requests", 0, 0))) {
			t.Errorf("%s: the AI section that did not run shows its request counts", name)
		}
	}
	// A configured model whose results were not accepted keeps its words.
	failed := noModelRun(t)
	other := "model_unavailable"
	failed.Coverage.AIReview.RequiredTasks[0].Reason = &other
	if aiNotRunText(Korean, failed) != Korean.Label("reading.ai_no_result") {
		t.Errorf("status words %q", aiNotRunText(Korean, failed))
	}
	// A review that ran lists its findings as before.
	ran := exampleReport(t)
	md := string(RenderMarkdownAt(ran, "", Korean, DetailSummary))
	if cr := section(md, SectionCodeReview, SectionGaps); !strings.Contains(cr, mdText(Korean.Label("review.reading_actions"))) {
		t.Error("the AI section of a review that ran lacks its findings")
	}
}

// TC-1401: a graded revision counts and shows only the model calls it sent
// (a request digest): the AI section's call line, the state table and the
// ledger count the calls sent, a run that sent none states no request size,
// and the run records name a call never sent "보내지 않은 요청".
func TestOnlySentCallsAreCalls(t *testing.T) {
	r := noModelRun(t)
	records := len(r.Coverage.ReviewCalls)
	if records == 0 || r.CodeReview.Calls != records || r.CodeReview.RequestBytes == nil || *r.CodeReview.RequestBytes == 0 {
		t.Fatal("the example records no call with a request size")
	}
	for name, out := range outputs(t, r) {
		esc := mdText
		if strings.HasPrefix(name, "html") {
			esc = html.EscapeString
		}
		for _, s := range []string{
			tf(Korean, "review.calls", records, r.CodeReview.AcceptedCalls),
			tf(Korean, "review.request_bytes", *r.CodeReview.RequestBytes),
			Korean.Label("count.code_review.calls") + " " + strconv.Itoa(records),
		} {
			if strings.Contains(out, esc(s)) {
				t.Errorf("%s: shows %q", name, s)
			}
		}
		if strings.Contains(out, esc(strings.SplitN(Korean.Label("ledger.bytes"), "%", 2)[0])) {
			t.Errorf("%s: states the request size of requests never sent", name)
		}
		if strings.HasSuffix(name, DetailFull) && (!strings.Contains(out, esc(Korean.Label("appendix.call_not_sent"))) || strings.Contains(out, Korean.Label("appendix.call")+" <code>") || strings.Contains(out, "- "+Korean.Label("appendix.call")+" `")) {
			t.Errorf("%s: the run records do not name the requests not sent", name)
		}
	}
	if c := overviewCounts(r, SectionCodeReview); c["calls"] != 0 {
		t.Errorf("state table calls %d", c["calls"])
	}
	// A run that sent some calls counts those.
	mixed := exampleReport(t)
	mixed.Coverage.ReviewCalls[0].RequestDigest = ""
	if c := overviewCounts(mixed, SectionCodeReview); c["calls"] != records-1 {
		t.Errorf("state table calls %d, want %d", c["calls"], records-1)
	}
	md := string(RenderMarkdownAt(mixed, "", Korean, DetailFull))
	if !strings.Contains(md, mdText(tf(Korean, "review.calls", records-1, mixed.CodeReview.AcceptedCalls))) ||
		!strings.Contains(md, mdText(tf(Korean, "review.request_bytes", *mixed.CodeReview.RequestBytes))) {
		t.Error("the AI section of a run that sent calls does not count them with their request size")
	}
	// An earlier builder's revision reads as it was stored.
	old := noModelRun(t)
	old.Summary.Areas = nil
	if c := overviewCounts(old, SectionCodeReview); c["calls"] != records {
		t.Errorf("an ungraded revision's calls %d", c["calls"])
	}
}
