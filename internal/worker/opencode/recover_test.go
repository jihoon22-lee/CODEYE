package opencode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

const (
	trailing = RecoveredTrailingText
	closers  = RecoveredClosers
)

// Replies that do not parse as written are read again only when they are one
// answer with text after it or a damaged final run of closing brackets.
func TestRecoveredReplies(t *testing.T) {
	fence := "```"
	const head = `{"workspace_proof":"P","result":`
	cases := []struct {
		name, text string
		want       string // the result object; "" means rejected
		codes      []string
		reason     string // when rejected; default model_output_invalid
	}{
		// Measured shapes.
		{"one extra closer", head + `{"items":[{"a":["x"]}]}}}`, `{"items":[{"a":["x"]}]}`, []string{closers}, ""},
		{"two extra closers", head + `{"items":[{"a":["x"]}]}}}}`, `{"items":[{"a":["x"]}]}`, []string{closers}, ""},
		{"one closer missing", head + `{"items":[{"a":["x"]}]}`, `{"items":[{"a":["x"]}]}`, []string{closers}, ""},
		{"two closers missing", head + `{"items":[{"a":["x"]}]`, `{"items":[{"a":["x"]}]}`, []string{closers}, ""},
		{"wrong kind at the end", head + `{"items":[{"a":["x"]}]]`, `{"items":[{"a":["x"]}]}`, []string{closers}, ""},
		// The final run is aligned with the needed closers: here the one
		// closer written is in its place, so two are inserted.
		{"one right closer and two missing", head + `{"items":[{"a":["x"]}}`, `{"items":[{"a":["x"]}]}`, []string{closers}, ""},
		{"pretty printed run", "{\n  \"workspace_proof\": \"P\",\n  \"result\": {\"k\": [1]\n  }\n  }\n}", `{"k":[1]}`, []string{closers}, ""},
		{"prose after bare json", head + `{"k":1}}` + "\n\n검토 한계: 일부 파일을 보지 못했다.", `{"k":1}`, []string{trailing}, ""},
		{"prose of several lines", head + `{"k":1}}` + "\n\n검토 한계:\n- 첫째\n- 둘째 {x}", `{"k":1}`, []string{trailing}, ""},
		{"prose after one fence", fence + "json\n" + head + `{"k":1}}` + "\n" + fence + "\n참고: 설명", `{"k":1}`, []string{trailing}, ""},
		{"prose after an untagged fence", fence + "\n" + head + `{"k":1}}` + "\n" + fence + "\n\n참고", `{"k":1}`, []string{trailing}, ""},
		{"closers inside one fence", fence + "json\n" + head + `{"k":[1]}}}` + "\n" + fence, `{"k":[1]}`, []string{closers}, ""},
		{"wrong closers then prose, bare", head + `{"items":[{"a":["x"]}]]` + "\n\n설명", `{"items":[{"a":["x"]}]}`, []string{trailing, closers}, ""},
		{"wrong closers then prose, fenced", fence + "json\n" + head + `{"k":[1]}}}` + "\n" + fence + "\n설명", `{"k":[1]}`, []string{trailing, closers}, ""},
		{"extra closers on lines then prose", head + `{"k":1}` + "}\n}\n\n설명", `{"k":1}`, []string{trailing, closers}, ""},
		{"closer text inside a string", head + `{"k":"a}]\"{"}}}`, `{"k":"a}]\"{"}`, []string{closers}, ""},

		// The run is measured by alignment: deleted closers (at most two),
		// inserted closers (at most two), three edits together.
		{"two closers too many on the outer object", head + `{"k":1}]}}`, `{"k":1}`, []string{closers}, ""},
		{"three closers too many on the outer object", head + `{"k":1}]}}}`, "", nil, ""},
		{"one closer too many at the front of the run", head + `{"items":[1,2}]}}`, `{"items":[1,2]}`, []string{closers}, ""},
		{"two deleted at the front of the run", head + `{"items":[1,2}]]}}`, `{"items":[1,2]}`, []string{closers}, ""},
		{"three deleted at the front of the run", head + `{"items":[1,2}}]]}}`, "", nil, ""},
		{"one deleted and one inserted", head + `{"k":[1}]}`, `{"k":[1]}`, []string{closers}, ""},
		{"one deleted and two inserted", head + `{"a":{"b":[1]}]`, `{"a":{"b":[1]}}`, []string{closers}, ""},
		{"two inserted around a right closer", head + `{"a":[{"b":1}}`, `{"a":[{"b":1}]}`, []string{closers}, ""},
		{"three inserted, none written", head + `{"a":[{"b":[1]}`, "", nil, ""},
		{"one deleted and three inserted", head + `{"a":{"b":{"c":[1]}]`, "", nil, ""},

		// A stray tail after the answer: a closing fence that was never
		// opened, or one quote.
		{"closing fence, three backticks", head + `{"k":1}]}` + "```", `{"k":1}`, []string{trailing, closers}, ""},
		{"closing fence, one backtick", head + `{"k":1}]}` + "`", `{"k":1}`, []string{trailing, closers}, ""},
		{"closing fence, two backticks", head + `{"k":1}]}` + "``", `{"k":1}`, []string{trailing, closers}, ""},
		{"closing fence on its own line", head + `{"k":1}]}` + "\n```", `{"k":1}`, []string{trailing, closers}, ""},
		{"closing fence, answer complete", head + `{"k":1}}` + "```", `{"k":1}`, []string{trailing}, ""},
		{"closing fence and a summary", head + `{"k":1}]}` + "`\n\n요약: 일부만 보았다.", `{"k":1}`, []string{trailing, closers}, ""},
		{"closing fence and a summary, answer complete", head + `{"k":1}}` + "```\n\n요약", `{"k":1}`, []string{trailing}, ""},
		{"stray quote", head + `{"k":1}]}'`, `{"k":1}`, []string{trailing, closers}, ""},
		{"stray quote, answer complete", head + `{"k":1}}'`, `{"k":1}`, []string{trailing}, ""},

		// Rejected: the stray tail is not a stray tail.
		{"four backticks", head + `{"k":1}]}` + "````", "", nil, ""},
		{"backticks after a blank line", head + `{"k":1}]}` + "\n\n```", "", nil, ""},
		{"closing fence and text on the line", head + `{"k":1}]}` + "``` 요약", "", nil, ""},
		{"closing fence and a second fenced block", head + `{"k":1}]}` + "```\n\n" + fence + "json\n" + head + `{"k":2}}` + "\n" + fence, "", nil, ""},
		{"closing fence and a second block, answer complete", head + `{"k":1}}` + "```\n\n" + fence + "\n{}\n" + fence, "", nil, ""},
		{"closing fence and a second object", head + `{"k":1}]}` + "```\n\n" + head + `{"k":2}}`, "", nil, ""},
		{"closing fence and a bracket in the summary", head + `{"k":1}]}` + "```\n\n요약 [참고]", "", nil, ""},
		{"closing fence and an object on the next line", head + `{"k":1}]}` + "```\n{\"k\":2}", "", nil, ""},
		{"closing fence, then a small object", head + `{"k":1}}` + "```\n\n예: {\"a\":1}", "", nil, ""},
		{"quote and more json", head + `{"k":1}]}'` + `,"x":{"a":1}}`, "", nil, ""},
		{"quote and an object", head + `{"k":1}]}'` + "\n\n" + head + `{"k":2}}`, "", nil, ""},
		{"quote and a summary", head + `{"k":1}]}'` + "\n\n요약", "", nil, ""},
		{"quote after a space", head + `{"k":1}]} '`, "", nil, ""},
		{"two quotes", head + `{"k":1}]}''`, "", nil, ""},
		{"a double quote", head + `{"k":1}]}"`, "", nil, ""},
		{"a second answer after the first", head + `{"k":1}]}` + "\n\n</think>\n\n" + head + `{"k":2}}`, "", nil, ""},
		{"a second answer after a complete first", head + `{"k":1}}` + "\n\n</think>\n\n" + head + `{"k":2}}`, "", nil, ""},
		{"outer closers and an object after", head + `{"k":1}]}}` + "\n\n" + `{"k":2}`, "", nil, ""},
		{"outer closers and an object in the text", head + `{"k":1}]}}` + "\n\n설명 {\"a\":1}", "", nil, ""},
		{"ends in a string, with a closing fence", head + `{"k":"abc` + "```", "", nil, ""},
		{"ends in a string, with a quote", head + `{"k":"abc'`, "", nil, ""},
		{"error in the middle, with a closing fence", head + `{"k":1 "j":2}]}` + "```", "", nil, ""},

		// Rejected: the answer is not one answer.
		{"prose before bare json", "답은 다음과 같다.\n" + head + `{"k":1}}` + "\n\n설명", "", nil, ""},
		{"prose before a fence", "답:\n" + fence + "json\n" + head + `{"k":1}}` + "\n" + fence + "\n설명", "", nil, ""},
		{"two fenced blocks", fence + "json\n" + head + `{"k":1}}` + "\n" + fence + "\n" + fence + "json\n" + head + `{"k":2}}` + "\n" + fence, "", nil, ""},
		{"second fenced block in the text", fence + "json\n" + head + `{"k":1}}` + "\n" + fence + "\n설명\n" + fence + "\n{}\n" + fence, "", nil, ""},
		{"second object on a line", head + `{"k":1}}` + "\n\n" + head + `{"k":2}}`, "", nil, ""},
		{"second object after prose", head + `{"k":1}}` + "\n\n설명 " + head + `{"k":2}}`, "", nil, ""},
		{"a small object in the prose", head + `{"k":1}}` + "\n\n예: {\"a\":1}", "", nil, ""},
		{"second object adjacent", head + `{"k":1}}{"k":2}`, "", nil, ""},
		{"second object after a comma", head + `{"k":1}},"c":2}`, "", nil, ""},
		{"continued on the same line", head + `{"k":1}} "c":2}`, "", nil, ""},
		{"text on the same line", head + `{"k":1}} 설명`, "", nil, ""},
		{"another fence tag with prose after", fence + "text\n" + head + `{"k":1}}` + "\n" + fence + "\n설명", "", nil, ""},
		{"unterminated fence", fence + "json\n" + head + `{"k":1}}` + "\n설명", "", nil, ""},
		{"prose inside the fence", fence + "json\n" + head + `{"k":1}}` + "\n설명\n" + fence, "", nil, ""},
		{"fence line inside bare json", head + "{\"k\":1\n" + fence + "\n}}", "", nil, ""},

		// Rejected: the failure is not in the final run.
		{"error in the middle", head + `{"k":1 "j":2}}`, "", nil, ""},
		{"error in the middle and extra closer", head + `{"k":1 "j":2}}}`, "", nil, ""},
		{"error in the middle and prose", head + `{"k":1 "j":2}}` + "\n\n설명", "", nil, ""},
		{"reply ends in a string", head + `{"k":"abc`, "", nil, ""},
		{"reply ends after a comma", head + `{"k":1,`, "", nil, ""},
		{"closer after a comma", head + `{"k":1,}`, "", nil, ""},
		{"closer after a colon", head + `{"k":}`, "", nil, ""},
		{"closer after an opening bracket", head + `{"k":[}`, "", nil, ""},
		{"reply ends in a value, not a closer", head + `{"items":[{"a":["x"`, "", nil, ""},
		{"reply ends after an opening bracket", head + `{"items":[`, "", nil, ""},
		{"too many closers missing", head + `{"a":{"b":[{"c":1}`, "", nil, ""},
		{"too many extra closers", head + `{"k":1}}}}}`, "", nil, ""},
		{"too many edits together", head + `{"a":{"b":[1]}]]`, "", nil, ""},
		{"three edits together", head + `{"a":{"b":[1]}}]]`, `{"a":{"b":[1]}}`, []string{closers}, ""},
		{"empty fence", fence + "json\n" + fence, "", nil, ""},

		// What follows the recovery is checked as before.
		{"proof mismatch after recovery", `{"workspace_proof":"other","result":{"k":1}}}`, "", nil, reasonProofMismatch},
		{"proof inside result after recovery", head + `{"k":"P"}}}`, "", nil, ""},
		{"result not an object after recovery", head + `"ok"}}`, "", nil, ""},
		{"result array after recovery", head + `[1]}}`, "", nil, ""},
		{"duplicate keys after recovery", head + `{"k":1},"result":{}}}`, "", nil, ""},

		// Replies that parse as written record nothing.
		{"bare json", head + `{"k":1}}`, `{"k":1}`, nil, ""},
		{"one fence", fence + "json\n" + head + `{"k":1}}` + "\n" + fence, `{"k":1}`, nil, ""},
	}
	for _, c := range cases {
		out, recovered, reason := collectAnswer([]byte(c.text), "P")
		wantReason := c.reason
		if c.want == "" && wantReason == "" {
			wantReason = "model_output_invalid"
		}
		if reason != wantReason {
			t.Errorf("%s: reason %q result %s, want reason %q", c.name, reason, out, wantReason)
			continue
		}
		if c.want == "" {
			if out != nil || recovered != nil {
				t.Errorf("%s: rejected but result %s codes %v", c.name, out, recovered)
			}
			continue
		}
		if string(out) != c.want || !reflect.DeepEqual(recovered, c.codes) {
			t.Errorf("%s: result %s codes %v, want %s %v", c.name, out, recovered, c.want, c.codes)
		}
	}
}

