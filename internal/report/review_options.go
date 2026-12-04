package report

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// The review's comparison options (docs/REPORT.md#조사-분리와-보충-후보): the
// report lists the options the attempt ran with and counts, from the
// decoded review records alone, what each did. A run without options has
// neither field, so its report is the one before them.

// ReviewOptionCounts counts what the comparison options did in the run.
type ReviewOptionCounts struct {
	Options []string `json:"options"`
	// Passes counts the whole-run investigation's purpose exchanges, one row
	// per purpose.
	Passes []PassCounts `json:"passes,omitempty"`
	// RepositoryMap counts the investigation requests that considered the
	// map.
	RepositoryMap *MapCounts `json:"repository_map,omitempty"`
	// Supplements counts the calls that carried each supplementary
	// instruction, the requests whose excerpts it displaced and the repair
	// items it named.
	Supplements *SupplementCounts `json:"supplements,omitempty"`
	// ComparisonsOutOfPlace counts the contract comparisons and contract
	// probes a split investigation's defect answers carried and the
	// platform left out (record.Record.OutOfPlaceComparisons).
	ComparisonsOutOfPlace int `json:"comparisons_out_of_place,omitempty"`
}

// PassCounts counts one purpose's exchanges.
type PassCounts struct {
	Purpose    string         `json:"purpose"`
	Sent       int            `json:"sent"`
	Accepted   int            `json:"accepted"`
	Rejected   int            `json:"rejected"`
	Failed     int            `json:"failed"`
	NotSent    map[string]int `json:"not_sent"`
	Calls      int            `json:"calls"`
	Returned   int            `json:"candidates_returned"`
	Duplicates int            `json:"duplicates_dropped"`
	Kept       int            `json:"candidates_kept"`
}

// MapCounts sums the repository maps of the run's investigation requests.
type MapCounts struct {
	Requests  int            `json:"requests"`
	States    map[string]int `json:"states"`
	Files     int            `json:"files"`
	Symbols   int            `json:"symbols"`
	Relations int            `json:"relations"`
	Bytes     int            `json:"bytes"`
	Hidden    int            `json:"hidden_files"`
	Trimmed   record.MapTrim `json:"trimmed"`
	Bounded   int            `json:"computation_bounded"`
}

// SupplementCounts counts the supplementary instructions.
type SupplementCounts struct {
	Calls           map[string]int `json:"calls"`
	TrimmedRequests int            `json:"trimmed_requests"`
	TrimmedExcerpts int            `json:"trimmed_excerpts"`
	ContractRepairs int            `json:"contract_repair_items"`
}

// supplementFiles are the supplementary instructions the report counts.
var supplementFiles = []string{reviewpack.ContractComparisonFile, reviewpack.DiagnosticCauseFile, reviewpack.LeadsConditionsFile, reviewpack.SnapshotAnswersFile}

