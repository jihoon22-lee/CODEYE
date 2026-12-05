package review

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// The whole-run investigation's purpose exchanges
// (docs/REVIEW.md#조사-분리와-보충-후보): with investigation_split the
// document-contract comparison follows the defect exchange, and with
// investigation_perspectives a second defect exchange by perspectives
// follows both. Each sends the defect exchange's excerpts, numbers its calls
// after the task's, has PurposeMaxCalls of its own and, when it ends without
// its result, leaves the task accepted on the first exchange with a
// limitation (record.Pass says how it ended).

// comparisonComparisons is the comparison list of investigateContract, which
// the defect exchange of a split investigation leaves out.
const comparisonsShape = `,"contract_comparisons":[{"contract_index":1,"applies_to":"directory","status":"match|partial|mismatch|unknown","reason":"specific link or missing evidence","document_evidence_ids":["ev_..."],"code_evidence_ids":["ev_...:40-52"]}]`

// comparisonRules are the comparison sentences of investigateContract.
const comparisonRules = ` For whole_run only, compare up to 6 documents.contracts, one comparison per contract, using its 1-based index, scope or narrower directory and its evidence_ids copied unchanged, without line ranges. For match, partial or mismatch cite 1-4 distinct code_evidence_ids with the implementation lines inside the scope, as for candidates (an excerpt of more than 80 lines needs a range); for an API documented in its own source file cite lines of the documented declaration's body, not its doc comment. Unknown may cite no code. Slices return no comparisons.`

// defectsRule replaces comparisonRules in the defect exchange.
const defectsRule = ` Return no contract_comparisons: a later request of this task compares documents.contracts.`

// defectsContract is the defect exchange's contract: investigateContract
// (or its exploring wording) without the comparisons.
func defectsContract(text string) string {
	return strings.Replace(strings.Replace(text, comparisonsShape, "", 1), comparisonRules, defectsRule, 1)
}

// comparisonsContract is the contract of the comparison exchange.
const comparisonsContract = `For this role use exactly {"contract_comparisons":[{"contract_index":1,"applies_to":"directory","status":"match|partial|mismatch|unknown","reason":"specific link or missing evidence","document_evidence_ids":["ev_..."],"code_evidence_ids":["ev_...:40-52"]}]}. Compare up to 6 documents.contracts, one comparison per contract, using its 1-based index, scope or narrower directory and its evidence_ids copied unchanged, without line ranges. For match, partial or mismatch cite 1-4 distinct code_evidence_ids with the implementation lines inside the scope from ` + comparisonsCiteScope + ` (an excerpt of more than 80 lines needs a range); for an API documented in its own source file cite lines of the documented declaration's body, not its doc comment. Unknown may cite no code. Return no candidates, strengths or leads: an earlier request of this task reported them. Do not claim reproduction or provide attack instructions.`

const (
	comparisonsCiteScope          = "scope.excerpts"
	exploringComparisonsCiteScope = "scope.excerpts or code lines returned by codeye_read_source"
)

// perspectivesContract is the contract of the second defect exchange.
const perspectivesContract = `For this role use exactly {"candidates":[{"title":"what goes wrong","condition":"the concrete trigger input or state","mechanism":"how the cited lines produce the failure, step by step","impact":"...","improvement":"fix direction","counterpoint":"what would refute it: actual counterevidence or remaining uncertainty","evidence_ids":["ev_...:12-30"]}]}. Return at most %d candidates, each a defect already_reported does not list; an empty list is a valid answer. A candidate cites at most 6 evidence IDs: ` + perspectivesCiteScope + `; an excerpt with "within" has its lines inside the named excerpt. Do not claim reproduction or provide attack instructions.`

const (
	perspectivesCiteScope          = "scope.excerpts code or test lines"
	exploringPerspectivesCiteScope = "scope.excerpts code or test lines, or code or test lines returned by codeye_read_source"
)

