package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// wideSnapshot is an explore.Source of many files whose paths are near
// the evidence path limit, every line a match: the largest record a call
// can make. Its evidence IDs are the platform's (record.ExcerptID) over
// the snapshot digest and each file's SHA-256, so the record built from
// the server's log passes the same checks a stored record does.
type wideSnapshot struct {
	snapshot string
	paths    []string
	sha      map[string]string
}

func newWideSnapshot(snapshot string) *wideSnapshot {
	w := &wideSnapshot{snapshot: snapshot, sha: map[string]string{}}
	for _, dir := range []string{strings.Repeat("d", 4000), strings.Repeat("&", 600), strings.Repeat("<", 2000)} {
		for i := range 30 {
			p := fmt.Sprintf("%s/f%02d.go", dir, i)
			h := sha256.Sum256([]byte(p))
			w.paths, w.sha[p] = append(w.paths, p), hex.EncodeToString(h[:])
		}
	}
	return w
}

func (w *wideSnapshot) Files() []explore.File {
	var out []explore.File
	for _, p := range sortedKeys(w.sha) {
		out = append(out, explore.File{Path: p, Size: 400})
	}
	return out
}

func (w *wideSnapshot) Lines(p string) ([]string, string, error) {
	if w.sha[p] == "" {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	lines := make([]string, 300)
	for i := range lines {
		lines[i] = "x := Needle // " + strings.Repeat("y", 80)
	}
	return lines, "", nil
}

func (w *wideSnapshot) EvidenceID(p string, start, end int) string {
	return record.ExcerptID(w.snapshot, p, w.sha[p], start, end)
}

// worstArguments are hostile and malformed tool arguments: colon paths,
// control characters, credential-looking and over-long paths, blank,
// quoting and maximal queries, huge, zero and negative line numbers, an
// unknown tool and arguments of the wrong type.
func worstArguments(w *wideSnapshot) []struct {
	tool string
	args any
} {
	type arg = struct {
		tool string
		args any
	}
	out := []arg{}
	for _, a := range hostileToolArguments() {
		out = append(out, arg{a.tool, a.args})
	}
	return append(out,
		arg{"read_source", map[string]any{"path": w.paths[0], "start_line": -5, "end_line": 3}},
		arg{"read_source", map[string]any{"path": w.paths[0], "start_line": 0, "end_line": 0}},
		arg{"read_source", map[string]any{"path": w.paths[0], "start_line": 1 << 40, "end_line": 1 << 41}},
		arg{"read_source", map[string]any{"path": w.paths[0], "start_line": 9, "end_line": 2}},
		arg{"read_source", map[string]any{"path": w.paths[1], "start_line": "1", "end_line": []int{2}}},
		arg{"read_source", map[string]any{"path": "a/b\x00c.go", "start_line": 1, "end_line": 1}},
		arg{"read_source", map[string]any{"path": "AKIAABCDEFGHIJKLMNOP/x.go", "start_line": 1, "end_line": 1}},
		arg{"search_source", map[string]any{"text": ""}},
		arg{"search_source", map[string]any{"text": strings.Repeat("N", record.MaxToolQuery)}},
		arg{"search_source", map[string]any{"text": strings.Repeat("N", record.MaxToolQuery+1)}},
		arg{"search_source", map[string]any{"text": "Needle\nNeedle"}},
		arg{"search_source", map[string]any{"text": "Needle", "path_prefix": "../" + w.paths[0]}},
		arg{"list_files", map[string]any{"path_prefix": strings.Repeat("z", 5000)}},
		arg{"list_files", "not an object"},
		arg{"rm", map[string]any{"path": w.paths[0]}},
	)
}

// The real tool server, driven with hostile arguments and then under the
// largest budget with paths near the length limit and 40 hits per search,
// leaves logs from which the platform builds a record of as many exploring
// calls as a task makes: the record passes its checks and stays within
// record.MaxBytes.
func TestExploredRecordOfTheLargestBudgetIsStored(t *testing.T) {
	j := exploreJob(t)
	runRole(t, j, vetStub{}, &exploringCaller{script: validScript(t)}, "1.30.0")
	base := readRecord(t, j, record.StageInvestigate)
	if !base.Accepted() || len(base.Calls) != 1 {
		t.Fatalf("investigate %s %v", base.Outcome, base.Calls)
	}
	w := newWideSnapshot(j.Snapshot.Digest)
	budget := explore.Budget{ToolCalls: explore.MaxToolCalls - explore.MaxGrace - 1, Bytes: explore.MaxBytes, ReadLines: explore.MaxReadLines,
		ReadBytes: explore.MaxReadBytes, Grace: explore.MaxGrace}
	if field, rule := budget.Validate(); field != "" {
		t.Fatal(field, rule)
	}
	r := base
	r.Calls = nil
	hits, cancelled := 0, 0
	for attempt := 1; attempt <= record.RoleMaxCalls; attempt++ {
		srv, err := explore.Start(w, budget, func(error) { cancelled++ })
		if err != nil {
			t.Fatal(err)
		}
		if attempt == 1 {
			for _, a := range worstArguments(w) {
				callExploreTool(t, srv, "codeye_"+a.tool, a.args)
			}
		}
		for i := range explore.MaxToolCalls {
			switch i % 3 {
			case 0:
				callExploreTool(t, srv, "codeye_search_source", map[string]any{"text": "Needle"})
			case 1:
				callExploreTool(t, srv, "codeye_read_source", map[string]any{"path": w.paths[(i+attempt)%len(w.paths)], "start_line": 1, "end_line": 1})
			default:
				callExploreTool(t, srv, "codeye_read_source", map[string]any{"path": w.paths[(i*7+attempt)%len(w.paths)], "start_line": 2, "end_line": 1000})
			}
		}
		log := srv.Close()
		if !log.Exhausted {
			t.Fatal("the budget was not spent")
		}
		for _, c := range log.Calls {
			if c.Hits > hits {
				hits = c.Hits
			}
		}
		call := base.Calls[0]
		call.Attempt, call.Turns, call.ToolCalls, call.ToolDigest = attempt, 3, log.Calls, explore.Digest(log.Calls)
		if attempt < record.RoleMaxCalls {
			call.Outcome, call.OutputErrors = callRejected, []string{"output_not_json"}
		}
		r.Calls = append(r.Calls, call)
		for _, s := range log.Served {
			kind := record.SourceKind(s.Path)
			if kind == "" {
				kind = "document"
			}
			r.Evidence = withCited(r.Evidence, []record.Excerpt{{ID: s.EvidenceID, Path: s.Path, SHA256: w.sha[s.Path], Start: s.Start, End: s.End,
				Kind: kind, Origin: record.OriginExplored}})
		}
	}
	if hits != record.MaxSearchHits || cancelled == 0 {
		t.Fatalf("largest search %d hits, cancelled %d", hits, cancelled)
	}
	e := expectRecord(j, record.StageInvestigate)
	known := e.Lookup
	e.Lookup = func(p string) (string, bool) {
		if sha, ok := w.sha[p]; ok {
			return sha, true
		}
		return known(p)
	}
	b, err := record.Marshal(r, e)
	if err != nil {
		raw, _ := json.Marshal(r)
		t.Fatalf("%v (%d bytes)", err, len(raw))
	}
	if len(b) > record.MaxBytes {
		t.Fatalf("record %d bytes of %d", len(b), record.MaxBytes)
	}
	t.Logf("record %d bytes of %d with %d explored lines", len(b), record.MaxBytes, record.ExploredLines(r))
}
