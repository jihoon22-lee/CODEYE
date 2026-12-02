package explore

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// A budget the call record cannot hold is refused at validation, naming
// the record's limit.
func TestBudgetLargerThanTheRecordIsRefused(t *testing.T) {
	field, rule := Budget{ToolCalls: MaxToolCalls}.Validate()
	if field != "tool_calls" || !strings.Contains(rule, fmt.Sprint(record.MaxToolCalls)) {
		t.Fatalf("%q %q", field, rule)
	}
	if f, _ := (Budget{ToolCalls: MaxToolCalls - MaxGrace - 1, Grace: MaxGrace}).Validate(); f != "" {
		t.Fatal(f)
	}
	if f, _ := (Budget{ToolCalls: MaxToolCalls - MaxGrace, Grace: MaxGrace}).Validate(); f == "" {
		t.Fatal("accepted a budget one call over the record")
	}
}

// Exactly the budget's calls are counted (a refused call within the budget
// counts), every call is recorded, and the model call ends after the grace.
func TestExactlyNServedThenGraceThenCancel(t *testing.T) {
	cancelled := 0
	s, _ := Start(source(), Budget{ToolCalls: 5, Grace: 2}, func(error) { cancelled++ })
	defer s.Close()
	served := 0
	for i := range 12 {
		args := map[string]any{"path": "app/a.go", "start_line": 1, "end_line": 1}
		if i == 1 {
			args["path"] = "secret/key.go"
		}
		text, isErr := callTool(t, s, "codeye_read_source", args)
		if !isErr {
			served++
		}
		if i >= 5 && text != BudgetMessage {
			t.Fatalf("call %d after the budget: %q", i, text)
		}
		if want := min(1, max(0, i-6)); cancelled != want {
			t.Fatalf("call %d: cancelled %d, want %d", i, cancelled, want)
		}
	}
	log := s.Close()
	if served != 4 || cancelled != 1 || !log.Cancelled || len(log.Calls) != 12 || len(log.Served) != 4 {
		t.Fatalf("served %d cancelled %d log %d calls %d served", served, cancelled, len(log.Calls), len(log.Served))
	}
	for i, c := range log.Calls[5:] {
		if c.Refusal != RefuseBudget {
			t.Fatalf("call %d: %+v", i+5, c)
		}
	}
}

// Parallel tool calls cannot pass the call or the byte budget: the totals
// are exact and nothing is served unrecorded.
func TestParallelCallsKeepTheCaps(t *testing.T) {
	for _, b := range []Budget{{ToolCalls: 7, Grace: 3}, {Bytes: 2048, Grace: 3}} {
		cancelled := 0
		var mu sync.Mutex
		s, _ := Start(source(), b, func(error) { mu.Lock(); cancelled++; mu.Unlock() })
		var wg sync.WaitGroup
		for i := range 40 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				callTool(t, s, "codeye_read_source", map[string]any{"path": "app/b.go", "start_line": 1 + i, "end_line": 30 + i})
			}()
		}
		wg.Wait()
		log := s.Close()
		r := b.Resolved()
		served, bytes := 0, 0
		for _, c := range log.Calls {
			if c.Refusal == "" {
				served++
				bytes += c.Bytes
			}
		}
		if served > r.ToolCalls || bytes > r.Bytes || len(log.Served) != served || len(log.Calls) != 40 || cancelled != 1 {
			t.Fatalf("%+v: served %d bytes %d calls %d cancelled %d", b, served, bytes, len(log.Calls), cancelled)
		}
		if b.ToolCalls == 7 && served != 7 {
			t.Fatalf("served %d of a budget of 7", served)
		}
	}
}

// Past the record's capacity a call is neither served nor recorded, and it
// ends the model call.
func TestCallPastTheRecordEndsTheCall(t *testing.T) {
	cancelled := 0
	s, _ := Start(source(), Budget{}, func(error) { cancelled++ })
	s.budget.ToolCalls, s.budget.Grace = record.MaxToolCalls+10, 0 // past Validate on purpose
	for range record.MaxToolCalls + 3 {
		callTool(t, s, "codeye_read_source", map[string]any{"path": "app/a.go", "start_line": 1, "end_line": 1})
	}
	log := s.Close()
	if len(log.Calls) != record.MaxToolCalls || len(log.Served) != record.MaxToolCalls || cancelled != 1 {
		t.Fatalf("calls %d served %d cancelled %d", len(log.Calls), len(log.Served), cancelled)
	}
}

// A read cut by the remaining byte budget serves its first lines and is
// recorded as cut.
func TestCutReadIsRecorded(t *testing.T) {
	s, _ := Start(source(), Budget{Bytes: 1024}, nil)
	text, _ := callTool(t, s, "codeye_read_source", map[string]any{"path": "app/b.go", "start_line": 1, "end_line": 100})
	log := s.Close()
	c := log.Calls[0]
	if !c.Truncated || c.EndLine >= 100 || c.Bytes > 1024 || !strings.Contains(text, fmt.Sprintf("lines: 1-%d of 300", c.EndLine)) {
		t.Fatalf("%+v", c)
	}
}
