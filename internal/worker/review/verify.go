package review

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The review verifier applies the verification semantics
// (per-candidate acceptance, one bounded repair of the rejected candidates,
// quarantine as unreviewed, reproduction claims downgraded, success without
// a call when there is no candidate) over the accepted candidates of
// investigate and interpret. A non-JSON reply or workspace proof mismatch can
// be retried once each within record.RoleMaxCalls. An entry citing observation
// IDs among its evidence is accepted without them when the remaining evidence
// meets the verdict's rule (evidence_id_dropped on the call). Once the repair
// is spent, cannot be sent or fails, an entry whose faults are all of form is
// resolved and accepted (verifyEntry, docs/REVIEW.md#출력-오류-분류); an
// integrity fault keeps its candidate quarantined. A later call that fails
// keeps the verdicts already accepted (verification_call_failed when a
// candidate stays unreviewed).
const verifyContract = `For this role use exactly {"verifications":[{"candidate_id":"<id of input.candidates>","verdict":"supported|refuted|inconclusive","category":"correctness|error_handling|concurrency|resource_lifecycle|data_integrity|api_contract|security|maintainability|performance|test_gap","severity":"high|medium|low|info","severity_reason":"...","impact":"...","valid_conditions":["..."],"invalid_conditions":["..."],"supporting_evidence_ids":["ev_...:120-134"],"counterevidence_ids":["ev_...:88-96"],"unresolved_assumptions":["..."],"next_verification":["..."]}]}. Return one verdict per input candidate; each evidence list holds at most 8 distinct IDs and each condition or assumption list at most 4 items. Check callers, ownership, error paths, tests and each contract's scope. Cite only scope.excerpts IDs; for a long excerpt cite the candidate's own range or the lines that show the point, at most 80 lines, never its ID alone. Supported needs supporting code/test lines that show the wrong result happening under the stated condition; for a triage_ or interpret_ candidate one of them must lie outside its diagnostics' lines (the use, the caller, the assertion), else the platform records inconclusive. Refute behaviour that the code, a comment, a test or a caller shows as intended or as never reaching a wrong result, citing that line; refuted needs counterevidence; otherwise use inconclusive. Use observed_test_cases only for the cited assertion. Never claim reproduction. Give 1-3 next_verification items that are reading or review steps, not commands. Use only these fields; never add mechanism, evidence_ids or a *_note field.`

const verifyRepairRules = "\nFormat repair: your previous output for the candidates in input.repair.candidates was rejected with the listed platform error codes; " +
	"issues names each fault by field and, for a citation, the excerpt it cited. Return a verifications entry only for those candidates. " +
	"Cite an ID of input.repair.accepted_evidence_ids alone or with a range; cite an excerpt of input.repair.range_required_evidence only as " +
	"\"<evidence id>:<start>-<end>\" inside its start_line..end_line and at most 80 lines, for example the candidate's own cited range."

// An exploring verify also cites what its reads returned: its contract's
// citation scope and its repair rule say so (exploringVerifyRepairRules);
// a verify that does not explore keeps verifyContract and
// verifyRepairRules unchanged.
const (
	verifyCiteScope          = "Cite only scope.excerpts IDs;"
	exploringVerifyCiteScope = "Cite only scope.excerpts IDs or evidence IDs returned by codeye_read_source;"
)

const exploringVerifyRepairRules = "\nFormat repair: your previous output for the candidates in input.repair.candidates was rejected with the listed platform error codes; " +
	"issues names each fault by field and, for a citation, the excerpt it cited. Return a verifications entry only for those candidates. " +
	"Cite an ID of input.repair.accepted_evidence_ids alone or with a range; cite an excerpt of input.repair.range_required_evidence, " +
	"and a code or test read of more than 80 lines, only as \"<evidence id>:<start>-<end>\" inside its lines and at most 80 lines, " +
	"for example the candidate's own cited range. Cite another evidence ID returned by codeye_read_source inside its lines: " +
	"a code or test read alone or with a range, a read of any other file by its ID alone."

// verifyContractText is the verify contract of this task's requests.
func (s *roleStage) verifyContractText() string {
	if s.exploreText != "" {
		return strings.Replace(verifyContract, verifyCiteScope, exploringVerifyCiteScope, 1)
	}
	return verifyContract
}

// verifyRepairText is the verify repair rule of this task's requests.
func (s *roleStage) verifyRepairText() string {
	if s.exploreText != "" {
		return exploringVerifyRepairRules
	}
	return verifyRepairRules
}

type observedTestCase struct {
	EvidenceID string `json:"evidence_id"`
	Line       int    `json:"line"`
	Status     string `json:"status"`
}

// An executed case is relevant only when its verified source line is inside
// a test excerpt presented to this verifier. No runner-controlled name or
// stream content is sent to the model.
func observedTests(excerpts []record.Excerpt, facts []analysis.ObservedTest) []observedTestCase {
	if len(facts) == 0 {
		return nil
	}
	var out []observedTestCase
	for _, e := range excerpts {
		if e.Kind != "test" {
			continue
		}
		for _, fact := range facts {
			if fact.Path != e.Path || fact.Line < e.Start || fact.Line > e.End {
				continue
			}
			m := observedTestCase{e.ID, fact.Line, fact.Status}
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
			if len(out) == 16 {
				return out
			}
		}
	}
	return out
}