// The output limit applies to the original text, and a call the provider cut
// at its output limit never reaches the recovery, whatever its text looks
// like.
func TestRecoveryKeepsTruncationAndSizeLimits(t *testing.T) {
	const damaged = `{"workspace_proof":"proof","result":{"k":[1]}}}`
	if out, _, codes, reason := collect([]byte(events(damaged)), "proof"); reason != "" || string(out) != `{"k":[1]}` || len(codes) != 1 {
		t.Fatalf("recovered %s %v %q", out, codes, reason)
	}
	for _, c := range []struct{ stop, want string }{
		{"length", LimOutputCapReached},
		{"content-filter", "model_output_incomplete"},
	} {
		raw := strings.Replace(events(damaged), `"reason":"stop"`, `"reason":"`+c.stop+`"`, 1)
		if out, _, codes, reason := collect([]byte(raw), "proof"); reason != c.want || out != nil || codes != nil {
			t.Errorf("finish %s: %s %v %q", c.stop, out, codes, reason)
		}
		if out, _, codes, _, reason := collectSteps([]byte(raw), "proof"); reason != c.want || out != nil || codes != nil {
			t.Errorf("finish %s (steps): %s %v %q", c.stop, out, codes, reason)
		}
	}
	over := damaged + "\n\n" + strings.Repeat("설", maxOutput)
	if out, _, codes, reason := collect([]byte(events(over)), "proof"); reason != "model_output_incomplete" || out != nil || codes != nil {
		t.Errorf("over the limit: %s %v %q", out, codes, reason)
	}
	// No finish event at all: the stream was cut.
	if out, _, codes, reason := collect([]byte(strings.Join(strings.SplitAfter(events(damaged), "\n")[:3], "")), "proof"); reason != "model_output_incomplete" || out != nil || codes != nil {
		t.Errorf("no finish: %s %v %q", out, codes, reason)
	}
}

