package explore

import (
	"strings"
	"testing"
)

// A search or listing cut because the model call ended says so, not that
// the budget ran out; the record still marks it cut.
func TestResultCutByTheEndOfTheCall(t *testing.T) {
	s, err := Start(source(), Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.stop()
	var c Call
	text, code, err := s.search(&c, "Needle", "", filter{}, 1<<16, 1<<16)
	if err != nil || code != "" || !c.Truncated || strings.Contains(text, "budget") || !strings.Contains(text, "(search cut: the request has ended)") {
		t.Fatalf("search %q %q %v %+v", text, code, err, c)
	}
	c = Call{}
	text, code, err = s.list(&c, "", filter{}, 1<<16)
	if err != nil || code != "" || !c.Truncated || strings.Contains(text, "budget") || !strings.Contains(text, "(list cut: the request has ended)") {
		t.Fatalf("list %q %q %v %+v", text, code, err, c)
	}
}