type verifyInput struct {
	ObservedTests []observedTestCase `json:"observed_test_cases,omitempty"`
	Scope         struct {
		Snapshot string `json:"snapshot_manifest_digest"`
		Subject  string `json:"subject,omitempty"`
		// Change is the pull request's change context (change.go); absent
		// from every other request.
		Change      *changeInput `json:"change,omitempty"`
		Excerpts    excerptList  `json:"excerpts"`
		Limitations []string     `json:"limitations"`
	} `json:"scope"`
	Contracts    []record.Contract       `json:"contracts"`
	Observations []record.ObservationRef `json:"observations"`
	Candidates   []verifyCandidate       `json:"candidates"`
	Repair       *repairInput            `json:"repair,omitempty"`
}

// verifyCandidate is a candidate as the verify request carries it: the
// claim (what is wrong, under which condition, at which lines, on which
// diagnostics) and the author's own counterpoint, without the author's
// account of how the failure happens, its impact or its fix. The verifier
// has to find the wrong behaviour in the code it is shown and cannot pass by
// agreeing with that account; the record keeps the whole candidate and the
// report shows it. A candidate a lead follow-up contested
// (record.DispositionContested) carries the follow-up's reason and cited
// lines as counter-evidence.
type verifyCandidate struct {
	ID             string            `json:"id"`
	Origin         string            `json:"origin"`
	Title          string            `json:"title"`
	Condition      string            `json:"condition"`
	Counterpoint   string            `json:"counterpoint"`
	Evidence       []string          `json:"evidence_ids"`
	ObservationIDs []string          `json:"observation_ids,omitempty"`
	Contested      *candidateContest `json:"contested,omitempty"`
}

type candidateContest struct {
	Reason      string   `json:"reason"`
	EvidenceIDs []string `json:"evidence_ids"`
}

func withContests(list []record.Candidate, contests map[string]*candidateContest) []verifyCandidate {
	out := make([]verifyCandidate, len(list))
	for i, c := range list {
		out[i] = verifyCandidate{ID: c.ID, Origin: c.Origin, Title: c.Title, Condition: c.Condition, Counterpoint: c.Counterpoint,
			Evidence: c.Evidence, ObservationIDs: c.ObservationIDs, Contested: contests[c.ID]}
	}
	return out
}

// verifyContestContract travels only in a request with a contested
// candidate.
const verifyContestContract = " A candidate with contested carries a lead follow-up's reason and the resolved lines it cites as counter-evidence: weigh them like any refuting evidence and cite the lines that decide."

// limVerifyBudget marks candidates left unreviewed because the verifier
// request could not carry them within the request budget.
const limVerifyBudget = "verification_budget_exceeded"

// reasonLineageMismatch fails a verify record that would carry an excerpt
// of an upstream record changed; the report builder names the same check.
const reasonLineageMismatch = "review_lineage_mismatch"
const limVerifyHashesOmitted = "verification_excerpt_hashes_omitted"

// limVerifyObservationsTrimmed: a candidate standing on more diagnostics
// than verifyObservationsShown named only its first ones in the request;
// the record keeps them all.
const limVerifyObservationsTrimmed = "verification_observations_trimmed"

// verifyObservationsShown is how many of one candidate's observations a
// verify request names (a triage problem group holds up to 64, about 170
// bytes each as a reference).
const verifyObservationsShown = 8

// requestObservations are the candidates as a request carries them, each
// with at most verifyObservationsShown observation IDs, and the references
// of the observations they still name, in the record's order.
func requestObservations(candidates []record.Candidate, all []record.ObservationRef) ([]record.Candidate, []record.ObservationRef, bool) {
	out := make([]record.Candidate, len(candidates))
	named := map[string]bool{}
	trimmed := false
	for i, c := range candidates {
		if len(c.ObservationIDs) > verifyObservationsShown {
			c.ObservationIDs, trimmed = c.ObservationIDs[:verifyObservationsShown], true
		}
		for _, id := range c.ObservationIDs {
			named[id] = true
		}
		out[i] = c
	}
	refs := []record.ObservationRef{}
	for _, o := range all {
		if named[o.ID] {
			refs = append(refs, o)
		}
	}
	return out, refs, trimmed
}

func marshalVerifyInput(in verifyInput, omitHashes bool) ([]byte, error) {
	if omitHashes {
		// The worker already verifies the blobs. Keep citable IDs, paths,
		// lines, text, and the original artifact evidence at every size.
		in.Scope.Excerpts = slices.Clone(in.Scope.Excerpts)
		for i := range in.Scope.Excerpts {
			in.Scope.Excerpts[i].SHA256 = ""
		}
	}
	return marshal(in)
}

func verificationClaimsExecution(v record.Verification) bool {
	for _, t := range append(append(append([]string{v.SeverityReason, v.Impact}, v.ValidConditions...), v.InvalidConditions...), append(v.UnresolvedAssumptions, v.NextVerification...)...) {
		if record.ClaimsExecution(t) {
			return true
		}
	}
	return false
}