// The exploring reader recovers the same way and reports the codes.
func TestRecoveredExploringReply(t *testing.T) {
	const proof = "proof"
	answer := `{"workspace_proof":"proof","result":{"sum":5}}` + "\n\n설명"
	out, _, codes, turns, reason := collectSteps([]byte(stepEvents(answerStep(answer))), proof)
	if reason != "" || string(out) != `{"sum":5}` || turns != 1 || !reflect.DeepEqual(codes, []string{trailing}) {
		t.Fatalf("%s %v %d %q", out, codes, turns, reason)
	}
}

// The client puts the codes on the reply of an accepted call, and a clean
// call carries none.
func TestReplyNamesWhatWasRecovered(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       []string
	}{
		{"clean", `{"workspace_proof":"PROOF","result":{"sum":5}}`, nil},
		{"fenced", "```json\n" + `{"workspace_proof":"PROOF","result":{"sum":5}}` + "\n```", nil},
		{"trailing text", `{"workspace_proof":"PROOF","result":{"sum":5}}` + "\n\n설명", []string{trailing}},
		{"closers", `{"workspace_proof":"PROOF","result":{"sum":5}}}`, []string{closers}},
	} {
		scratch := t.TempDir()
		cfg := Config{Executable: filepath.Join(scratch, "approved-cli"), Model: "opencode/fixture", Timeout: time.Minute}
		q := Request{Scratch: scratch, SnapshotDigest: strings.Repeat("1", 64), Role: "probe", Instructions: "Return the sum.", Input: json.RawMessage(`{"a":2,"b":3}`)}
		reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful(Version + "\n")
			}
			proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
			return successful(events(strings.ReplaceAll(c.text, "PROOF", strings.TrimSpace(string(proof)))))
		}), q)
		if reply.Reason != "" || string(reply.Output) != `{"sum":5}` || !reflect.DeepEqual(reply.Recovered, c.want) {
			t.Errorf("%s: reason %q output %s recovered %v, want %v", c.name, reply.Reason, reply.Output, reply.Recovered, c.want)
		}
	}
}