// reportedCandidate is one candidate of the first exchange as the second
// defect exchange's request lists it, from the record alone: its position,
// title, the code lines it pointed at with a range of its own (Lines, the
// lines the duplicate rule compares: record.NarrowedLines) and the code
// files it cited only by a whole excerpt (Files).
type reportedCandidate struct {
	Index int             `json:"index"`
	Title string          `json:"title"`
	Lines []reportedLines `json:"lines"`
	Files []string        `json:"files,omitempty"`
}

type reportedLines struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// passInput is what the purpose exchanges reuse of the first exchange.
type passInput struct {
	in          investigateInput
	sent        []record.Excerpt
	docEv       []record.Excerpt
	removedSent []record.Excerpt
	links       corpusLinks
	docRec      record.Record
	docAccepted bool
	java        map[string]javaAPIBinding
}

// investigationPasses runs the purpose exchanges the options turn on after
// the accepted first exchange of a whole-run investigation; a non-nil result
// is the task's (cancelled).
func (s *roleStage) investigationPasses(p passInput) *analysis.TaskResult {
	if s.slice != nil {
		return nil
	}
	if s.opts.InvestigationSplit {
		if r := s.comparisonPass(p); r != nil {
			return r
		}
	}
	if s.opts.InvestigationPerspectives {
		if r := s.perspectivesPass(p); r != nil {
			return r
		}
	}
	return nil
}

// purposePack is the selection of a purpose exchange: the task's (with its
// exploration and change instructions) with file as the role file and none
// of the first exchange's option instructions.
func (s *roleStage) purposePack(file string) (reviewpack.Selection, error) {
	sel := s.pack
	for _, f := range []string{reviewpack.LeadsConditionsFile, reviewpack.MapFile, reviewpack.ContractComparisonFile} {
		var err error
		if sel, err = reviewpack.WithoutOption(sel, f); err != nil {
			return reviewpack.Selection{}, err
		}
	}
	return reviewpack.ReplaceInvestigation(sel, file)
}

// runPass runs one purpose exchange with sel as its instructions and records
// how it ended; a non-nil result is the task's (cancelled).
func (s *roleStage) runPass(purpose string, sel reviewpack.Selection, contract string, input func(*outputRepair) ([]byte, error), parse func(json.RawMessage) []string) (record.Pass, *analysis.TaskResult) {
	pass := record.Pass{Purpose: purpose}
	saved := s.pack
	s.pack, s.purpose = sel, purpose
	res := s.exchange(contract, input, parse)
	s.pack, s.purpose = saved, ""
	for _, c := range s.rec.Calls {
		if c.Purpose == purpose {
			pass.Calls++
		}
	}
	switch {
	case res == nil:
		pass.State = record.PassAccepted
		return pass, nil
	case res.Status == domain.TaskCancelled || s.ctx.Err() != nil:
		// The exchange ended the stage: every cancelled ending of exchange
		// goes through fail, which stored the record with this pass
		// (endedPass).
		return pass, res
	case pass.Calls == 0:
		pass.State, pass.Reason = record.PassNotSent, record.PassInputUnavailable
		if res.Reason == reasonInputTooLarge {
			pass.Reason = record.PassInputTooLarge
		}
	case res.Reason == reasonOutputInvalid:
		pass.State, pass.Reason = record.PassRejected, reasonOutputInvalid
	default:
		pass.State, pass.Reason = record.PassFailed, res.Reason
		if !record.ValidCode(pass.Reason) {
			pass.Reason = "model_unavailable"
		}
	}
	s.rec.Limitations = addLim(s.rec.Limitations, record.PassLimitation(purpose))
	return pass, nil
}

// endedPass gives the record's passes and limitations with purpose's
// exchange recorded as ended without its result (reason, a valid code, or
// "cancelled") when it made calls and is not recorded yet.
func endedPass(r record.Record, purpose, reason string) ([]record.Pass, []string) {
	calls := 0
	for _, c := range r.Calls {
		if c.Purpose == purpose {
			calls++
		}
	}
	if calls == 0 || slices.ContainsFunc(r.Passes, func(p record.Pass) bool { return p.Purpose == purpose }) {
		return r.Passes, r.Limitations
	}
	if !record.ValidCode(reason) {
		reason = "cancelled"
	}
	passes := append(slices.Clone(r.Passes), record.Pass{Purpose: purpose, State: record.PassFailed, Reason: reason, Calls: calls})
	return passes, addLim(slices.Clone(r.Limitations), record.PassLimitation(purpose))
}