// verify checks the accepted investigate and interpret candidates of the
// whole run or, for a slice task, its own slice's investigate candidates
// only (with the review.scope artifact as upstream).
func (s *roleStage) verify() analysis.TaskResult {
	docRec, uDoc := s.prior(record.StageDocuments)
	var invRec, intRec record.Record
	var uInv, uInt record.Upstream
	var upstream []record.Upstream
	switch {
	case s.triage != "":
		// A triage slot's verify checks its problems (origin triage).
		invRec, uInv = s.prior(record.StageTriage + "." + s.triage)
		upstream = []record.Upstream{uDoc, uInv}
	case s.slice == nil:
		invRec, uInv = s.prior(record.StageInvestigate)
		intRec, uInt = s.prior(record.StageInterpret)
		upstream = []record.Upstream{uDoc, uInv, uInt}
	default:
		invRec, uInv = s.prior(record.StageInvestigate + "." + s.slice.Key)
		upstream = []record.Upstream{uDoc, uInv, s.scopeUp}
	}
	// The investigation's lead follow-up, when it wrote a record: an
	// accepted one gives the candidates to verify; a failed one leaves the
	// investigation's (leads_run.go).
	var leadsRec record.Record
	var uLeads record.Upstream
	if s.triage == "" {
		name := record.StageLeads
		if s.slice != nil {
			name += "." + s.slice.Key
		}
		if r, u, ok := s.leadsRecord(name); ok {
			leadsRec, uLeads = r, u
			upstream = append(upstream, u)
		}
	}
	followed := uInv.State == record.UpstreamAccepted && uLeads.State == record.UpstreamAccepted
	// A contested candidate travels with its counter-evidence: the cited
	// lines and the resolved excerpts holding them.
	contests := map[string]*candidateContest{}
	contestIDs := map[string][]string{}
	if followed && leadsRec.LeadFollowup != nil {
		catalog := catalogOf(leadsRec.Evidence)
		for _, d := range leadsRec.LeadFollowup.Dispositions {
			if d.Disposition != record.DispositionContested {
				continue
			}
			contests[d.FinalID] = &candidateContest{Reason: d.Reason, EvidenceIDs: d.EvidenceIDs}
			ids := slices.Clone(d.EvidenceIDs)
			for _, id := range d.EvidenceIDs {
				e := catalog[id]
				for _, n := range leadsRec.LeadFollowup.New {
					if t := catalog[n]; t.Path == e.Path && t.SHA256 == e.SHA256 && t.Start <= e.Start && e.End <= t.End {
						ids = addLim(ids, n)
					}
				}
			}
			contestIDs[d.FinalID] = ids
		}
	}
	if uInv.State != record.UpstreamAccepted && uInt.State != record.UpstreamAccepted {
		return result(domain.TaskSkippedPolicy, reasonDependency)
	}
	if r := s.begin(upstream); r != nil {
		return *r
	}
	s.noteUpstream(upstream...)
	chg := s.changeContext()
	if chg != nil {
		s.rec.ChangeContext = s.changeRef(chg)
		if !chg.Available() {
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimChangeUnavailable)
		}
	}
	// priors are the records whose evidence this record must carry
	// unchanged (record.CarriesUpstreamEvidence, checked before the record
	// is written); a read that serves exactly one of their excerpts is
	// recorded as that entry (noteExploration).
	var priors []record.Record
	if uInv.State == record.UpstreamAccepted {
		priors = append(priors, invRec)
	}
	if followed {
		priors = append(priors, leadsRec)
	}
	if uInt.State == record.UpstreamAccepted {
		priors = append(priors, intRec)
	}
	s.carried = map[string][]record.Excerpt{}
	for _, p := range priors {
		for _, e := range p.Evidence {
			s.carried[e.ID] = append(s.carried[e.ID], e)
		}
	}
	var candidates []record.Candidate
	var context []record.Excerpt
	seen := map[string]bool{}
	addEvidence := func(list []record.Excerpt) {
		for _, e := range list {
			if !seen[e.ID] {
				seen[e.ID] = true
				context = append(context, e)
			}
		}
	}
	if uInv.State == record.UpstreamAccepted {
		if followed {
			candidates = append(candidates, leadsRec.Candidates...)
		} else {
			candidates = append(candidates, invRec.Candidates...)
		}
		addEvidence(invRec.Evidence)
		if followed {
			addEvidence(leadsRec.Evidence)
		}
		if s.triage != "" {
			used := map[string]bool{}
			for _, c := range invRec.Candidates {
				for _, id := range c.ObservationIDs {
					used[id] = true
				}
			}
			for _, o := range invRec.Observations {
				if used[o.ID] {
					s.rec.Observations = append(s.rec.Observations, o)
				}
			}
		}
	}
	if uInt.State == record.UpstreamAccepted {
		candidates = append(candidates, intRec.Candidates...)
		addEvidence(intRec.Evidence)
		used := map[string]bool{}
		for _, c := range intRec.Candidates {
			for _, id := range c.ObservationIDs {
				used[id] = true
			}
		}
		for _, o := range intRec.Observations {
			if used[o.ID] {
				s.rec.Observations = append(s.rec.Observations, o)
			}
		}
	}
	contracts := []record.Contract{}
	if uDoc.State == record.UpstreamAccepted {
		contracts = nonNilList(docRec.Contracts)
		addEvidence(citedDocuments(docRec))
	}
	if err := s.attachDiagnosticCause(candidates); err != nil {
		return *s.fail(result(domain.TaskFailed, "review_instructions_invalid"))
	}
	all := candidates
	aside := s.notShippedCandidates(all, context)
	candidates = slices.DeleteFunc(slices.Clone(all), func(c record.Candidate) bool { return aside[c.ID] })
	s.rec.Candidates = nonNilList(all)
	if len(candidates) == 0 {
		s.setEvidence(context)
		s.rec.Verifications = []record.Verification{}
		if len(aside) == 0 {
			s.rec.Limitations = addLim(s.rec.Limitations, limNoCandidates)
			return s.finish()
		}
		for _, c := range all {
			s.rec.Verifications = append(s.rec.Verifications, unreviewed(c.ID, record.LimCandidateNotShipped))
		}
		s.rec.Limitations = addLim(s.rec.Limitations, record.LimCandidateNotShipped)
		return s.finish()
	}
	withText, err := s.withText(context)
	if err != nil {
		s.setEvidence(context)
		return *s.inputUnavailable()
	}
	plain := make([]CandidateText, len(candidates))
	cited := map[string]bool{}
	for i, c := range candidates {
		plain[i] = c.CandidateText
		for _, id := range c.Evidence {
			cited[id] = true
		}
	}
	var changed map[string]bool
	if s.j.PullRequest != nil {
		changed = make(map[string]bool, len(s.j.PullRequest.Changed))
		for _, p := range s.j.PullRequest.Changed {
			changed[p] = true
		}
	}
	// The expansion is measured against the cited excerpts only: a caller
	// inside an upstream unit that this request does not resend (a long
	// unit of another file) still travels, and one inside a unit it does
	// resend travels as a reference to that unit (requestExcerpts).
	// Removed lines are not in the snapshot: they anchor no expansion.
	anchors := slices.DeleteFunc(slices.Clone(withText), func(x record.Excerpt) bool { return !cited[x.ID] || x.Kind == record.KindRemoved })
	extra, lims, err := expandWithin(s.ctx, s.j.Snapshot, normalizedScope(s.j.Scope), anchors, plain, s.secretFiles(), changed,
		expansionCaps{count: s.limit().expansion, bytes: s.limit().expansionBytes})
	if err != nil {
		s.setEvidence(context)
		return *s.inputUnavailable()
	}
	// A contest's excerpts get their enclosing declarations too: a caller
	// window holds only the call's neighbourhood, and a guard further up the
	// caller can decide whether the contest holds.
	contested := map[string]bool{}
	for _, c := range candidates {
		for _, id := range contestIDs[c.ID] {
			contested[id] = true
		}
	}
	declared := slices.Clone(anchors)
	for _, x := range withText {
		if contested[x.ID] && !cited[x.ID] && x.Kind != record.KindRemoved {
			declared = append(declared, x)
		}
	}
	declarations, err := s.enclosingDeclarations(declared)
	if err != nil {
		s.setEvidence(context)
		return *s.inputUnavailable()
	}
	budget := s.limit().expansionBytes
	for _, x := range extra {
		budget -= record.JSONLen(x.Text)
	}
	linked, err := s.sourceCallContext(".", anchors, append(slices.Clone(anchors), extra...), s.limit().expansion-len(extra), budget)
	if err != nil {
		s.setEvidence(context)
		return *s.inputUnavailable()
	}
	if len(linked) != 0 {
		extra = append(extra, linked...)
		lims = slices.DeleteFunc(lims, func(lim string) bool {
			return lim == limExpansionGoOnly || lim == limDirectCalls || lim == limNoSymbol || lim == limNoCallers
		})
	}
	s.rec.Limitations = addLim(s.rec.Limitations, lims...)
	// A derived range with the ID of an excerpt an upstream record holds
	// (a declaration that is exactly a sent unit, a caller window that is
	// an upstream window) travels and is recorded as that upstream entry
	// (record.CarriesUpstreamEvidence).
	upstreamEvidence := catalogOf(withText)
	for _, list := range [][]record.Excerpt{extra, declarations} {
		for i := range list {
			if original, ok := upstreamEvidence[list[i].ID]; ok {
				list[i] = original
			}
		}
	}
	// The request must fit the request budget. The cited ranges come first,
	// then the declarations enclosing them, the expansion (callers, tests,
	// direct calls), the whole units of the cited files and the other small
	// upstream windows; contracts go first among the optional parts. Then
	// candidates are verified as a prefix (investigate before interpret) and
	// the rest stay unreviewed with a limitation. Every sent candidate keeps
	// all excerpts it cites.
	in := verifyInput{Observations: s.rec.Observations}
	in.Scope.Snapshot, in.Scope.Subject = s.j.Snapshot.Digest, s.subject()
	contract := s.verifyContractText() + s.subjectContract()
	if slices.ContainsFunc(candidates, func(c record.Candidate) bool { return contests[c.ID] != nil }) {
		contract += verifyContestContract
	}
	if len(s.j.TestEvidence) > 0 {
		contract += " Use an observed test to assess its cited assertion. State the code inference only; CODEYE reports the recorded outcome separately."
	}
	// A pull request's change context travels at the fullest level with
	// which every candidate still fits, else at the level with which the
	// most fit (none last): it never costs a candidate its verification.
	// The removed lines a candidate cites travel as its excerpts.
	pack := s.pack
	levels := []string{record.ChangeLevelNone}
	if chg.Available() {
		levels = []string{record.ChangeLevelMap, record.ChangeLevelFiles, record.ChangeLevelCounts, record.ChangeLevelNone}
	}
	var focus []string
	for _, e := range withText {
		if cited[e.ID] && e.Kind != record.KindRemoved && !slices.Contains(focus, e.Path) {
			focus = append(focus, e.Path)
		}
	}
	limsBefore := slices.Clone(s.rec.Limitations)
	var sent []record.Excerpt
	verified := 0
	fitted := false
	omitHashes := false
	var plan changePlan
	for _, level := range levels {
		s.rec.Limitations = slices.Clone(limsBefore)
		plan = s.planChange(chg, level, focus, nil, s.limit().changeBudget())
		if err := s.useChange(pack, plan); err != nil {
			s.setEvidence(context)
			return *s.inputUnavailable()
		}
		in.Scope.Change = plan.input
		instructions := s.instructions(contract)
		sent, verified, fitted, omitHashes = nil, 0, false, false
		for n := len(candidates); n >= 1 && !fitted; n-- {
			citedBy := map[string]bool{}
			for _, c := range candidates[:n] {
				for _, id := range append(slices.Clone(c.Evidence), contestIDs[c.ID]...) {
					citedBy[id] = true
				}
			}
			var ordered []record.Excerpt
			for _, e := range withText {
				if citedBy[e.ID] {
					ordered = append(ordered, e)
				}
			}
			keep := len(ordered)
			citedFiles := map[string]bool{}
			for _, e := range ordered {
				citedFiles[e.Path] = true
			}
			add := func(e record.Excerpt) {
				if !citedBy[e.ID] {
					ordered = append(ordered, e)
					citedBy[e.ID] = true
				}
			}
			for _, d := range declarations {
				if slices.ContainsFunc(ordered[:keep], func(x record.Excerpt) bool { return x.Path == d.Path && d.Start <= x.Start && x.End <= d.End }) {
					add(d)
				}
			}
			for _, e := range extra {
				add(e)
			}
			for _, e := range withText {
				if citedFiles[e.Path] && e.End-e.Start+1 > record.MaxCitedLines {
					add(e)
				}
			}
			for _, e := range withText {
				if e.End-e.Start+1 <= record.MaxCitedLines {
					add(e)
				}
			}
			ordered = containedRanges(ordered, cited)
			if len(ordered) > s.limit().verifyExcerpts {
				ordered = ordered[:max(keep, s.limit().verifyExcerpts)]
			}
			for _, variant := range []struct{ withContracts, omitHashes bool }{
				{true, false}, {false, false}, {true, true}, {false, true},
			} {
				x := in
				x.Contracts = []record.Contract{}
				var sentCandidates []record.Candidate
				sentCandidates, x.Observations, _ = requestObservations(candidates[:n], s.rec.Observations)
				x.Candidates = withContests(sentCandidates, contests)
				if variant.withContracts {
					x.Contracts = contracts
				}
				build := func(list []record.Excerpt) ([]byte, error) {
					y := x
					y.Scope.Excerpts, y.Scope.Limitations = list, s.rec.Limitations
					y.ObservedTests = observedTests(list, s.j.TestEvidence)
					if variant.omitHashes {
						y.Scope.Limitations = addLim(y.Scope.Limitations, limVerifyHashesOmitted)
					}
					return marshalVerifyInput(y, variant.omitHashes)
				}
				list, trimmed, err := s.fitExcerpts(instructions, keep, ordered, build)
				if errors.Is(err, errTooLarge) {
					continue
				}
				if err != nil {
					s.setEvidence(context)
					return s.inputFailure(err)
				}
				// The budget may have cut the unit a cited range lies in.
				list = containedRanges(list, cited)
				if trimmed {
					s.rec.Limitations = addLim(s.rec.Limitations, limInputTrimmed, limCallersOutside)
				}
				if !variant.withContracts && len(contracts) > 0 {
					s.rec.Limitations = addLim(s.rec.Limitations, limInputTrimmed, "contracts_outside_verify_input")
				}
				if variant.omitHashes {
					s.rec.Limitations = addLim(s.rec.Limitations, limVerifyHashesOmitted)
				}
				in, sent, verified, fitted = x, list, n, true
				omitHashes = variant.omitHashes
				break
			}
		}
		if plan.level == record.ChangeLevelNone || (fitted && verified == len(candidates)) {
			break
		}
	}
	if chg.Available() {
		s.recordChange(plan)
	}
	if !fitted {
		s.setEvidence(context)
		return *s.fail(result(domain.TaskFailed, reasonInputTooLarge))
	}
	if _, _, trimmed := requestObservations(candidates[:verified], s.rec.Observations); trimmed {
		s.rec.Limitations = addLim(s.rec.Limitations, limVerifyObservationsTrimmed)
	}
	in.Scope.Excerpts, in.Scope.Limitations = sent, s.rec.Limitations
	in.ObservedTests = observedTests(sent, s.j.TestEvidence)
	// The record keeps every candidate (its lineage) with the excerpts they
	// cite, plus what was sent.
	recorded := append([]record.Excerpt{}, sent...)
	have := catalogOf(sent)
	citedAside := map[string]bool{}
	for _, c := range all {
		if aside[c.ID] {
			for _, id := range c.Evidence {
				citedAside[id] = true
			}
		}
	}
	for _, e := range context {
		if _, ok := have[e.ID]; !ok && (cited[e.ID] || citedAside[e.ID]) {
			recorded = append(recorded, e)
		}
	}
	s.setEvidence(recorded)
	cite := newCiter(s.j.Snapshot.Digest, sent)
	cite.known = upstreamEvidence
	ids, rangeIDs := citableIDs(sent)
	budgetDropped := candidates[verified:]
	candidatesSent := candidates[:verified]
	if len(budgetDropped) > 0 {
		s.rec.Limitations = addLim(s.rec.Limitations, limVerifyBudget)
	}

	accepted := map[string]record.Verification{}
	pending := candidatesSent
	var repair *repairInput
	repaired, retried, proofRetried := false, false, false
	// Observation IDs are in the request but are not evidence; an entry that
	// cites one beside valid evidence may be trimmed (verifyEntry).
	observationIDs := map[string]bool{}
	for _, o := range s.rec.Observations {
		observationIDs[o.ID] = true
	}
	// hints are each candidate's own citations: a verdict citing a long
	// excerpt without a usable range stands for them after the repair.
	hints := map[string][]string{}
	for _, c := range candidatesSent {
		hints[c.ID] = c.Evidence
	}
	// held is the latest entry of each pending candidate whose faults are all
	// of form, with the index of its call: when the repair cannot be sent or
	// does not answer for it, the platform resolves that entry.
	type heldEntry struct {
		raw       []byte
		call      int
		recovered []string // what the client recovered from the call's answer
	}
	held := map[string]heldEntry{}
	callFailed := false
	for attempt := 1; attempt <= record.RoleMaxCalls && len(pending) > 0; attempt++ {
		if s.ctx.Err() != nil {
			return *s.fail(result(domain.TaskCancelled, "cancelled"))
		}
		x := in
		var pendingCandidates []record.Candidate
		pendingCandidates, x.Observations, _ = requestObservations(pending, s.rec.Observations)
		x.Candidates = withContests(pendingCandidates, contests)
		x.Repair = repair
		query, err := marshalVerifyInput(x, omitHashes)
		if err != nil {
			return *s.inputUnavailable()
		}
		text := s.instructions(contract)
		if repair != nil {
			text += withEnvelopeRepair(s.verifyRepairText(), repair.OutputErrors)
		}
		q := opencode.Request{Role: s.role, Scratch: s.j.Scratch, SnapshotDigest: s.j.Snapshot.Digest, Instructions: text, Input: query, ProtectedRoots: []string{s.j.Snapshot.SnapshotDir},
			Explore: s.exploreRequest()}
		size := len(opencode.Prompt(q))
		// A repair that does not fit the request budget or the call budget
		// is not sent; the verdicts accepted so far and the held entries
		// stand (output_repair_not_sent).
		if size > s.limit().request {
			if len(accepted)+len(held) == 0 {
				return *s.fail(result(domain.TaskFailed, reasonInputTooLarge))
			}
			s.rec.Limitations = addLim(s.rec.Limitations, limRepairNotSent)
			break
		}
		if r := s.reserveCall(); r != nil {
			if len(accepted)+len(held) == 0 || r.Status == domain.TaskCancelled || r.Reason == reasonCallCapExceeded {
				return *s.fail(*r)
			}
			s.rec.Limitations = addLim(s.rec.Limitations, limRepairNotSent)
			break
		}
		reply := s.h.Caller.Review(s.ctx, s.runner, q)
		s.rec.Limitations = noteVersion(s.rec.Limitations, reply)
		call := record.Call{Role: s.role, Model: reply.Model, Effort: reply.Effort, OutputCap: outputCapReached(reply), Version: reply.Version, PackID: s.pack.ID, PackVersion: s.pack.Version, PackDigest: s.pack.Digest,
			PackFiles: s.pack.Files, RequestDigest: reply.RequestDigest, RequestBytes: size, Usage: usage(reply.Usage), Attempt: attempt, OutputErrors: []string{}}
		noteProvider(&call, reply)
		// The ranges this task's reads served are sent lines of the task:
		// a verdict may cite them (also in a later call of the task).
		s.noteExploration(&call, reply)
		cite.add(s.explored)
		if reply.Reason != "" && reply.Reason != "model_output_invalid" {
			call.Outcome = reply.Reason
			if !record.ValidCode(call.Outcome) {
				call.Outcome = "model_unavailable"
			}
			s.rec.Calls = append(s.rec.Calls, call)
			if reply.Reason == opencode.ReasonExplorationSourceFailed {
				// As a request whose input could not be read.
				return *s.inputUnavailable()
			}
			if reply.WorkspaceProofMismatch() {
				if s.ctx.Err() != nil {
					return *s.fail(result(domain.TaskCancelled, "cancelled"))
				}
				if !proofRetried && attempt < record.RoleMaxCalls {
					proofRetried = true
					continue
				}
			}
			// A later call that fails (timeout, refusal) keeps the verdicts
			// already accepted and the held entries; the rest are quarantined
			// and the task ends incomplete. Cancellation still fails the
			// whole stage.
			if len(accepted)+len(held) == 0 || s.ctx.Err() != nil || call.Outcome == "cancelled" {
				return *s.fail(failure(reply))
			}
			callFailed = true
			break
		}
		want := map[string]bool{}
		for _, p := range pending {
			want[p.ID] = true
		}
		notJSON := reply.Reason != ""
		items, raws, outputErrs := map[string]verifyItem{}, map[string]json.RawMessage{}, []string{notJSONCode(reply)}
		if !notJSON {
			// The repair's answer is the last chance of its candidates.
			items, raws, outputErrs = parseVerificationItems(reply.Output, want, cite, observationIDs, s.limit().listText, repaired, hints)
		}
		got, itemErrs := map[string]record.Verification{}, map[string][]string{}
		issues := map[string][]verifyIssue{}
		all := addLim(nil, outputErrs...)
		for id, it := range items {
			if it.ok && verificationClaimsExecution(it.v) {
				it = verifyItem{errs: []string{"execution_claim"}}
			}
			all = addLim(all, it.errs...)
			if it.ok {
				got[id] = it.v
				if it.dropped {
					all = addLim(all, "evidence_id_dropped")
				}
				continue
			}
			itemErrs[id], issues[id] = it.errs, it.issues
			if it.resolvable {
				held[id] = heldEntry{raws[id], len(s.rec.Calls), reply.Recovered}
			} else {
				delete(held, id)
			}
		}
		call.Outcome, call.OutputErrors = callRejected, nonNil(all)
		if len(got) > 0 {
			call.Outcome = callAccepted
			// What the client recovered from the answer is kept with the
			// faults of its items (finish adds the limitation).
			call.OutputErrors = nonNil(addLim(slices.Clone(all), reply.Recovered...))
		}
		s.rec.Calls = append(s.rec.Calls, call)
		s.noteExecutionClaim(call)
		for id, v := range got {
			accepted[id] = v
			delete(held, id)
		}
		// A reply that is not JSON says nothing about the items: it gets one
		// retry of the same request (with the earlier item errors, if any)
		// and does not use up the repair of the rejected items.
		if notJSON {
			if retried {
				break
			}
			retried = true
		} else {
			if repaired {
				var next []record.Candidate
				for _, p := range pending {
					if _, ok := accepted[p.ID]; !ok {
						next = append(next, p)
					}
				}
				pending = next
				break
			}
			repaired = true
		}
		prior := map[string]repairItem{}
		if notJSON && repair != nil {
			for _, item := range repair.Candidates {
				prior[item.ID] = item
			}
		}
		var next []record.Candidate
		repair = &repairInput{OutputErrors: nonNil(outputErrs), Candidates: []repairItem{}, AcceptedIDs: ids, RangeRequired: rangeIDs}
		for _, p := range pending {
			if _, ok := accepted[p.ID]; ok {
				continue
			}
			next = append(next, p)
			item := repairItem{ID: p.ID, Errors: itemErrs[p.ID], Issues: issues[p.ID]}
			if len(item.Errors) == 0 {
				item = prior[p.ID]
				item.ID = p.ID
			}
			if len(item.Errors) == 0 {
				item.Errors = []string{"verification_missing"}
			}
			repair.Candidates = append(repair.Candidates, item)
		}
		pending = next
	}
	// The held entries of candidates still pending are resolved now that no
	// repair answers for them (verifyEntry with final); the call each came
	// from is then accepted.
	degraded := false
	for _, p := range pending {
		h, ok := held[p.ID]
		if !ok {
			continue
		}
		it := verifyEntry(h.raw, cite, observationIDs, s.limit().listText, true, hints[p.ID])
		if !it.ok || verificationClaimsExecution(it.v) {
			continue
		}
		accepted[p.ID], degraded = it.v, true
		c := &s.rec.Calls[h.call]
		c.Outcome = callAccepted
		c.OutputErrors = addLim(c.OutputErrors, h.recovered...)
		if it.dropped {
			c.OutputErrors = addLim(c.OutputErrors, "evidence_id_dropped")
		}
	}
	if degraded {
		pending = slices.DeleteFunc(pending, func(p record.Candidate) bool { _, ok := accepted[p.ID]; return ok })
	}
	if callFailed && len(pending) > 0 {
		s.rec.Limitations = addLim(s.rec.Limitations, "verification_call_failed")
	}
	if len(accepted) == 0 {
		return *s.fail(result(domain.TaskFailed, reasonOutputInvalid))
	}
	var citedIDs [][]string
	for _, v := range accepted {
		citedIDs = append(citedIDs, v.SupportingEvidence, v.Counterevidence)
	}
	s.rec.Evidence = withCited(s.rec.Evidence, textless(cite.used(citedIDs...)))
	s.rec.Verifications = make([]record.Verification, len(all))
	verdictCatalog := cite.catalog()
	sendIndex := -1
	for n, c := range all {
		if aside[c.ID] {
			s.rec.Verifications[n] = unreviewed(c.ID, record.LimCandidateNotShipped)
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimCandidateNotShipped)
			continue
		}
		sendIndex++
		i := sendIndex
		v, ok := accepted[c.ID]
		switch {
		case ok:
			if restatesDiagnostic(c, v, verdictCatalog, s.rec.Observations) {
				v = heldAtDiagnostic(v)
				s.rec.Limitations = addLim(s.rec.Limitations, record.LimSupportAtDiagnostic)
			}
		case i >= verified:
			v = unreviewed(c.ID, limVerifyBudget)
		default:
			v = unreviewed(c.ID, record.LimQuarantined)
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimQuarantined)
		}
		if slices.Contains(v.Limitations, record.LimReproductionRejected) {
			s.rec.Limitations = addLim(s.rec.Limitations, record.LimReproductionRejected)
		}
		for _, lim := range v.Limitations {
			if slices.Contains(verdictResolutions, lim) {
				s.rec.Limitations = addLim(s.rec.Limitations, lim, record.LimOutputDegraded)
			}
		}
		s.rec.Verifications[n] = v
	}
	if !record.CarriesUpstreamEvidence(s.rec, priors...) {
		// The report would set this record aside; fail it here instead.
		return *s.fail(result(domain.TaskFailed, reasonLineageMismatch))
	}
	res := s.finish()
	switch {
	case res.Status != domain.TaskSucceeded:
	case len(pending) > 0:
		res.Status, res.Reason = domain.TaskFailed, record.ReasonOutputIncomplete
	case len(budgetDropped) > 0:
		res.Status, res.Reason = domain.TaskFailed, record.ReasonInputIncomplete
	}
	return res
}