// A reply cut anywhere is read only when what is left ends in a closing
// bracket and needs at most the bounded closers; a cut elsewhere (inside a
// string or a number, after a key, a colon or a comma, or deeper than the
// bound) never reads, and nothing panics.
func TestCutRepliesAreNotRead(t *testing.T) {
	const full = "{\n  \"workspace_proof\": \"P\",\n  \"result\": {\"items\": [{\"a\": [\"x\", 1.5, true, null], \"b\": {\"c\": \"d\"}}, {\"a\": []}]}\n}"
	for _, text := range []string{full, "```json\n" + full + "\n```", full + "```", full + "'", strings.Replace(full, "}]}", "]}", 1) + "`"} {
		for n := 0; n < len(text); n++ {
			cut := strings.TrimSpace(text[:n])
			out, codes, reason := collectAnswer([]byte(cut), "P")
			if reason != "" || cut == full {
				continue
			}
			if out == nil || len(codes) == 0 {
				t.Fatalf("cut at %d read without a code: %q", n, cut)
			}
			if body := strings.TrimSpace(strings.TrimRight(cut, "`'")); !strings.HasSuffix(body, "}") && !strings.HasSuffix(body, "]") {
				t.Fatalf("cut at %d read though it does not end in a closing bracket: %q", n, cut)
			}
		}
	}
}

