package explore

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingSource has n files of the given size, the match only in the
// last one; it counts the files read and can hold a read until released.
type countingSource struct {
	n     int
	size  int64
	reads atomic.Int32
	hold  chan struct{} // nil: reads do not wait
	held  chan struct{} // receives once a read waits
}

func (c *countingSource) Files() []File {
	out := make([]File, c.n)
	for i := range out {
		out[i] = File{Path: fmt.Sprintf("f/%03d.go", i), Size: c.size}
	}
	return out
}

func (c *countingSource) Lines(p string) ([]string, string, error) {
	c.reads.Add(1)
	if c.hold != nil {
		select {
		case c.held <- struct{}{}:
		default:
		}
		<-c.hold
	}
	if p == fmt.Sprintf("f/%03d.go", c.n-1) {
		return []string{"Needle"}, "", nil
	}
	return []string{"nothing here"}, "", nil
}

func (c *countingSource) EvidenceID(p string, start, end int) string {
	return fmt.Sprintf("ev_%s_%d_%d", strings.ReplaceAll(p, "/", "_"), start, end)
}

// A search reads at most MaxSearchFiles files and MaxSearchBytes bytes (the
// bounds of the lead follow-up's scan); a search stopped there says so and
// its record marks it, also when it found nothing.
func TestSearchScanBound(t *testing.T) {
	for _, c := range []*countingSource{{n: 200, size: 10}, {n: 40, size: 1 << 20}} {
		s, _ := Start(c, Budget{}, nil)
		text, _ := callTool(t, s, "codeye_search_source", map[string]any{"text": "Needle"})
		log := s.Close()
		files := min(MaxSearchFiles, int(MaxSearchBytes/c.size))
		if int(c.reads.Load()) != files || !strings.Contains(text, fmt.Sprintf("searched the first %d files", files)) ||
			strings.Contains(text, "no matching lines") || !log.Calls[0].ScanLimited || log.Calls[0].Truncated || log.Calls[0].Bytes != len(text) {
			t.Fatalf("%d files of %d bytes: %d read, %q, %+v", c.n, c.size, c.reads.Load(), text, log.Calls[0])
		}
		recordable(t, log)
	}
}

// The server's lock is not held while a tool reads: the tool list answers
// while a read waits, and Close stops a search between files.
func TestReadsDoNotHoldTheLock(t *testing.T) {
	c := &countingSource{n: 50, size: 10, hold: make(chan struct{}), held: make(chan struct{}, 1)}
	s, _ := Start(c, Budget{}, nil)
	var wg sync.WaitGroup
	wg.Go(func() {
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"codeye_search_source","arguments":{"text":"Needle"}}}`
		req, _ := http.NewRequest(http.MethodPost, s.Endpoint().URL, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+s.token)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	})
	<-c.held
	listed := make(chan struct{})
	go func() {
		rpc(t, s, s.token, "tools/list", nil)
		close(listed)
	}()
	select {
	case <-listed:
	case <-time.After(5 * time.Second):
		t.Fatal("the tool list waited for a read")
	}
	closed := make(chan Log)
	go func() { closed <- s.Close() }()
	time.Sleep(50 * time.Millisecond)
	close(c.hold)
	log := <-closed
	wg.Wait()
	if n := c.reads.Load(); n > 2 {
		t.Fatalf("the search went on after Close: %d files read", n)
	}
	if !log.Listed {
		t.Fatalf("log %+v", log)
	}
}

// A request that arrives once the call has ended is refused: it does not
// end the call again, is not recorded and gets no budget message. Close
// may be called again and returns the same log.
func TestCallAfterCloseIsRefused(t *testing.T) {
	cancelled := 0
	s, _ := Start(source(), Budget{}, func(error) { cancelled++ })
	callTool(t, s, "codeye_read_source", map[string]any{"path": "app/a.go", "start_line": 1, "end_line": 1})
	log := s.Close()
	res := s.call("codeye_read_source", []byte(`{"path":"app/a.go","start_line":1,"end_line":1}`))
	if !res.IsError || res.Content[0].Text == BudgetMessage || !strings.HasPrefix(res.Content[0].Text, "refused: ") {
		t.Fatalf("after close: %+v", res)
	}
	again := s.Close()
	if cancelled != 0 || again.Cancelled || len(again.Calls) != 1 || len(log.Calls) != 1 {
		t.Fatalf("cancelled %d, log %+v", cancelled, again)
	}
}