// comparisonPass is the document-contract comparison of a split
// investigation: sent when the accepted documents record holds a contract.
func (s *roleStage) comparisonPass(p passInput) *analysis.TaskResult {
	if !p.docAccepted || len(p.in.Documents.Contracts) == 0 {
		s.rec.Passes = append(s.rec.Passes, record.Pass{Purpose: record.ContractComparisonsPurpose, State: record.PassNotSent, Reason: record.PassNoContracts})
		return nil
	}
	sel, err := s.purposePack(reviewpack.ContractsFile)
	if err == nil && s.opts.ReviewSupplements {
		sel, err = reviewpack.WithOption(sel, reviewpack.ContractComparisonFile)
	}
	if err != nil {
		return s.fail(result(domain.TaskFailed, "review_instructions_invalid"))
	}
	in := p.in
	in.Scope.LeadLimit, in.Scope.RepositoryMap, in.NavigationCandidates, in.AlreadyReported, in.Repair = 0, nil, nil, nil, nil
	contract := comparisonsContract
	if s.exploreText != "" {
		contract = strings.Replace(contract, comparisonsCiteScope, exploringComparisonsCiteScope, 1)
	}
	saved := s.pack
	s.pack = sel
	locations := s.navigationCatalog(p.docRec, p.sent, p.links.witnessSource)
	if len(p.links.workflow) > 0 {
		locations = mergeWorkflowNavigation(s.workflowNavigation(p.docRec, p.links.workflow, p.sent), locations)
	}
	navigation := s.fitNavigation(&in, locations, contract)
	s.pack = saved
	if len(navigation) > 0 {
		contract += investigateProbeContract
	}
	var comparisons []record.ContractComparison
	var probe *record.ContractProbe
	var probeObservation string
	var issues []itemIssue
	var outputLims []string
	var cite *citer
	parse := func(raw json.RawMessage) []string {
		issues = nil
		var out struct {
			ContractComparisons []record.ContractComparison `json:"contract_comparisons"`
			ContractProbe       json.RawMessage             `json:"contract_probe"`
		}
		if errs := decodeOutput(raw, &out, "contract_comparisons"); errs != nil {
			return errs
		}
		var f outputFaults
		reply := newCiter(s.j.Snapshot.Digest, p.sent, p.docEv, s.explored, p.removedSent)
		var kept []record.ContractComparison
		seen := map[int]bool{}
		for i := range out.ContractComparisons {
			r := s.checkComparison(out.ContractComparisons[i], i+1, reply, in.Documents.Contracts, p.java, p.links.rustAPIs, seen, s.lastChance)
			f.optional(r.codes, r.issues, r.lims)
			if r.keep {
				seen[r.comparison.ContractIndex] = true
				kept = append(kept, r.comparison)
			}
		}
		issues = f.issues
		errs := s.outcome(&f)
		if len(errs) == 0 {
			comparisons, cite, outputLims = kept, reply, f.lims
			probe, probeObservation = selectContractProbe(out.ContractProbe, navigation, kept, in)
		}
		return errs
	}
	input := func(r *outputRepair) ([]byte, error) {
		return s.fitItems(r, issues, s.instructionsWith(sel, contract), func(r *outputRepair) ([]byte, error) { x := in; x.Repair = r; return marshal(x) })
	}
	pass, res := s.runPass(record.ContractComparisonsPurpose, sel, contract, input, parse)
	if res != nil {
		return res
	}
	s.rec.Passes = append(s.rec.Passes, pass)
	if pass.State != record.PassAccepted {
		return nil
	}
	s.rec.ContractComparisons = comparisons
	if cite != nil {
		var ids [][]string
		for _, x := range comparisons {
			ids = append(ids, x.CodeEvidenceIDs)
		}
		s.rec.Evidence = withCited(s.rec.Evidence, textless(cite.used(ids...)))
	}
	s.rec.Limitations = addLim(s.rec.Limitations, outputLims...)
	if probe != nil {
		for i := range s.rec.ContractComparisons {
			resolveContractProbeReason(&s.rec.ContractComparisons[i], *probe, navigation, in)
		}
		s.rec.ContractProbe = probe
	}
	if probeObservation != "" {
		s.rec.Limitations = addLim(s.rec.Limitations, probeObservation)
	}
	return nil
}