// Text after a bare answer needs a blank line before it, and nothing is
// dropped after a repaired run if the text holds a bracket.
func TestRecoveredTextNeedsSeparationAndNoBrackets(t *testing.T) {
	fence := "```"
	const head = `{"workspace_proof":"P","result":`
	for name, text := range map[string]string{
		"wrong closer then a line of letters":    head + "{\"a\":[1,2}\nb:3}}",
		"one line break only":                    head + "{\"k\":1}}\n설명",
		"repaired run, bracket in the text":      head + "{\"k\":[1]}}}\n\n설명 [참고]",
		"repaired run, brace in the text":        head + "{\"k\":[1]}}}\n\n설명 {x}",
		"missing closer, bracket in the text":    head + "{\"k\":[1]}\n\n설명 ]",
		"repaired run in a fence, bracket after": fence + "json\n" + head + "{\"k\":[1]}}}\n" + fence + "\n설명 }",
	} {
		if out, codes, reason := collectAnswer([]byte(text), "P"); reason != "model_output_invalid" || out != nil || codes != nil {
			t.Errorf("%s: read %s %v %q", name, out, codes, reason)
		}
	}
	// A blank line and plain text, or a bracket in text after a run that was
	// not repaired, still read.
	for name, text := range map[string]string{
		"blank line":                    head + "{\"k\":1}}\n\n설명",
		"blank line with spaces":        head + "{\"k\":1}}\n  \n설명",
		"brace in text, no repair":      head + "{\"k\":1}}\n\n설명 {x}",
		"bracket in text after a fence": fence + "json\n" + head + "{\"k\":1}}\n" + fence + "\n설명 [참고]",
	} {
		if out, codes, reason := collectAnswer([]byte(text), "P"); reason != "" || string(out) != `{"k":1}` || len(codes) != 1 {
			t.Errorf("%s: %s %v %q", name, out, codes, reason)
		}
	}
}

// The check of the dropped text is one pass over it: a cap-sized tail of
// openings that would each start a long scan is rejected (or read) at once.
func TestDroppedTextCheckIsLinear(t *testing.T) {
	const head = `{"workspace_proof":"P","result":{"k":1}}`
	for name, tail := range map[string]string{
		"openings of objects":  strings.Repeat(`{"a":[`, maxOutput/6-100),
		"openings with spaces": "x " + strings.Repeat("{ ", maxOutput/2-100),
		"openings and breaks":  strings.Repeat("{\n\t", maxOutput/3-100),
	} {
		start := time.Now()
		_, _, reason := collectAnswer([]byte(head+"\n\n"+tail), "P")
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: %v for %d bytes", name, took, len(tail))
		}
		if want := map[string]string{"openings of objects": "model_output_invalid", "openings with spaces": "", "openings and breaks": "model_output_invalid"}[name]; reason != want {
			t.Errorf("%s: reason %q, want %q", name, reason, want)
		}
	}
}

// The alignment counts the fewest single-closer deletions and insertions
// that turn the run into the needed closers, checked against a plain
// longest-common-subsequence table over every pair of short runs; beyond the
// bound it says no.
func TestCloserEditsAreTheFewestEdits(t *testing.T) {
	var words []string
	var build func(prefix string, n int)
	build = func(prefix string, n int) {
		words = append(words, prefix)
		if n == 0 {
			return
		}
		build(prefix+"}", n-1)
		build(prefix+"]", n-1)
	}
	build("", 6)
	for _, run := range words {
		for _, need := range words {
			lcs := make([][]int, len(run)+1)
			for i := range lcs {
				lcs[i] = make([]int, len(need)+1)
			}
			for i := 1; i <= len(run); i++ {
				for j := 1; j <= len(need); j++ {
					lcs[i][j] = max(lcs[i-1][j], lcs[i][j-1])
					if run[i-1] == need[j-1] {
						lcs[i][j] = max(lcs[i][j], lcs[i-1][j-1]+1)
					}
				}
			}
			common := lcs[len(run)][len(need)]
			wantDropped, wantAdded := len(run)-common, len(need)-common
			dropped, added, ok := closerEdits([]byte(run), []byte(need))
			if wantDropped+wantAdded > maxClosersEdited {
				if ok {
					t.Fatalf("%q -> %q read with %d dropped, %d added", run, need, dropped, added)
				}
				continue
			}
			if !ok || dropped != wantDropped || added != wantAdded {
				t.Fatalf("%q -> %q: %d dropped, %d added, %v; want %d, %d", run, need, dropped, added, ok, wantDropped, wantAdded)
			}
		}
	}
}

