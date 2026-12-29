package stages

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

type assignments struct {
	mu      sync.Mutex
	work    []nodeproto.AgentWork
	ended   map[string]string
	decline string
}

func (r *rig) peer() *assignments {
	rev := r.h.Revision()
	r.job.Revision = &rev
	a := &assignments{ended: map[string]string{}}
	r.job.TakeWork = func(ctx context.Context, w nodeproto.AgentWork) (analysis.FinishWork, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a.work = append(a.work, w)
		return func(outcome, digest string) error {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.ended[w.Key] != "" || outcome == nodeproto.WorkSucceeded && len(digest) != 64 {
				r.t.Errorf("duplicate or incomplete delivery of %s", w.Key)
			}
			a.ended[w.Key] = outcome
			if w.Role == a.decline {
				return domain.ErrStaleAttempt
			}
			return nil
		}, nil
	}
	return a
}

func TestIndependentDocumentReadersKeepConditionsAndOrigins(t *testing.T) {
	for _, decline := range []string{"", "clauses", "journey"} {
		t.Run("receipt_"+decline, func(t *testing.T) {
			barrier := make(chan struct{})
			var once sync.Once
			waiting := make(chan struct{}, 2)
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				if c.stage != "documents" {
					return analyse(c)
				}
				clause := strings.Contains(c.texts[0], "원문과 조항")
				if clause == strings.Contains(c.texts[0], "사용자가 겪는 과정") {
					t.Error("assignments mixed")
				}
				if !strings.Contains(c.texts[0], "제품의 약속과 자료 설명") {
					t.Error("missing distinction between project behavior and review scope")
				}
				waiting <- struct{}{}
				if len(waiting) == 2 {
					once.Do(func() { close(barrier) })
				}
				select {
				case <-barrier:
				case <-time.After(5 * time.Second):
					t.Error("other session did not open")
				}
				promise := func(text, line, quote string) object {
					return object{"list": "promises", "entry": object{"id": "save", "location": "README.md:" + line, "kind": "feature", "text": text}, "quote": quote}
				}
				shared := "다시 열어도 값이 남는다"
				p := promise(shared, "1", shared)
				if _, refused := c.try("record", p); !refused {
					t.Error("citation before read")
				}
				c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 4})
				note := "이번 검토에서는 인쇄 화면을 다루지 않는다"
				if clause {
					note = "저장 조건"
				}
				c.record("files", object{"path": "README.md", "result": "read", "note": note})
				if _, refused := c.try("record", promise(shared, "2", shared)); !refused {
					t.Error("quote from different line")
				}
				if _, refused := c.try("record", promise(shared, "1", "자료에 없는 약속")); !refused {
					t.Error("invented quotation")
				}
				if strings.Contains(c.use("records", object{"list": "promises"}), "README.md") {
					t.Error("other reader visible")
				}
				c.use("record", p)
				single := "저장에 성공하면 새 값이 남는다"
				line := "2"
				if !clause {
					single = "저장에 실패하면 이전 값이 남는다"
					line = "3"
				}
				item := promise(single, line, single)
				item["entry"].(object)["id"] = "separate"
				c.use("record", item)
				return c.finish("done", "", "")
			})
			r.project(map[string]string{"README.md": "다시 열어도 값이 남는다\n저장에 성공하면 새 값이 남는다\n저장에 실패하면 이전 값이 남는다\n이번 검토에서는 인쇄 화면을 다루지 않는다\n", "app/main.py": "1\n2\n3\n"})
			jobs := r.peer()
			jobs.decline = decline
			r.run(stageTask("environment"))
			r.run(stageTask("documents"))
			doc, part := r.docs["documents"], r.parts["documents"]
			if len(jobs.ended) != 3 || len(jobs.work) != 3 {
				t.Fatal(jobs)
			}
			for _, task := range jobs.work[1:] {
				if task.Resource != "read" || len(task.Predecessors) != 1 || task.Predecessors[0] != jobs.work[0].Key {
					t.Errorf("work %+v", task)
				}
			}
			expect, refs, status := 3, 4, "done"
			if decline != "" {
				expect, refs, status = 2, 2, "partial"
			}
			if len(part.Lists["promises"]) != expect || part.Status != status || len(doc.Requirements) != refs || doc.Revision == nil {
				t.Fatalf("status %s (%s), promises %+v refs %+v", part.Status, part.Reason, part.Lists["promises"], doc.Requirements)
			}
			if files := part.Lists["files"]; len(files) != 1 || strings.Contains(guide.Entry(files[0]).Str("note"), "인쇄") != (decline != "journey") ||
				strings.Contains(guide.Entry(files[0]).Str("note"), "저장 조건") != (decline != "clauses") {
				t.Errorf("lost a reading boundary or kept an unacknowledged note: %v", files)
			}
			if decline == "" {
				if doc.Conversations[0].Role != "clauses" || doc.Conversations[1].Role != "journey" || part.Lists["promises"][2]["id"] != "separate-2" {
					t.Error("completion order affected the record")
				}
				doc.Requirements[0].ID = "missing"
				if _, err := stagedoc.Encode(doc); err == nil {
					t.Error("broken requirement reference")
				}
			}
			for _, source := range doc.Requirements {
				if source.Role == decline {
					t.Error("unacknowledged work retained")
				}
			}
		})
	}
}

