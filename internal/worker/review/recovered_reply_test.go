package review

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// recoveringCaller answers as the real client does when it read each answer
// after recovering it: the accepted reply names what was recovered.
type recoveringCaller struct {
	noExploration
	inner *scriptedCaller
	codes []string
}

func (c recoveringCaller) Review(ctx context.Context, r executor.Runner, q opencode.Request) opencode.Reply {
	reply := c.inner.Review(ctx, r, q)
	if reply.Reason == "" {
		reply.Recovered = slices.Clone(c.codes)
	}
	return reply
}

// The codes the review records and the client's codes are one vocabulary.
func TestRecoveryCodesAreTheClientsCodes(t *testing.T) {
	if record.OutputTrailingTextDropped != opencode.RecoveredTrailingText || record.OutputClosersRepaired != opencode.RecoveredClosers ||
		record.OutputInnerCloserRepaired != opencode.RecoveredInnerCloser || record.OutputRepeatedAnswer != opencode.RecoveredRepeatedAnswer ||
		record.OutputNullMembersDropped != opencode.RecoveredNullMembers {
		t.Fatal("record and client codes differ")
	}
	for _, code := range []string{opencode.RecoveredTrailingText, opencode.RecoveredClosers, opencode.RecoveredInnerCloser, opencode.RecoveredRepeatedAnswer, opencode.RecoveredNullMembers} {
		if outputCodes[code] != classRecovered || integrityCode(code) || !record.RecoveryCode(code) {
			t.Errorf("%s is not registered as a recovery code", code)
		}
	}
	if record.RecoveryCode("output_not_json") || record.RecoveryCode("evidence_id_dropped") {
		t.Error("a fault was taken for a recovery")
	}
}

// An accepted call whose answer the client recovered is recorded as accepted
// with its code, the record carries the degraded-output limitation, and a
// call read as written records nothing of the kind. No call is rejected or
// retried for it.
func TestRecoveredCallsAreRecordedAndClearCallsAreNot(t *testing.T) {
	for _, c := range []struct {
		name  string
		codes []string
	}{
		{"clean", nil},
		{"trailing text", []string{opencode.RecoveredTrailingText}},
		{"closers", []string{opencode.RecoveredClosers}},
		{"both", []string{opencode.RecoveredTrailingText, opencode.RecoveredClosers}},
		{"inner closer", []string{opencode.RecoveredInnerCloser}},
		{"repeated answer", []string{opencode.RecoveredRepeatedAnswer}},
		{"null members", []string{opencode.RecoveredNullMembers}},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := modulesJob(t, nil)
			inner := &scriptedCaller{script: validScript(t)}
			_, res := runRole(t, j, vetStub{}, recoveringCaller{inner: inner, codes: c.codes}, "1.27.4")
			if r := res["review.environment"]; r.Status != domain.TaskSucceeded || inner.calls("environment") != 1 {
				t.Fatalf("environment %+v calls=%d", r, inner.calls("environment"))
			}
			files, err := filepath.Glob(filepath.Join(j.Scratch, "review.*.json"))
			if err != nil || len(files) == 0 {
				t.Fatalf("records %v %v", files, err)
			}
			want := addLim(nil, c.codes...)
			seen := 0
			for _, f := range files {
				name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "review."), ".json")
				if name == "scope" {
					continue
				}
				rec := readRecord(t, j, name)
				requireRegisteredCodes(t, rec)
				accepted := 0
				for _, call := range rec.Calls {
					if call.Outcome == callRejected {
						t.Errorf("%s: rejected call %+v", name, call)
					}
					if call.Outcome != callAccepted {
						continue
					}
					accepted++
					got := slices.DeleteFunc(slices.Clone(call.OutputErrors), func(code string) bool { return !record.RecoveryCode(code) })
					if !slices.Equal(got, want) && !(len(got) == 0 && len(want) == 0) {
						t.Errorf("%s: accepted call keeps %v, want %v", name, call.OutputErrors, want)
					}
				}
				if accepted > 0 {
					seen++
				}
				if degraded := slices.Contains(rec.Limitations, record.LimOutputDegraded); accepted > 0 && degraded != (len(c.codes) > 0) {
					t.Errorf("%s: degraded limitation %v with codes %v", name, degraded, c.codes)
				}
			}
			if seen == 0 {
				t.Fatal("no accepted call")
			}
		})
	}
}