// Deep nesting and long runs are measured in time linear in their size.
func TestCloserEditsAreLinear(t *testing.T) {
	long := strings.Repeat("}]", 500_000)
	for name, c := range map[string][2]string{
		"equal":           {long, long},
		"one inserted":    {long, long + "}"},
		"one deleted":     {long + "]", long},
		"too different":   {long, strings.Repeat("]}", 500_000)},
		"length too far":  {long, long + "}}}}"},
		"differs at both": {"]" + long, long + "}"},
	} {
		start := time.Now()
		closerEdits([]byte(c[0]), []byte(c[1]))
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: %v", name, took)
		}
	}
	// A cap-sized answer nested deeper than the bound is rejected at once.
	deep := `{"workspace_proof":"P","result":` + strings.Repeat(`{"a":`, maxOutput/10) + `1`
	start := time.Now()
	if _, _, reason := collectAnswer([]byte(deep), "P"); reason == "" {
		t.Errorf("deep cut answer read")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("deep cut answer: %v", took)
	}
}

// A closing fence is dropped only when no line of the reply opens a fence;
// the recovery itself refuses such a reply.
func TestStrayFenceNeedsNoOpeningFenceLine(t *testing.T) {
	for name, text := range map[string]string{
		"fence line before the answer closes": "{\n```\n\"workspace_proof\":\"P\",\"result\":{\"k\":1}]}```",
		"fence line inside the body":          "{\"workspace_proof\":\"P\",\n```json\n\"result\":{\"k\":1}}```",
	} {
		if body, codes, ok := recoverAnswer([]byte(text)); ok {
			t.Errorf("%s: read %s %v", name, body, codes)
		}
	}
	if _, codes, ok := recoverAnswer([]byte(`{"workspace_proof":"P","result":{"k":1}}` + "```")); !ok || !reflect.DeepEqual(codes, []string{trailing}) {
		t.Errorf("plain stray fence: %v %v", codes, ok)
	}
}

// One closing bracket of the wrong kind inside the answer (followed by a
// comma) is edited when exactly one of the three single edits there makes
// the answer valid JSON as written; two readings, a second mismatch or a
// bracket that is not inside the body keep the reply rejected.
func TestInnerCloserRecovery(t *testing.T) {
	const head = `{"workspace_proof":"P","result":{"items":[`
	fence := "```"
	cases := []struct {
		name, text, want string
		codes            []string
	}{
		// A list closed by a brace, and the item goes on: replacing reads.
		{"brace for bracket, item goes on", head + `{"a":["x","y"},"b":[]}]}}`, `{"items":[{"a":["x","y"],"b":[]}]}`, []string{RecoveredInnerCloser}},
		// A list left open before its item closes: inserting reads.
		{"list never closed, next item follows", head + `{"a":["x","y"},{"a":["z"]}]}}`, `{"items":[{"a":["x","y"]},{"a":["z"]}]}`, []string{RecoveredInnerCloser}},
		{"bracket for brace inside a fence", fence + "json\n" + head + `{"a":{"b":1],"c":2}]}}` + "\n" + fence, `{"items":[{"a":{"b":1},"c":2}]}`, []string{RecoveredInnerCloser}},
		// A doubled closer is followed by a closer, not a comma.
		{"doubled closer", head + `{"a":[1]]},{"a":[2]}]}}`, "", nil},
		// Two mismatches: one edit does not make it valid.
		{"two mismatched closers", head + `{"a":["x"},"b":["y"},"c":1}]}}`, "", nil},
		// The edited answer would still need its final run repaired: not read.
		{"inner edit plus a damaged final run", head + `{"a":["x"},"b":1}]}}}`, "", nil},
		// The mismatch is the last thing: the final-run recovery's case, not this one.
		{"mismatch with nothing after", head + `{"a":["x"}`, "", nil},
		{"mismatch followed by a key, no comma", head + `{"a":["x"}"b":1}]}}`, "", nil},
		{"text before the answer", "answer:\n" + head + `{"a":["x","y"},"b":[]}]}}`, "", nil},
	}
	for _, c := range cases {
		out, codes, reason := collectAnswer([]byte(c.text), "P")
		if c.want == "" {
			if reason != "model_output_invalid" || out != nil {
				t.Errorf("%s: read %s %v %q", c.name, out, codes, reason)
			}
			continue
		}
		if reason != "" || string(out) != c.want || !reflect.DeepEqual(codes, c.codes) {
			t.Errorf("%s: got %s %v %q, want %s %v", c.name, out, codes, reason, c.want, c.codes)
		}
	}
}