// reviewOptionCounts counts the options from the run's decoded review
// records; nil when no record names an option.
func reviewOptionCounts(states map[string]*taskState) *ReviewOptionCounts {
	var recs []*record.Record
	for _, k := range slices.Sorted(maps.Keys(states)) {
		st := states[k]
		if st == nil || st.reviewResult == nil || st.reviewResult.Record == nil || st.lineageRejected {
			continue
		}
		recs = append(recs, st.reviewResult.Record)
	}
	var names []string
	for _, r := range recs {
		for _, o := range r.ReviewOptions {
			if !slices.Contains(names, o) {
				names = append(names, o)
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	out := &ReviewOptionCounts{Options: names}
	on := func(o string) bool { return slices.Contains(names, o) }
	passes := map[string]*PassCounts{}
	for _, p := range record.InvestigationPurposes {
		if (p == record.ContractComparisonsPurpose && on(record.OptionInvestigationSplit)) || (p == record.DefectPerspectivesPurpose && on(record.OptionInvestigationPerspectives)) {
			passes[p] = &PassCounts{Purpose: p, NotSent: map[string]int{}}
		}
	}
	var m *MapCounts
	if on(record.OptionRepositoryMap) {
		m = &MapCounts{States: map[string]int{}}
	}
	var sup *SupplementCounts
	if on(record.OptionReviewSupplements) {
		sup = &SupplementCounts{Calls: map[string]int{}}
	}
	for _, r := range recs {
		out.ComparisonsOutOfPlace += r.OutOfPlaceComparisons
		for _, p := range r.Passes {
			c := passes[p.Purpose]
			if c == nil {
				continue
			}
			c.Calls += p.Calls
			if p.Calls > 0 {
				c.Sent++
			}
			switch p.State {
			case record.PassAccepted:
				c.Accepted++
			case record.PassRejected:
				c.Rejected++
			case record.PassFailed:
				c.Failed++
			case record.PassNotSent:
				c.NotSent[p.Reason]++
			}
			c.Returned += p.Returned
			c.Duplicates += p.Duplicates
			c.Kept += p.Kept
		}
		if x := r.RepositoryMap; x != nil && m != nil {
			m.Requests++
			m.States[x.State]++
			m.Files += x.Files
			m.Symbols += x.Symbols
			m.Relations += x.Relations
			m.Bytes += x.Bytes
			m.Hidden += x.Hidden
			m.Trimmed.Symbols += x.Trimmed.Symbols
			m.Trimmed.Relations += x.Trimmed.Relations
			m.Trimmed.Files += x.Trimmed.Files
			if x.Bounded {
				m.Bounded++
			}
		}
		if sup != nil {
			for _, c := range r.Calls {
				for _, f := range c.PackFiles {
					if slices.Contains(supplementFiles, f) {
						sup.Calls[f]++
					}
				}
			}
			if r.SupplementTrimmed > 0 {
				sup.TrimmedRequests++
				sup.TrimmedExcerpts += r.SupplementTrimmed
			}
			sup.ContractRepairs += r.SupplementRepairItems
		}
	}
	for _, p := range record.InvestigationPurposes {
		if c := passes[p]; c != nil {
			out.Passes = append(out.Passes, *c)
		}
	}
	out.RepositoryMap, out.Supplements = m, sup
	return out
}

// validateReviewOptions checks the option fields of a report: the options
// are known and sorted, listed in coverage.ai_review and the code review
// section alike, and every count is non-negative with known reasons.
func validateReviewOptions(r Report) error {
	listed := r.Coverage.AIReview.ReviewOptions
	var x *ReviewOptionCounts
	if r.CodeReview != nil {
		x = r.CodeReview.ReviewOptions
	}
	switch {
	case listed == nil && x == nil:
		return nil
	case len(listed) == 0 || x == nil || !slices.Equal(listed, x.Options) || !slices.IsSorted(listed):
		return invalidf("review options are not listed alike in coverage.ai_review and code_review")
	}
	for i, o := range listed {
		if !slices.Contains(record.ReviewOptionNames, o) || (i > 0 && listed[i-1] == o) {
			return invalidf("unknown review option %q", o)
		}
	}
	for _, p := range x.Passes {
		if !slices.Contains(record.InvestigationPurposes, p.Purpose) || p.Sent < 0 || p.Accepted < 0 || p.Rejected < 0 || p.Failed < 0 || p.Calls < p.Sent ||
			p.Accepted+p.Rejected+p.Failed > p.Sent || p.Duplicates+p.Kept > p.Returned || p.NotSent == nil {
			return invalidf("review option pass counts of %q", p.Purpose)
		}
		for k, n := range p.NotSent {
			if !record.ValidCode(k) || n < 1 {
				return invalidf("review option pass reason %q", k)
			}
		}
	}
	if m := x.RepositoryMap; m != nil {
		total := 0
		for k, n := range m.States {
			if !slices.Contains([]string{record.MapSent, record.MapNotNeeded, record.MapNoRoom, record.MapFailed}, k) || n < 1 {
				return invalidf("repository map state %q", k)
			}
			total += n
		}
		if total != m.Requests || m.Files < 0 || m.Symbols < 0 || m.Relations < 0 || m.Bytes < 0 || m.Hidden < 0 || m.Bounded < 0 || m.Bounded > m.Requests {
			return invalidf("repository map counts")
		}
	}
	if x.ComparisonsOutOfPlace < 0 || (x.ComparisonsOutOfPlace > 0 && !slices.Contains(listed, record.OptionInvestigationSplit)) {
		return invalidf("out-of-place comparison count")
	}
	if s := x.Supplements; s != nil {
		for k, n := range s.Calls {
			if !slices.Contains(supplementFiles, k) || n < 1 {
				return invalidf("supplement %q", k)
			}
		}
		if s.TrimmedRequests < 0 || s.TrimmedExcerpts < s.TrimmedRequests || s.ContractRepairs < 0 {
			return invalidf("supplement counts")
		}
	}
	return nil
}

// reviewOptionParts render the options and their counts.
func reviewOptionParts(l Locale, x ReviewOptionCounts) []secPart {
	labels := make([]string, len(x.Options))
	for i, o := range x.Options {
		labels[i] = lab(l, "options.option", o)
	}
	out := []secPart{{Heading: l.Label("options.heading"), Paras: []string{l.Label("options.lead"), tf(l, "options.on", strings.Join(labels, ", "))}}}
	if len(x.Passes) > 0 {
		t := &secTable{Head: []string{l.Label("options.col.purpose"), l.Label("options.col.sent"), l.Label("options.col.accepted"), l.Label("options.col.rejected"),
			l.Label("options.col.failed"), l.Label("options.col.not_sent"), l.Label("options.col.calls"), l.Label("options.col.candidates")}}
		for _, p := range x.Passes {
			notSent := 0
			var reasons []string
			for _, k := range slices.Sorted(maps.Keys(p.NotSent)) {
				notSent += p.NotSent[k]
				reasons = append(reasons, lab(l, "options.not_sent", k))
			}
			ns := num(notSent)
			if len(reasons) > 0 {
				ns = txt(strconv.Itoa(notSent) + " (" + strings.Join(reasons, ", ") + ")")
			}
			cand := "—"
			if p.Purpose == record.DefectPerspectivesPurpose {
				cand = tf(l, "options.candidates", p.Returned, p.Duplicates, p.Kept)
			}
			t.Rows = append(t.Rows, []secCell{txt(lab(l, "call", p.Purpose)), num(p.Sent), num(p.Accepted), num(p.Rejected), num(p.Failed), ns, num(p.Calls), txt(cand)})
		}
		paras := []string{l.Label("options.passes_ceiling")}
		if x.ComparisonsOutOfPlace > 0 {
			paras = append(paras, tf(l, "options.out_of_place", x.ComparisonsOutOfPlace))
		}
		out = append(out, secPart{Heading: l.Label("options.passes"), Table: t, Paras: paras})
	}
	if m := x.RepositoryMap; m != nil {
		var states []string
		for _, k := range slices.Sorted(maps.Keys(m.States)) {
			states = append(states, lab(l, "options.map_state", k)+" "+strconv.Itoa(m.States[k]))
		}
		out = append(out, secPart{Heading: l.Label("options.map"), Paras: []string{
			tf(l, "options.map_requests", m.Requests, strings.Join(states, ", ")),
			tf(l, "options.map_content", m.Files, m.Symbols, m.Relations, m.Bytes, m.Hidden),
			tf(l, "options.map_trimmed", m.Trimmed.Symbols, m.Trimmed.Relations, m.Trimmed.Files, m.Bounded)}})
	}
	if s := x.Supplements; s != nil {
		var calls []string
		for _, k := range slices.Sorted(maps.Keys(s.Calls)) {
			calls = append(calls, k+" "+strconv.Itoa(s.Calls[k]))
		}
		if len(calls) == 0 {
			calls = []string{"—"}
		}
		out = append(out, secPart{Heading: l.Label("options.supplements"), Paras: []string{
			tf(l, "options.supplement_calls", strings.Join(calls, ", ")),
			tf(l, "options.supplement_trimmed", s.TrimmedRequests, s.TrimmedExcerpts, s.ContractRepairs)}})
	}
	return out
}
