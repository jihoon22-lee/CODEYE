package report

import (
	"regexp"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/opengrep"
)

// Every rule of the embedded codeye-taint pack has a Korean description
// whose first sentence names the rule's CWE (the title uses that sentence),
// and no description is left for a rule the pack does not have.
func TestOpengrepRulesHaveKoreanDescriptions(t *testing.T) {
	cwe := map[string]string{}
	for _, l := range opengrep.Languages() {
		for _, block := range regexp.MustCompile(`(?m)^  - id: `).Split(string(l.File), -1)[1:] {
			id := strings.Fields(block)[0]
			m := regexp.MustCompile(`cwe: \["(CWE-\d+)"\]`).FindStringSubmatch(block)
			if m == nil {
				t.Fatalf("%s has no CWE", id)
			}
			cwe[id] = m[1]
		}
	}
	if len(cwe) != len(opengrep.RuleIDs()) {
		t.Fatalf("rules %d, ids %d", len(cwe), len(opengrep.RuleIDs()))
	}
	for _, id := range opengrep.RuleIDs() {
		text := Korean.RuleDescriptions[opengrep.AnalyzerID+":"+id]
		if first := firstSentence(text); !strings.Contains(first, "("+cwe[id]+")") || len([]rune(first)) > summaryMessageRunes {
			t.Fatalf("%s: description %q", id, text)
		}
	}
	for key := range Korean.RuleDescriptions {
		rule, ok := strings.CutPrefix(key, opengrep.AnalyzerID+":")
		if ok && cwe[rule] == "" {
			t.Fatalf("description for an unknown rule %s", key)
		}
		// Titles of the other analyzers' rules stay their whole description.
		if text := Korean.RuleDescriptions[key]; !ok && firstSentence(text) != text {
			t.Fatalf("%s: description has more than one sentence", key)
		}
		if _, _, split := splitRuleDescription(Korean.RuleDescriptions[key]); ok && !split {
			t.Fatalf("%s: description has no fix after its impact", key)
		}
	}
}