// A reply that holds the same answer more than once, with text between,
// is read once; a copy that differs in anything keeps it rejected.
func TestRepeatedAnswers(t *testing.T) {
	const answer = `{"workspace_proof":"P","result":{"k":[1,"가"]}}`
	const pretty = "{\n  \"result\": {\"k\": [1, \"가\"]},\n  \"workspace_proof\": \"P\"\n}"
	const other = `{"workspace_proof":"P","result":{"k":[2,"가"]}}`
	fence := "```"
	cases := []struct {
		name, text string
		ok         bool
	}{
		{"bare, note, fenced copy, note", answer + "\n\n정정: 다시 낸다.\n\n" + fence + "json\n" + answer + "\n" + fence + "\n\n메모: 범위를 확인했다.", true},
		{"fenced twice", fence + "json\n" + answer + "\n" + fence + "\n" + fence + "\n" + pretty + "\n" + fence, true},
		{"bare copy on its own line", answer + "\n다시:\n" + pretty, true},
		{"three copies", answer + "\n" + fence + "json\n" + answer + "\n" + fence + "\n" + answer, true},
		{"copy differs", answer + "\n\n정정:\n\n" + fence + "json\n" + other + "\n" + fence, false},
		{"one copy equal, one differs", answer + "\n" + answer + "\n" + other, false},
		{"copy under another tag", answer + "\n\n" + fence + "text\n" + answer + "\n" + fence, false},
		{"copy never closed", answer + "\n\n" + fence + "json\n" + answer, false},
		{"text holds an object", answer + "\n\n" + fence + "json\n" + answer + "\n" + fence + "\n참고 {\"k\":1}", false},
		{"text on the answer's line", answer + " 정정\n" + answer, false},
		{"damaged copy", answer + "\n" + fence + "json\n" + answer + "}\n" + fence, false},
	}
	for _, c := range cases {
		out, codes, reason := collectAnswer([]byte(c.text), "P")
		if !c.ok {
			if reason != "model_output_invalid" || out != nil {
				t.Errorf("%s: read %s %v %q", c.name, out, codes, reason)
			}
			continue
		}
		if reason != "" || string(out) != `{"k":[1,"가"]}` || !reflect.DeepEqual(codes, []string{RecoveredRepeatedAnswer}) {
			t.Errorf("%s: got %s %v %q", c.name, out, codes, reason)
		}
	}
}

// Members whose value is null are removed from the result at any depth and
// the call names it; null array elements and the envelope are left alone,
// a result without a null member carries no code, and a top-level member the
// request keeps (Request.KeepNull) is neither removed nor counted.
func TestNullMembersDropped(t *testing.T) {
	cases := []struct {
		name, text string
		keep       []string
		want       string
		codes      []string
	}{
		{"unknown member, null", `{"workspace_proof":"PROOF","result":{"items":[{"a":"x","aNote":null}]}}`, nil, `{"items":[{"a":"x"}]}`, []string{RecoveredNullMembers}},
		{"top and nested", `{"workspace_proof":"PROOF","result":{"n":null,"items":[{"b":{"c":null,"d":1}}]}}`, nil, `{"items":[{"b":{"d":1}}]}`, []string{RecoveredNullMembers}},
		{"null array element kept", `{"workspace_proof":"PROOF","result":{"items":[null,1]}}`, nil, `{"items":[null,1]}`, nil},
		{"the word null in a string", `{"workspace_proof":"PROOF","result":{"s":"null"}}`, nil, `{"s":"null"}`, nil},
		{"after closers recovery", `{"workspace_proof":"PROOF","result":{"a":null,"k":[1]}}}`, nil, `{"k":[1]}`, []string{RecoveredClosers, RecoveredNullMembers}},
		// The investigate contract asks for "contract_probe": null when there is
		// no follow-up: read as written, no code.
		{"null the contract asks for", `{"workspace_proof":"PROOF","result":{"candidates":[],"contract_probe":null}}`, []string{"contract_probe"}, `{"candidates":[],"contract_probe":null}`, nil},
		{"kept member and an unknown null", `{"workspace_proof":"PROOF","result":{"contract_probe":null,"items":[{"a":"x","aNote":null}]}}`, []string{"contract_probe"}, `{"contract_probe":null,"items":[{"a":"x"}]}`, []string{RecoveredNullMembers}},
		// Only the top level is kept: the same name deeper is an unknown null.
		{"kept name nested", `{"workspace_proof":"PROOF","result":{"items":[{"contract_probe":null}]}}`, []string{"contract_probe"}, `{"items":[{}]}`, []string{RecoveredNullMembers}},
		{"kept name not asked for by this request", `{"workspace_proof":"PROOF","result":{"contract_probe":null}}`, nil, `{}`, []string{RecoveredNullMembers}},
	}
	for _, c := range cases {
		scratch := t.TempDir()
		cfg := Config{Executable: filepath.Join(scratch, "approved-cli"), Model: "opencode/fixture", Timeout: time.Minute}
		q := Request{Scratch: scratch, SnapshotDigest: strings.Repeat("1", 64), Role: "probe", Instructions: "Return it.", Input: json.RawMessage(`{"a":1}`), KeepNull: c.keep}
		reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful(Version + "\n")
			}
			proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
			return successful(events(strings.ReplaceAll(c.text, "PROOF", strings.TrimSpace(string(proof)))))
		}), q)
		if reply.Reason != "" || string(reply.Output) != c.want || !reflect.DeepEqual(reply.Recovered, c.codes) {
			t.Errorf("%s: got %s %v %q, want %s %v", c.name, reply.Output, reply.Recovered, reply.Reason, c.want, c.codes)
		}
	}
}