// A verify answer the client recovered is accepted on its first call, the
// call keeps its code and the record the degraded-output limitation, and the
// report counts the call as recovered and lists its codes; a run whose
// answers were read as written has none of these.
func TestRecoveredVerifyAnswerReachesTheReport(t *testing.T) {
	answer := func(codes []string) func(int, verifyInput, record.Candidate) opencode.Reply {
		return func(_ int, _ verifyInput, c record.Candidate) opencode.Reply {
			reply := citing(c, c.Evidence[0])
			reply.Recovered = codes
			return reply
		}
	}
	run := runShape(t, 0, answer([]string{opencode.RecoveredClosers}))
	if s := run.results["review.verify"]; s.Status != domain.TaskSucceeded || len(run.verify.Calls) != 1 {
		t.Fatalf("verify %+v, calls %+v", s, run.verify.Calls)
	}
	call := run.verify.Calls[0]
	if call.Outcome != record.OutcomeAccepted || !slices.Equal(call.OutputErrors, []string{record.OutputClosersRepaired}) ||
		!slices.Contains(run.verify.Limitations, record.LimOutputDegraded) {
		t.Fatalf("call %+v, limitations %v", call, run.verify.Limitations)
	}
	cr := run.report.CodeReview
	if cr.RecoveredCalls != 1 || cr.AcceptedCalls < 1 || cr.Calls < cr.AcceptedCalls {
		t.Fatalf("calls %d accepted %d recovered %d", cr.Calls, cr.AcceptedCalls, cr.RecoveredCalls)
	}
	listed := 0
	for _, c := range run.report.Coverage.ReviewCalls {
		if len(c.OutputRecovered) > 0 {
			listed++
			if c.Role != record.StageVerify || c.Outcome != record.OutcomeAccepted || !slices.Equal(c.OutputRecovered, []string{record.OutputClosersRepaired}) {
				t.Errorf("listed call %+v", c)
			}
		}
	}
	if listed != 1 || !slices.Contains(run.report.Limitations, record.LimOutputDegraded) {
		t.Fatalf("listed %d, limitations %v", listed, run.report.Limitations)
	}
	if err := report.ValidateBuilt(run.report); err != nil {
		t.Fatal(err)
	}

	clean := runShape(t, 0, answer(nil))
	if c := clean.report.CodeReview; c.RecoveredCalls != 0 || slices.Contains(clean.report.Limitations, record.LimOutputDegraded) {
		t.Fatalf("clean run: recovered %d, limitations %v", c.RecoveredCalls, clean.report.Limitations)
	}
	for _, c := range clean.report.Coverage.ReviewCalls {
		if len(c.OutputRecovered) != 0 {
			t.Fatalf("clean call %+v", c)
		}
	}
	for _, c := range clean.verify.Calls {
		if len(c.OutputErrors) != 0 {
			t.Fatalf("clean call %+v", c)
		}
	}
}

// Every recovery code the client can name reaches the report's call list
// and passes the report's check.
func TestEveryRecoveryCodeReachesTheReport(t *testing.T) {
	for _, code := range []string{opencode.RecoveredInnerCloser, opencode.RecoveredRepeatedAnswer, opencode.RecoveredNullMembers} {
		run := runShape(t, 0, func(_ int, _ verifyInput, c record.Candidate) opencode.Reply {
			reply := citing(c, c.Evidence[0])
			reply.Recovered = []string{code}
			return reply
		})
		if run.report.CodeReview.RecoveredCalls != 1 {
			t.Errorf("%s: recovered calls %d", code, run.report.CodeReview.RecoveredCalls)
		}
		for _, c := range run.report.Coverage.ReviewCalls {
			if len(c.OutputRecovered) > 0 && !slices.Equal(c.OutputRecovered, []string{code}) {
				t.Errorf("%s: listed %v", code, c.OutputRecovered)
			}
		}
		if err := report.ValidateBuilt(run.report); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
}

// A triage answer the client recovered is accepted, keeps its code on the
// call and marks the record degraded.
func TestRecoveredTriageAnswerIsRecorded(t *testing.T) {
	script := triageReviewScript(t)
	script["triage"] = func(n int, q opencode.Request) opencode.Reply {
		answers, order := triageAnswers(t, n, q)
		r := reply(answers, order)
		r.Recovered = []string{opencode.RecoveredTrailingText}
		return r
	}
	rec := triageRecord(t, runTriageReport(t, script, 0, Budget{}))
	if len(rec.Calls) != 1 || rec.Calls[0].Outcome != record.OutcomeAccepted || !slices.Equal(rec.Calls[0].OutputErrors, []string{record.OutputTrailingTextDropped}) ||
		!slices.Contains(rec.Limitations, record.LimOutputDegraded) {
		t.Fatalf("calls %+v, limitations %v", rec.Calls, rec.Limitations)
	}
}