// The taint flow steps of the Opengrep pack (examples/observations-opengrep.json,
// a real envelope) stay related locations of the observation in the full and
// the code-free report; suppressed results stay observations, not findings.
func TestOpengrepFlowStepsSurviveReportProjection(t *testing.T) {
	f := analyzerFixture(t, nil, taskSpec{key: "opengrep", status: "succeeded", doc: readExample(t, "opengrep")})
	r := build(t, f.in, DefaultRegistry())
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if len(r.Observations) != 10 || len(r.Findings) != 8 {
		t.Fatalf("observations %d findings %d", len(r.Observations), len(r.Findings))
	}
	var flow *Observation
	suppressed := 0
	for i, o := range r.Observations {
		if o.Tool != "any.opengrep" {
			t.Fatalf("tool %q", o.Tool)
		}
		if o.Suppressed {
			suppressed++
		}
		if o.RuleID == "codeye.python.command-injection" && o.Location != nil && o.Location.StartLine == 16 {
			flow = &r.Observations[i]
		}
	}
	if suppressed != 2 || flow == nil || len(flow.Related) != 6 {
		t.Fatalf("suppressed %d flow %+v", suppressed, flow)
	}
	source, callee := flow.Related[0], flow.Related[3]
	if source.Kind != "tool_flow_step" || source.Location == nil || source.Location.StartLine != 15 || source.RawMessage == nil ||
		*source.RawMessage != "taint flow step 1 of 6: source" || source.RawRef == nil || source.RawRef.ArtifactID != flow.RawRef.ArtifactID {
		t.Fatalf("flow source %+v", source)
	}
	if callee.Location == nil || callee.Location.StartLine != 9 || *callee.RawMessage != "taint flow step 4 of 6: callee parameter" {
		t.Fatalf("callee step %+v", callee)
	}
	full, err := RenderHTML(r, "test", Korean)
	if err != nil || !strings.Contains(string(full), "taint flow step 4 of 6: callee parameter") {
		t.Fatalf("render lost the flow steps: %v", err)
	}
	// The finding carries the rule description: its first two sentences are
	// the impact and the rest is the fix, so a finding the review supports
	// shows both in its action card in either format.
	supported := r
	supported.Findings = append([]Finding(nil), r.Findings...)
	for i, finding := range supported.Findings {
		if !strings.HasPrefix(finding.Impact, "요청 입력이") || !strings.Contains(finding.Impact, "(CWE-") || finding.Recommendation.Summary == textRecommendation {
			t.Fatalf("finding text %q / %q", finding.Impact, finding.Recommendation.Summary)
		}
		supported.Findings[i].Validation = ValidationSupported
	}
	html, err := RenderHTML(supported, "test", Korean)
	if err != nil {
		t.Fatal(err)
	}
	// Markdown escapes the punctuation of the text.
	md := string(RenderMarkdownAt(supported, "test", Korean, DetailFull))
	if !strings.Contains(string(html), "서버 권한으로 다른 명령이 실행될 수 있습니다.") || !strings.Contains(string(html), "shlex.quote로 각 인자를 인용하세요.") ||
		!strings.Contains(md, `서버 권한으로 다른 명령이 실행될 수 있습니다\.`) || !strings.Contains(md, `shlex\.quote로 각 인자를 인용하세요\.`) {
		t.Fatal("the rule description's impact or fix is not rendered")
	}
	// Without a review the diagnostics list shows the first sentence and
	// the code-free export keeps both fixed texts.
	if !strings.Contains(string(full), "(CWE-78)") {
		t.Fatal("the diagnostics list lost the rule description")
	}
	free := Project(r, false)
	if err := ValidateBuilt(free); err != nil {
		t.Fatal(err)
	}
	for _, finding := range free.Findings {
		if !strings.Contains(finding.Impact, "(CWE-") || finding.Recommendation.Summary == textRecommendation || finding.Recommendation.Summary == textOmitted {
			t.Fatalf("code-free finding text %q / %q", finding.Impact, finding.Recommendation.Summary)
		}
	}
	for _, o := range free.Observations {
		for _, rel := range o.Related {
			if rel.RawMessage != nil || rel.Excerpt != nil || rel.Location == nil {
				t.Fatalf("code-free flow step %+v", rel)
			}
		}
	}
}

// TC-1595: no Opengrep result is on the default list. Each one is reference
// with its own reason (noisy_rule, or test_or_example_code in test code),
// keeps its finding, its observation and its severity, and the counts under
// reference follow.
func TestOpengrepResultsAreReference(t *testing.T) {
	f := analyzerFixture(t, nil, taskSpec{key: "opengrep", status: "succeeded", doc: readExample(t, "opengrep")})
	r := build(t, f.in, DefaultRegistry())
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if len(r.Findings) == 0 || r.Summary.Areas == nil {
		t.Fatalf("findings %d areas %v", len(r.Findings), r.Summary.Areas)
	}
	reasons := map[string]int{}
	for _, o := range r.Observations {
		if o.Suppressed {
			continue
		}
		if o.Reference != RefNoisyRule && o.Reference != RefTestCode {
			t.Fatalf("observation %s (%s) reference %q", o.ID, o.RuleID, o.Reference)
		}
	}
	for _, x := range r.Findings {
		if x.Reference != RefNoisyRule && x.Reference != RefTestCode {
			t.Fatalf("finding %s reference %q", x.ID, x.Reference)
		}
		if x.Severity == "" {
			t.Fatalf("finding %s lost its severity", x.ID)
		}
		reasons[x.Reference]++
	}
	a := r.Summary.Areas
	if a.StaticAnalysis != 0 || a.Reference != len(r.Findings) || a.ByReason[RefNoisyRule] != reasons[RefNoisyRule] || reasons[RefNoisyRule] == 0 {
		t.Fatalf("areas %+v reasons %v", a, reasons)
	}
}