// A reply the client cannot read is named by its shape; a reply that reads
// (as written or recovered) and a call that failed for its stream are not.
func TestUnreadableCauses(t *testing.T) {
	const answer = `{"workspace_proof":"P","result":{"k":[1]}}`
	fence := "```"
	cases := []struct{ name, text, want string }{
		{"empty", "", UnreadableNoObject},
		{"prose only", "검토를 마쳤다. 결과는 없다.", UnreadableNoObject},
		{"text before", "결과:\n" + answer, UnreadableTextBefore},
		{"text before a fence", "결과:\n" + fence + "json\n" + answer + "\n" + fence, UnreadableTextBefore},
		{"cut inside a string", `{"workspace_proof":"P","result":{"k":["abc`, UnreadableCut},
		{"cut after a comma", `{"workspace_proof":"P","result":{"k":[1,`, UnreadableCut},
		{"two values for a key", `{"workspace_proof":"P","result":{"a":"b":"c"}}`, UnreadableSyntax},
		{"two mismatches", `{"workspace_proof":"P","result":{"a":["x"},"b":["y"},"c":1}}`, UnreadableSyntax},
		{"second different answer", answer + "\n\n" + `{"workspace_proof":"P","result":{"k":[2]}}`, UnreadableSecondAnswer},
		{"second answer in a fence", fence + "json\n" + answer + "\n" + fence + "\n" + fence + "json\n" + `{"workspace_proof":"P","result":{}}` + "\n" + fence, UnreadableSecondAnswer},
		{"text on the next line", answer + "\n설명", UnreadableTextAfter},
		{"reads as written", answer, ""},
		{"reads recovered", answer + "}", ""},
	}
	for _, c := range cases {
		if got := unreadableCause([]byte(c.text)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The client names the shape on the reply of a call it rejected for the
// answer text, and only there.
func TestReplyNamesUnreadableShape(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"prose", "결과 없음", UnreadableNoObject},
		{"cut", `{"workspace_proof":"PROOF","result":{"k":[`, UnreadableCut},
		{"envelope missing", `{"k":1}`, ""},
		{"accepted", `{"workspace_proof":"PROOF","result":{"k":1}}`, ""},
	} {
		scratch := t.TempDir()
		cfg := Config{Executable: filepath.Join(scratch, "approved-cli"), Model: "opencode/fixture", Timeout: time.Minute}
		q := Request{Scratch: scratch, SnapshotDigest: strings.Repeat("1", 64), Role: "probe", Instructions: "Return k.", Input: json.RawMessage(`{"a":1}`)}
		reply := cfg.Review(t.Context(), runnerFunc(func(_ context.Context, s executor.Spec) executor.Result {
			if reflect.DeepEqual(s.Args, []string{"--version"}) {
				return successful(Version + "\n")
			}
			proof, _ := os.ReadFile(s.Args[len(s.Args)-1])
			return successful(events(strings.ReplaceAll(c.text, "PROOF", strings.TrimSpace(string(proof)))))
		}), q)
		if reply.Unreadable != c.want {
			t.Errorf("%s: unreadable %q, want %q (reason %q)", c.name, reply.Unreadable, c.want, reply.Reason)
		}
		if c.want != "" && reply.Reason != "model_output_invalid" {
			t.Errorf("%s: reason %q", c.name, reply.Reason)
		}
	}
}