// instructionsWith is s.instructions with sel's text.
func (s *roleStage) instructionsWith(sel reviewpack.Selection, contract string) string {
	saved := s.pack
	s.pack = sel
	defer func() { s.pack = saved }()
	return s.instructions(contract)
}

// reported lists the first exchange's candidates for the second defect
// exchange and gives each one's narrowed lines, which the duplicate rule
// compares.
func (s *roleStage) reported() ([]reportedCandidate, []map[string][]record.LineSpan) {
	catalog := catalogOf(s.rec.Evidence)
	out := []reportedCandidate{}
	var lines []map[string][]record.LineSpan
	for i, c := range s.rec.Candidates {
		narrowed := record.NarrowedLines(c.Evidence, catalog)
		r := reportedCandidate{Index: i + 1, Title: c.Title, Lines: spansOf(narrowed)}
		for _, id := range c.Evidence {
			e, ok := catalog[id]
			if ok && e.Kind == "code" && len(narrowed[e.Path]) == 0 && !slices.Contains(r.Files, e.Path) {
				r.Files = append(r.Files, e.Path)
			}
		}
		out = append(out, r)
		lines = append(lines, narrowed)
	}
	return out, lines
}

// spansOf lists narrowed lines by path.
func spansOf(m map[string][]record.LineSpan) []reportedLines {
	out := []reportedLines{}
	for _, path := range slices.Sorted(maps.Keys(m)) {
		for _, x := range m[path] {
			out = append(out, reportedLines{Path: path, StartLine: x.Start, EndLine: x.End})
		}
	}
	return out
}

