package review

import (
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// Read-only exploration (docs/REVIEW.md#모델-직접-읽기). When the operator
// turns it on for a role (Caller.Exploration), the role's requests
// carry the exploration instruction and the call reads the snapshot through
// the platform's tools. Every byte a tool serves passes exploreSource's
// gates, which are the review's own: the manifest (a file entry, not
// excluded, with its blob verified against the manifest digest), the path
// rules, the secrets screen and the credential pattern on the path, the
// run's scope, a pull request's changed files, the size the review reads,
// UTF-8 text without NUL, the content screen and generated files (a
// generated-code header or a minified script). The ranges a read served
// join the record's evidence (origin explored) and the citations the task
// accepts; a citation of lines no request and no read sent is rejected as
// before.

// LimLeadsReplaced marks an investigation whose reads were served: the
// platform's lead follow-up of it is replaced by the model's own reads and
// does not run (record.ReasonLeadsReplaced).
const limLeadsReplaced = record.ReasonLeadsReplaced

// explored reports calls of which one was served a read (a read with its
// evidence ID; the record's tool calls, not the request, decide). Tool
// calls that only searched, listed or were refused read no code, so they
// do not replace the lead follow-up.
func explored(calls []record.Call) bool {
	return slices.ContainsFunc(calls, func(c record.Call) bool {
		return slices.ContainsFunc(c.ToolCalls, func(t record.ToolCall) bool {
			return t.Tool == record.ToolRead && t.Refusal == "" && t.EvidenceID != ""
		})
	})
}

// explores reports whether this task's calls explore, and their budget: an
// investigation (the whole run or a module slot) or a verify whose role the
// operator turned exploration on for in this attempt's model configuration.
func (s *roleStage) explores() (bool, explore.Budget) {
	if s.h.Caller == nil || !record.ExploringStage(s.role) || (s.role == record.StageInvestigate && s.triage != "") {
		return false, explore.Budget{}
	}
	return s.h.Caller.Exploration(s.j.Scratch, s.role)
}

// exploration returns the instruction text appended to an exploring request
// with the budget's numbers, and the pack selection that includes its file.
func (s *roleStage) exploration(budget explore.Budget) (string, error) {
	sel, text, err := reviewpack.WithExploration(s.pack)
	if err != nil {
		return "", err
	}
	s.pack = sel
	b := budget.Resolved()
	return strings.NewReplacer("{tool_calls}", strconv.Itoa(b.ToolCalls), "{bytes}", strconv.Itoa(b.Bytes), "{read_lines}", strconv.Itoa(b.ReadLines),
		"{read_bytes}", strconv.Itoa(b.ReadBytes)).Replace(text), nil
}

// exploreSource is the screened snapshot of one task (explore.Source).
type exploreSource struct {
	s       *roleStage
	entries map[string]source.Entry
	changed map[string]bool // changedSet
	// sent are the code and test files the request sent (exploreRequest):
	// open across the pull request's boundary, as the lead follow-up reads
	// again the code and test excerpts the investigation carried.
	sent map[string]bool
	// refused keeps the refusal of a file found only by reading it (its
	// content withheld, a generated header); no file's text is kept.
	refused map[string]string
	paths   []string // the manifest's paths, sorted
}

func (s *roleStage) newExploreSource() *exploreSource {
	x := &exploreSource{s: s, entries: map[string]source.Entry{}, refused: map[string]string{}, changed: changedSet(s.j), sent: map[string]bool{}}
	for _, e := range s.j.Snapshot.Manifest.Entries {
		x.entries[e.Path] = e
	}
	x.paths = sortedKeys(x.entries)
	return x
}

// sendSent opens the files of the code and test excerpts the request sent
// across the pull request's boundary: the files the lead follow-up reads
// again (newLeadResolver's sentPaths); a sent document does not open its
// file.
func (x *exploreSource) sendSent(evidence []record.Excerpt) {
	for _, e := range evidence {
		if e.Origin != record.OriginExplored && (e.Kind == "code" || e.Kind == "test") {
			x.sent[e.Path] = true
		}
	}
}

// pathRefusal applies the gates that need no content.
func (x *exploreSource) pathRefusal(e source.Entry) string {
	switch {
	case e.Kind == "symlink":
		return explore.RefuseSymlink
	case e.Kind != "file":
		return explore.RefuseNotInSnapshot
	case e.ExcludedReason != "":
		return explore.RefuseExcluded
	case e.SHA256 == "" || e.Size == nil || domain.ValidateEvidencePath(e.Path) != nil:
		return explore.RefuseUnreadable
	case x.s.secretFiles()[e.Path] || record.Sensitive([]byte(e.Path)):
		return explore.RefuseWithheld
	case notProjectSource(e.Path):
		return explore.RefuseNotProject
	case !inScope(e.Path, normalizedScope(x.s.j.Scope)):
		return explore.RefuseOutsideScope
	case outsideChange(x.changed, e.Path) && !x.sent[e.Path]:
		return explore.RefuseOutsideChange
	case *e.Size > maxFileBytes:
		return explore.RefuseTooLarge
	case minifiedSource(e.Path):
		return explore.RefuseGenerated
	}
	return ""
}

// Files are the files a read may serve: every gate on the path passes and
// no read found the file unreadable.
func (x *exploreSource) Files() []explore.File {
	var out []explore.File
	for _, p := range x.paths {
		if e := x.entries[p]; x.refused[p] == "" && x.pathRefusal(e) == "" {
			out = append(out, explore.File{Path: p, Size: *e.Size})
		}
	}
	return out
}

func (x *exploreSource) Lines(p string) ([]string, string, error) {
	if code := x.refused[p]; code != "" {
		return nil, code, nil
	}
	e, ok := x.entries[p]
	if !ok {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	if why := x.pathRefusal(e); why != "" {
		return nil, why, nil
	}
	text, reason, err := x.s.screenedSource(e)
	code := ""
	switch {
	case err != nil:
		return nil, "", err
	case reason == record.ScopeReasonWithheld || reason == record.ScopeReasonNotSecretScanned:
		code = explore.RefuseWithheld
	case reason == record.ScopeReasonTooLarge:
		code = explore.RefuseTooLarge
	case reason != "":
		code = explore.RefuseUnreadable
	case record.GeneratedHeader([]byte(text)):
		code = explore.RefuseGenerated
	}
	if code != "" {
		x.refused[p] = code
		return nil, code, nil
	}
	return strings.Split(text, "\n"), "", nil
}

func (x *exploreSource) EvidenceID(p string, start, end int) string {
	return record.ExcerptID(x.s.j.Snapshot.Digest, p, x.entries[p].SHA256, start, end)
}

// excerpts are the ranges a call's reads served, with the text they sent,
// as the record and the citations hold them.
func (x *exploreSource) excerpts(served []explore.Served) []record.Excerpt {
	var out []record.Excerpt
	for _, r := range served {
		e := x.entries[r.Path]
		kind := record.SourceKind(r.Path)
		if kind == "" {
			kind = "document"
		}
		if r.Start < 1 || strings.Count(r.Text, "\n") != r.End-r.Start || r.EvidenceID != x.EvidenceID(r.Path, r.Start, r.End) {
			continue
		}
		out = append(out, record.Excerpt{ID: r.EvidenceID, Path: r.Path, SHA256: e.SHA256, Start: r.Start, End: r.End, Kind: kind,
			Origin: record.OriginExplored, Text: r.Text})
	}
	return out
}

// screenedSource is reviewSource without its record side effect: the
// secrets screen was applied before (pathRefusal), and the tool server
// reads on its own goroutine while the stage waits for the call.
func (s *roleStage) screenedSource(e source.Entry) (string, string, error) {
	switch {
	case s.screen.unread[e.Path]:
		return "", record.ScopeReasonNotSecretScanned, nil
	case s.secretFiles()[e.Path]:
		return "", record.ScopeReasonWithheld, nil
	}
	return s.reviewSource(e)
}

// noteExploration records what an exploring call's tools did: the call's
// turns, tool calls and digest, and every served range as explored
// evidence (also for a failed call: those lines were sent). The served
// excerpts join what the task's citations accept.
//
// An evidence ID is bound to the path, blob and lines, so a read can serve
// exactly an excerpt an upstream record holds (a long unit of a file no
// candidate cites, which the verify request did not resend). A verify
// record keeps that upstream entry as it was (carriedVariant): the lines
// are the same, the tool call still names the read, and the record carries
// the upstream evidence unchanged (record.CarriesUpstreamEvidence).
func (s *roleStage) noteExploration(call *record.Call, reply opencode.Reply) {
	x := reply.Exploration
	if x == nil || s.explorer == nil {
		return
	}
	call.Turns, call.ToolCalls, call.ToolDigest = x.Turns, x.Calls, x.Digest
	for _, e := range s.explorer.excerpts(x.Served) {
		if !slices.ContainsFunc(s.explored, func(y record.Excerpt) bool { return y.ID == e.ID }) {
			s.explored = append(s.explored, e)
		}
		text := e
		text.Text = ""
		if up, ok := s.carriedVariant(text); ok {
			text = up
		}
		s.rec.Evidence = withCited(s.rec.Evidence, []record.Excerpt{text})
	}
}

// carriedVariant is the upstream entry a served range is recorded as: the
// first variant of its ID among the carried records whose path, blob and
// lines are the served range's. A cited range is not one: the record keeps
// a cited range only beside an excerpt it lies in (record checkCitedRanges),
// which a read of exactly those lines does not give, so the served range
// stays explored and the lineage check decides.
func (s *roleStage) carriedVariant(e record.Excerpt) (record.Excerpt, bool) {
	for _, up := range s.carried[e.ID] {
		if up.Origin != record.OriginCited && up.Path == e.Path && up.SHA256 == e.SHA256 && up.Start == e.Start && up.End == e.End {
			up.Text = ""
			return up, true
		}
	}
	return record.Excerpt{}, false
}