// restatesDiagnostic reports whether v supports a candidate that stands on
// tool diagnostics (origin triage or interpret) with no code or test range
// beyond its diagnostics' own lines: every supporting range holds the line
// of one of them. Such a verdict says only what the tool already said; the
// lines that show the harm (the use of the value, the caller, the assertion)
// are elsewhere. Only structured data decides: the candidate's observation
// IDs, the observations' paths and lines, the cited excerpts' paths and
// ranges. A candidate whose diagnostics carry no location is not judged.
func restatesDiagnostic(c record.Candidate, v record.Verification, catalog map[string]record.Excerpt, observations []record.ObservationRef) bool {
	if v.Verdict != record.VerdictSupported || (c.Origin != record.StageTriage && c.Origin != record.StageInterpret) {
		return false
	}
	type line struct {
		path string
		n    int
	}
	var lines []line
	for _, o := range observations {
		if o.Path != "" && o.StartLine > 0 && slices.Contains(c.ObservationIDs, o.ID) {
			lines = append(lines, line{o.Path, o.StartLine})
		}
	}
	if len(lines) == 0 {
		return false
	}
	for _, id := range v.SupportingEvidence {
		e, ok := catalog[id]
		if !ok || (e.Kind != "code" && e.Kind != "test") {
			continue
		}
		if !slices.ContainsFunc(lines, func(l line) bool { return l.path == e.Path && e.Start <= l.n && l.n <= e.End }) {
			return false
		}
	}
	return true
}