// citedRanges are the code lines ids name, narrowed or whole excerpts, as
// the record's audit of a dropped candidate lists them.
func citedRanges(ids []string, catalog map[string]record.Excerpt) []record.CitedRange {
	out := []record.CitedRange{}
	for _, id := range ids {
		if e, ok := catalog[id]; ok && e.Kind == "code" {
			x := record.CitedRange{Path: e.Path, StartLine: e.Start, EndLine: e.End, Narrowed: e.Origin == record.OriginCited}
			if !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	return out
}

// lookup is the excerpts ids name: a narrowed range or a sent excerpt.
func (c *citer) lookup(ids []string) map[string]record.Excerpt {
	out := map[string]record.Excerpt{}
	for _, id := range ids {
		if e, ok := c.narrowed[id]; ok {
			out[id] = e
		} else if e, ok := c.sent[id]; ok {
			out[id] = e
		}
	}
	return out
}

// sameAsReported is the first of the first exchange's candidates whose
// narrowed lines pass the line test with lines (record.NarrowedOverlap), or
// -1.
func sameAsReported(lines map[string][]record.LineSpan, reported []map[string][]record.LineSpan) int {
	if len(lines) == 0 {
		return -1
	}
	for i, r := range reported {
		if record.NarrowedOverlap(lines, r) {
			return i
		}
	}
	return -1
}

// perspectivesPass is the second defect exchange: the same excerpts with the
// first exchange's candidates listed, at most MaxPerspectiveCandidates new
// ones within record.MaxCandidates. A candidate whose narrowed lines pass
// the line test of A108 with a listed candidate's (record.NarrowedOverlap;
// a citation of whole excerpts never does) is dropped before verification
// and recorded in the pass. Candidates have no category before verify, so
// the rule is the line test alone (docs/DECISIONS.md A118).
func (s *roleStage) perspectivesPass(p passInput) *analysis.TaskResult {
	limit := min(record.MaxPerspectiveCandidates, record.MaxCandidates-len(s.rec.Candidates))
	if limit <= 0 {
		s.rec.Passes = append(s.rec.Passes, record.Pass{Purpose: record.DefectPerspectivesPurpose, State: record.PassNotSent, Reason: record.PassCandidateLimit})
		return nil
	}
	sel, err := s.purposePack(reviewpack.PerspectivesFile)
	if err != nil {
		return s.fail(result(domain.TaskFailed, "review_instructions_invalid"))
	}
	reported, reportedLines := s.reported()
	in := p.in
	in.Scope.LeadLimit, in.Scope.RepositoryMap, in.NavigationCandidates, in.Repair = 0, nil, nil, nil
	in.AlreadyReported = reported
	text := perspectivesContract
	if s.exploreText != "" {
		text = strings.Replace(text, perspectivesCiteScope, exploringPerspectivesCiteScope, 1)
	}
	contract := fmt.Sprintf(text, limit) + s.subjectContract()
	var added []record.Candidate
	var droppedAs []record.DroppedCandidate
	var returned int
	var issues []itemIssue
	var outputLims []string
	var cite *citer
	parse := func(raw json.RawMessage) []string {
		issues = nil
		var out struct {
			Candidates []record.CandidateText `json:"candidates"`
		}
		if errs := decodeOutput(raw, &out, "candidates"); errs != nil {
			return errs
		}
		var f outputFaults
		reply := newCiter(s.j.Snapshot.Digest, p.sent, p.docEv, s.explored, p.removedSent)
		var list []record.Candidate
		var dropped []record.DroppedCandidate
		for i, c := range out.Candidates {
			var schema []record.FieldProblem
			if c.ID != "" {
				schema = append(schema, record.FieldProblem{Field: "id", Code: "item_schema_invalid"})
			}
			r := s.checkCandidate(c, "candidates", i+1, reply, true, s.lastChance, limCandidateOmitted, func([]string) []record.FieldProblem { return schema })
			f.item(r.codes, r.issues, r.lims)
			if !r.keep {
				continue
			}
			catalog := reply.lookup(r.text.Evidence)
			if k := sameAsReported(record.NarrowedLines(r.text.Evidence, catalog), reportedLines); k >= 0 {
				dropped = append(dropped, record.DroppedCandidate{Title: r.text.Title, Ranges: citedRanges(r.text.Evidence, catalog), Matched: s.rec.Candidates[k].ID})
				continue
			}
			if len(list) == limit {
				f.item([]string{"too_many_items"}, []itemIssue{{List: "candidates", Index: i + 1, Error: "too_many_items"}}, []string{limCandidateOmitted})
				continue
			}
			r.text.ID = fmt.Sprintf("investigate_%d", len(s.rec.Candidates)+len(list)+1)
			list = append(list, record.Candidate{CandidateText: r.text, Origin: record.StageInvestigate})
		}
		issues = f.issues
		errs := s.outcome(&f)
		if len(errs) == 0 {
			added, returned, droppedAs, cite, outputLims = list, len(out.Candidates), dropped, reply, f.lims
		}
		return errs
	}
	input := func(r *outputRepair) ([]byte, error) {
		return s.fitItems(r, issues, s.instructionsWith(sel, contract), func(r *outputRepair) ([]byte, error) { x := in; x.Repair = r; return marshal(x) })
	}
	pass, res := s.runPass(record.DefectPerspectivesPurpose, sel, contract, input, parse)
	if res != nil {
		return res
	}
	if pass.State == record.PassAccepted {
		pass.Returned, pass.Duplicates, pass.Kept, pass.Dropped = returned, len(droppedAs), len(added), droppedAs
		s.rec.Candidates = append(s.rec.Candidates, added...)
		if cite != nil {
			var ids [][]string
			for _, c := range added {
				ids = append(ids, c.Evidence)
			}
			s.rec.Evidence = withCited(s.rec.Evidence, textless(cite.used(ids...)))
		}
		s.rec.Limitations = addLim(s.rec.Limitations, outputLims...)
	}
	s.rec.Passes = append(s.rec.Passes, pass)
	return nil
}
