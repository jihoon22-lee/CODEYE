package stages

import (
	"fmt"
	"maps"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

// basicChecks only includes work scheduled for this run. A name can
// represent several modules. One successful module cannot cover the rest.
type basicChecks struct {
	observed bool
	gaps     []string
}

func (b *basicChecks) analyzer(name string, total, ran, parsed int) {
	b.observed = b.observed || ran > 0
	if parsed < total {
		b.gaps = append(b.gaps, fmt.Sprintf("%s (대상 %d개 중 실행 %d개, 결과 확인 %d개)", name, total, ran, parsed))
	}
}

func (b *basicChecks) suite(t work, c *resultdoc.Counts, runner, phaseErrors string) guide.Entry {
	e := guide.Entry{"name": t.spec.Key, "result": "ran"}
	// A failed assertion is a result. A non-zero exit alone may mean
	// collection failed before a single case ran.
	if c == nil || c.Passed+c.Failed == 0 {
		e["result"] = "failed"
		if t.result.Status == domain.TaskUnsupported || t.result.Status == domain.TaskSkippedPolicy {
			e["result"] = "missing"
		}
		e["note"] = "기존 시험의 실행 결과 미확인"
		if c != nil && c.Skipped > 0 {
			if t.result.Reason == resultdoc.ReasonSuiteFailed {
				e["note"] = fmt.Sprintf("기존 시험 %s 건너뜀 %d. %s", runner, c.Skipped, testOutcome(t))
			} else {
				e["note"] = fmt.Sprintf("기존 시험 %s %d개를 모두 건너뛰었다", runner, c.Skipped)
			}
		} else if t.result.Status != domain.TaskSucceeded {
			e["note"] = fmt.Sprintf("%s. %s", e["note"], testOutcome(t))
		}
		b.gaps = append(b.gaps, t.spec.Key+" (시험 실행 결과 미확인)")
		return e
	}
	b.observed = true
	e["note"] = fmt.Sprintf("기존 시험 %s 통과 %d, 실패 %d, 건너뜀 %d", runner, c.Passed, c.Failed, c.Skipped)
	if t.result.Reason == resultdoc.ReasonSuiteFailed {
		gap := testOutcome(t)
		e["note"] = fmt.Sprintf("%s. %s", e["note"], gap)
		b.gaps = append(b.gaps, fmt.Sprintf("%s (%s)", t.spec.Key, gap))
	} else if phaseErrors != "" {
		e["note"] = fmt.Sprintf("%s. %s", e["note"], phaseErrors)
		if c.Skipped > 0 {
			phaseErrors += fmt.Sprintf(", 시험 %d개 건너뜀", c.Skipped)
		}
		b.gaps = append(b.gaps, fmt.Sprintf("%s (%s)", t.spec.Key, phaseErrors))
	} else if t.result.Status == domain.TaskFailed && c.Failed == 0 {
		b.gaps = append(b.gaps, t.spec.Key+" (일부 시험 결과만 확인)")
	} else if c.Skipped > 0 {
		b.gaps = append(b.gaps, fmt.Sprintf("%s (시험 %d개 건너뜀)", t.spec.Key, c.Skipped))
	}
	return e
}

// Trust the worker for the automated checks. Preserve a separate run
// cited by the reviewer, including its command references.
func (b *basicChecks) record(book *guide.Book, reported, automatic []guide.Entry, ev *evidence) {
	finished := map[string]bool{}
	for _, c := range ev.commands() {
		if c.Stage == string(domain.StageStaticAnalysis) && c.Finished() {
			finished[c.ID] = true
		}
	}
	separate := map[string]bool{}
	for _, e := range reported {
		for _, id := range e.Strs("evidence") {
			if finished[id] {
				separate[e.Str("name")] = true
				b.observed = b.observed || e.Str("result") == "ran"
				break
			}
		}
	}
	for _, e := range automatic {
		if name := e.Str("name"); separate[name] {
			e = maps.Clone(e)
			e["name"] = uniqueRecordID(separate, name+" (자동 검사)")
		}
		if err := book.Put("tools", e); err != nil {
			b.gaps = append(b.gaps, e.Str("name")+" (자동 검사 기록 누락)")
		}
	}
}

func (b *basicChecks) settle(out *outcome) {
	if len(b.gaps) == 0 || out.Status != guide.StatusDone && out.Status != guide.StatusPartial {
		return
	}
	status := guide.StatusPartial
	if !b.observed {
		status = guide.StatusNotDone
	}
	if out.Status == status {
		return
	}
	reason := "기본 검사에서 확인하지 못한 범위가 있다. " + strings.Join(b.gaps[:min(5, len(b.gaps))], ", ")
	if n := len(b.gaps) - 5; n > 0 {
		reason += fmt.Sprintf(" 외 %d건", n)
	}
	out.Changes = append(out.Changes, reason)
	out.Status, out.Why = status, guide.WhyIncomplete
	out.Reason = strings.TrimSpace(out.Reason + " " + reason)
	if out.Unblock == "" {
		out.Unblock = "빠진 도구의 설정과 시험 실행 조건을 확인하고 해당 범위를 다시 검사한다"
	}
}