// heldAtDiagnostic is v recorded as inconclusive because it restates its
// candidate's diagnostics (restatesDiagnostic): the verdict, the lines it
// cites and its text stay as the model gave them, and an entry without an
// assumption gets the platform's statement of what is missing.
func heldAtDiagnostic(v record.Verification) record.Verification {
	v.Verdict = record.VerdictInconclusive
	v.Limitations = addLim(slices.Clone(v.Limitations), record.LimSupportAtDiagnostic)
	if len(v.UnresolvedAssumptions) == 0 {
		v.UnresolvedAssumptions = []string{heldAtDiagnosticAssumption}
	}
	return v
}

// heldAtDiagnosticAssumption is the platform's assumption of a verdict
// heldAtDiagnostic records without one of the model's.
const heldAtDiagnosticAssumption = "진단이 가리킨 줄 밖에서 잘못된 결과가 생기는 줄(값의 사용, 호출자, 단언)을 확인하지 못했다."

// containedRanges drops from list each cited range no candidate cites
// (exempt) whose enclosing excerpt list does not carry: an upstream
// strength's range inside a unit of a file no candidate cites, or one the
// budget cut the unit of. The record keeps a cited range only beside an
// excerpt it lies in (record checkCitedRanges).
func containedRanges(list []record.Excerpt, exempt map[string]bool) []record.Excerpt {
	return slices.DeleteFunc(slices.Clone(list), func(e record.Excerpt) bool {
		return e.Origin == record.OriginCited && !exempt[e.ID] && !slices.ContainsFunc(list, func(x record.Excerpt) bool {
			return (x.Origin != record.OriginCited || exempt[x.ID]) && x.ID != e.ID && x.Path == e.Path && x.SHA256 == e.SHA256 && x.Start <= e.Start && e.End <= x.End
		})
	})
}