func TestDocumentCoverageKeepsScopeAndSkippedReasons(t *testing.T) {
	read := guide.Entry{"result": "read", "note": "실행 범위"}
	skip := guide.Entry{"result": "skipped", "note": "번역본"}
	for _, order := range [][2]guide.Entry{{read, skip}, {skip, read}} {
		entry := combineReadingNotes(order[0], order[1])
		if entry.Str("result") != "read" || entry.Str("note") != "실행 범위\n다른 담당자가 건너뛴 이유 · 번역본" {
			t.Error(entry)
		}
	}
	if got := combineReadingNotes(read, guide.Entry{"result": "read", "note": "실행  범위"}); got.Str("note") != "실행 범위" {
		t.Error(got)
	}
	other := guide.Entry{"result": "skipped", "note": "지난 버전"}
	if got := combineReadingNotes(skip, other); got.Str("result") != "skipped" || got.Str("note") != "번역본\n지난 버전" {
		t.Error(got)
	}
	if read.Str("note") != "실행 범위" || skip.Str("note") != "번역본" || skip.Str("result") != "skipped" {
		t.Error("mutated independent submission")
	}
}

func TestSamePassageDoesNotEraseDistinctConditions(t *testing.T) {
	s := stagedoc.RequirementSource{Location: "guide.md:22", QuoteSHA256: domain.Digest([]byte("line"))}
	for _, pair := range [][2]string{{"입력을 저장한다.", "입력을 저장합니다"}, {"기한까지 둔다", "기한까지 둡니다."}, {"잔액이 남는다.", "잔액이 남습니다."}, {"고정값이다", "고정값입니다"}, {"지울 수 없다", "지울 수 없습니다"}} {
		if claimInPassage(pair[0], s) != claimInPassage(pair[1], s) {
			t.Error(pair)
		}
	}
	a := claimInPassage("5일 뒤 값을 저장한다", s)
	for _, text := range []string{"5일 뒤 값을 지운다", "5일 뒤 값을 저장하지 않는다", "4일 뒤 값을 저장한다", "5일 전 값을 저장한다"} {
		if a == claimInPassage(text, s) {
			t.Error(text)
		}
	}
	s.QuoteSHA256 = domain.Digest([]byte("different"))
	if a == claimInPassage("5일 뒤 값을 저장합니다", s) {
		t.Error("distinct evidence joined by a loose reading")
	}
}

func TestQueuedJobNeedsItsExactGuide(t *testing.T) {
	r := newRig(t, testBase(), Limits{}, analyse)
	r.peer()
	r.job.Revision.GuideSHA256 = domain.Digest([]byte("another guide"))
	if _, err := r.h.Plan(t.Context(), r.job); !errors.Is(err, domain.ErrConflict) {
		t.Fatal(err)
	}
}
