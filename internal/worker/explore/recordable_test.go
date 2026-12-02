package explore

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// hostileSource is source() with a manifest path that looks like a
// credential.
func hostileSource() fakeSource {
	f := source()
	f.files["app/sk-abcdefghijklmnopqrstuvwxyz0123.go"] = "package app\n"
	return f
}

// hostileArguments are tool arguments a model may send that a record
// cannot hold as they are: a search hit copied as a path, control
// characters, a path that looks like a credential, blank and maximal
// queries, characters JSON escapes longer, huge values.
func hostileArguments() []struct {
	tool string
	args map[string]any
} {
	quote := strings.Repeat(`"`, 150)
	return []struct {
		tool string
		args map[string]any
	}{
		{ToolRead, map[string]any{"path": "app/a.go:2", "start_line": 1, "end_line": 2}},
		{ToolRead, map[string]any{"path": "app/a\x01.go", "start_line": 1, "end_line": 2}},
		{ToolRead, map[string]any{"path": "app/a.go\u007f", "start_line": 1, "end_line": 2}},
		{ToolRead, map[string]any{"path": "app/sk-abcdefghijklmnopqrstuvwxyz0123.go", "start_line": 1, "end_line": 1}},
		{ToolRead, map[string]any{"path": "/etc/passwd", "start_line": 1, "end_line": 1}},
		{ToolRead, map[string]any{"path": "app/../a.go", "start_line": 1, "end_line": 1}},
		{ToolRead, map[string]any{"path": strings.Repeat("a/", 3000) + "x.go", "start_line": 1, "end_line": 1}},
		{ToolRead, map[string]any{"path": "app/a.go", "start_line": -3, "end_line": 1 << 40}},
		{ToolSearch, map[string]any{"text": "   "}},
		{ToolSearch, map[string]any{"text": "\t"}},
		{ToolSearch, map[string]any{"text": quote}},
		{ToolSearch, map[string]any{"text": strings.Repeat("\x01", 100)}},
		{ToolSearch, map[string]any{"text": strings.Repeat("n", 201)}},
		{ToolSearch, map[string]any{"text": "sk-abcdefghijklmnopqrstuvwxyz0123"}},
		{ToolSearch, map[string]any{"text": "Needle", "path_prefix": "app:x"}},
		{ToolSearch, map[string]any{"text": "Needle", "path_prefix": "app/\x02"}},
		{ToolSearch, map[string]any{"text": "Needle", "path_prefix": "sk-abcdefghijklmnopqrstuvwxyz0123"}},
		{ToolList, map[string]any{"path_prefix": "app:x"}},
		{ToolList, map[string]any{"path_prefix": strings.Repeat("b", 5000)}},
		{"bash", map[string]any{"command": "cat /etc/passwd"}},
	}
}

// recordable fails t when the server's log would not pass the record's own
// checks: every value the server keeps must be one a record may hold.
func recordable(t *testing.T, log Log) {
	t.Helper()
	served := map[string]record.Excerpt{}
	for _, r := range log.Served {
		served[r.EvidenceID] = record.Excerpt{ID: r.EvidenceID, Path: r.Path, Start: r.Start, End: r.End}
	}
	if err := record.CheckToolCalls(log.Calls, served); err != nil {
		for _, c := range log.Calls {
			t.Logf("%+v", c)
		}
		t.Fatalf("the log fails the record's checks: %v", err)
	}
}

// Hostile and malformed arguments are refused, and the log keeps only what
// a record may hold: the offending value is left out and its length kept.
func TestHostileArgumentsLeaveARecordableLog(t *testing.T) {
	srv, err := Start(hostileSource(), Budget{ToolCalls: 60}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := hostileArguments()
	for _, c := range cases {
		text, isErr := callTool(t, srv, "codeye_"+c.tool, c.args)
		if !isErr || strings.Contains(text, "Needle") {
			t.Errorf("%s %v served %q", c.tool, c.args, text)
		}
	}
	log := srv.Close()
	if len(log.Calls) != len(cases) {
		t.Fatalf("%d calls logged for %d", len(log.Calls), len(cases))
	}
	for _, c := range log.Calls {
		if c.Refusal == "" || strings.Contains(c.Path, ":") || strings.Contains(c.Path, "sk-") {
			t.Errorf("logged %+v", c)
		}
	}
	recordable(t, log)
}

// FuzzServerArguments: whatever a read or search is asked, the log passes
// the record's checks. The seeds run as a test.
func FuzzServerArguments(f *testing.F) {
	for _, c := range hostileArguments() {
		p, _ := c.args["path"].(string)
		q, _ := c.args["text"].(string)
		f.Add(p, q, 1, 3)
	}
	f.Add("app/b.go", "Needle", 1, 300)
	f.Fuzz(func(t *testing.T, path, query string, start, end int) {
		srv, err := Start(hostileSource(), Budget{}, nil)
		if err != nil {
			// A long fuzz run can use up the loopback ports.
			t.Skip(err)
		}
		callTool(t, srv, "codeye_"+ToolRead, map[string]any{"path": path, "start_line": start, "end_line": end})
		callTool(t, srv, "codeye_"+ToolSearch, map[string]any{"text": query, "path_prefix": path})
		callTool(t, srv, "codeye_"+ToolList, map[string]any{"path_prefix": path})
		recordable(t, srv.Close())
	})
}
