package record

import (
	"encoding/json"
	"strings"
	"testing"
)

func exploringRecord() (Record, map[string]Excerpt) {
	served := Excerpt{ID: "ev_0123456789abcdef01234567", Path: "svc/charge.go", Start: 3, End: 9, Kind: "code", Origin: OriginExplored}
	calls := []ToolCall{
		{Tool: ToolList, Bytes: 40},
		{Tool: ToolRead, Path: served.Path, StartLine: 3, EndLine: 9, EvidenceID: served.ID, Bytes: 120},
		{Tool: ToolSearch, Path: "svc", Query: "Charge", Hits: 2, HitPaths: []string{"svc/a.go", "svc/charge.go"}, Bytes: 90},
		{Tool: ToolRead, Path: "svc/creds.go", StartLine: 1, EndLine: 4, Refusal: ToolWithheld},
		{Tool: ToolUnknown, Refusal: ToolInvalid},
	}
	r := Record{Stage: StageInvestigate, Evidence: []Excerpt{served},
		Calls: []Call{{Role: StageInvestigate, Turns: 4, ToolCalls: calls, ToolDigest: ToolDigest(calls)}}}
	return r, map[string]Excerpt{served.ID: served}
}

// An exploring call keeps every tool call, chained into one digest; a read
// names an excerpt of exactly its range, a refused call served nothing, and
// only the investigate and verify stages explore. TC-384
func TestExplorationFieldsOfACall(t *testing.T) {
	r, catalog := exploringRecord()
	if err := checkExploration(r, catalog); err != nil {
		t.Fatal(err)
	}
	if ExploredLines(r) != 7 {
		t.Fatalf("explored lines %d", ExploredLines(r))
	}
	for name, edit := range map[string]func(r *Record){
		"reordered calls":        func(r *Record) { c := r.Calls[0].ToolCalls; c[0], c[1] = c[1], c[0] },
		"digest of other calls":  func(r *Record) { r.Calls[0].ToolDigest = ToolDigest(r.Calls[0].ToolCalls[:1]) },
		"read wider than served": func(r *Record) { r.Calls[0].ToolCalls[1].EndLine = 10 },
		"read of no excerpt":     func(r *Record) { r.Calls[0].ToolCalls[1].EvidenceID = "ev_ffffffffffffffffffffffff" },
		"refusal with bytes":     func(r *Record) { r.Calls[0].ToolCalls[3].Bytes = 5 },
		"unknown refusal":        func(r *Record) { r.Calls[0].ToolCalls[3].Refusal = "nope" },
		"unknown tool":           func(r *Record) { r.Calls[0].ToolCalls[0].Tool = "bash" },
		"unordered hit paths":    func(r *Record) { r.Calls[0].ToolCalls[2].HitPaths = []string{"svc/charge.go", "svc/a.go"} },
		"hits past the cap":      func(r *Record) { r.Calls[0].ToolCalls[2].Hits = MaxSearchHits + 1 },
		"query on a read":        func(r *Record) { r.Calls[0].ToolCalls[1].Query = "x" },
		"credential in a query":  func(r *Record) { r.Calls[0].ToolCalls[2].Query = "sk-abcdefghijklmnopqrstuvwxyz0123" },
		"too many calls": func(r *Record) {
			r.Calls[0].ToolCalls = make([]ToolCall, MaxToolCalls+1)
			for i := range r.Calls[0].ToolCalls {
				r.Calls[0].ToolCalls[i] = ToolCall{Tool: ToolList}
			}
			r.Calls[0].ToolDigest = ToolDigest(r.Calls[0].ToolCalls)
		},
		"stage that does not explore": func(r *Record) { r.Stage = StageDocuments },
		"tool calls without turns":    func(r *Record) { r.Calls[0].Turns = 0 },
	} {
		r, catalog := exploringRecord()
		edit(&r)
		if err := checkExploration(r, catalog); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A record written before exploration existed, or by a call that did not
// explore, has none of the fields and still validates; its JSON carries
// none of them. TC-380
func TestRecordWithoutExploration(t *testing.T) {
	r := Record{Stage: StageDocuments, Calls: []Call{{Role: StageDocuments}}}
	if err := checkExploration(r, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r.Calls[0])
	for _, field := range []string{"turns", "tool_calls", "tool_calls_sha256"} {
		if strings.Contains(string(b), field) {
			t.Fatalf("a call that did not explore writes %s: %s", field, b)
		}
	}
	if ToolDigest(nil) != "" {
		t.Fatal("digest of no calls")
	}
}

// The files a reduced record keeps from the searches it could not store:
// only with the reduction's limitation, recordable, sorted, once each.
func TestSearchShownChecks(t *testing.T) {
	r := Record{Stage: StageInvestigate, Limitations: []string{LimExplorationReduced}, SearchShown: []ShownLines{{Path: "a.go", Lines: []int{1, 5}}, {Path: "b.go"}}}
	if err := checkExploration(r, nil); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(r *Record){
		"no limitation":  func(r *Record) { r.Limitations = nil },
		"unsorted":       func(r *Record) { r.SearchShown[0].Path = "c.go" },
		"repeated line":  func(r *Record) { r.SearchShown[0].Lines = []int{5, 5} },
		"empty lines":    func(r *Record) { r.SearchShown[1].Lines = []int{} },
		"invalid path":   func(r *Record) { r.SearchShown[1].Path = "/b.go" },
		"not exploring":  func(r *Record) { r.Stage = StageDocuments },
		"empty, not nil": func(r *Record) { r.SearchShown = []ShownLines{} },
		"line below one": func(r *Record) { r.SearchShown[0].Lines = []int{0} },
	} {
		x := r
		x.SearchShown = append([]ShownLines(nil), r.SearchShown...)
		x.SearchShown[0].Lines = append([]int(nil), r.SearchShown[0].Lines...)
		edit(&x)
		if checkExploration(x, nil) == nil {
			t.Errorf("%s passed", name)
		}
	}
}
