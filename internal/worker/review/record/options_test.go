package record

import "testing"

// TC-859: the option fields of a record are checked for form and agreement:
// sorted known options, passes only on an accepted whole-run investigation
// with their option, counts matching the purpose calls, a limitation
// exactly when a pass ended without its result, a map only on an
// investigation with the option, and the purpose calls placed after the
// accepted first exchange, contiguous and bounded.
func TestOptionFieldsChecked(t *testing.T) {
	call := func(purpose, outcome string) Call { return Call{Purpose: purpose, Outcome: outcome} }
	base := func() Record {
		return Record{Stage: StageInvestigate, Outcome: OutcomeAccepted, ReviewOptions: []string{OptionInvestigationPerspectives, OptionInvestigationSplit},
			Calls: []Call{call("", OutcomeAccepted), call(ContractComparisonsPurpose, OutcomeAccepted), call(DefectPerspectivesPurpose, "rejected"), call(DefectPerspectivesPurpose, OutcomeAccepted)},
			Passes: []Pass{{Purpose: ContractComparisonsPurpose, State: PassAccepted, Calls: 1}, {Purpose: DefectPerspectivesPurpose, State: PassAccepted, Calls: 2, Returned: 2, Duplicates: 1, Kept: 1,
				Dropped: []DroppedCandidate{{Title: "same lines", Ranges: []CitedRange{{Path: "a.go", StartLine: 4, EndLine: 6, Narrowed: true}}, Matched: "c1"}}}},
			Candidates:  []Candidate{{ID: "c1"}},
			Limitations: []string{}}
	}
	if err := checkOptions(base()); err != nil {
		t.Fatal(err)
	}
	if err := checkPurposeCalls(base()); err != nil {
		t.Fatal(err)
	}
	// TC-864: a stage that failed or was cancelled after its passes keeps
	// them, its accepted calls then result_discarded, with the exchange in
	// progress as a pass without its result.
	failed := base()
	failed.Outcome, failed.Candidates = OutcomeFailed, nil
	failed.Calls = []Call{call("", OutcomeDiscarded), call(ContractComparisonsPurpose, OutcomeDiscarded), call(DefectPerspectivesPurpose, "cancelled")}
	failed.Passes = []Pass{failed.Passes[0], {Purpose: DefectPerspectivesPurpose, State: PassFailed, Reason: "cancelled", Calls: 1}}
	failed.Limitations = []string{PassLimitation(DefectPerspectivesPurpose)}
	if err := checkOptions(failed); err != nil {
		t.Fatal(err)
	}
	failed.Outcome = OutcomeAccepted
	if checkOptions(failed) == nil {
		t.Fatal("an accepted record with discarded calls")
	}
	bad := map[string]func(*Record){
		"unsorted options":        func(r *Record) { r.ReviewOptions = []string{OptionInvestigationSplit, OptionInvestigationPerspectives} },
		"unknown option":          func(r *Record) { r.ReviewOptions = []string{"faster"} },
		"pass without its option": func(r *Record) { r.ReviewOptions = []string{OptionInvestigationSplit} },
		"passes out of order":     func(r *Record) { r.Passes[0], r.Passes[1] = r.Passes[1], r.Passes[0] },
		"calls miscounted":        func(r *Record) { r.Passes[1].Calls = 1 },
		"kept more than returned": func(r *Record) { r.Passes[1].Kept = 2 },
		"failed pass, no limit": func(r *Record) {
			r.Passes[0] = Pass{Purpose: ContractComparisonsPurpose, State: PassFailed, Reason: "model_unavailable", Calls: 1}
			r.Calls[1].Outcome = "model_unavailable"
		},
		"quiet pass with a limit": func(r *Record) {
			r.Passes[0] = Pass{Purpose: ContractComparisonsPurpose, State: PassNotSent, Reason: PassNoContracts}
			r.Calls = slicesDel(r.Calls, 1)
			r.Limitations = []string{LimContractComparisonPassUnavailable}
		},
		"passes on a slice":        func(r *Record) { r.Slice = &SliceRef{Key: "s001"} },
		"map without its option":   func(r *Record) { r.RepositoryMap = &RepositoryMap{State: MapNotNeeded} },
		"trimmed without its code": func(r *Record) { r.SupplementTrimmed = 2 },
		"duplicate not recorded":   func(r *Record) { r.Passes[1].Dropped = nil },
		"dropped matches nothing": func(r *Record) {
			r.Passes[1].Dropped = []DroppedCandidate{{Title: "x", Ranges: r.Passes[1].Dropped[0].Ranges, Matched: "c9"}}
		},
		"dropped on a whole window": func(r *Record) {
			r.Passes[1].Dropped = []DroppedCandidate{{Title: "x", Ranges: []CitedRange{{Path: "a.go", StartLine: 1, EndLine: 40}}, Matched: "c1"}}
		},
		"out-of-place, no limit": func(r *Record) { r.OutOfPlaceComparisons = 2 },
		"out-of-place without split": func(r *Record) {
			r.ReviewOptions, r.Passes, r.Calls = []string{OptionInvestigationPerspectives}, r.Passes[1:], slicesDel(r.Calls, 1)
			r.OutOfPlaceComparisons = 1
			r.Limitations = []string{LimComparisonsOutOfPlace}
		},
	}
	for name, edit := range bad {
		r := base()
		r.Calls, r.Passes = append([]Call{}, r.Calls...), append([]Pass{}, r.Passes...)
		edit(&r)
		if checkOptions(r) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	seq := map[string][]Call{
		"purpose before the first exchange": {call(ContractComparisonsPurpose, OutcomeAccepted), call("", OutcomeAccepted)},
		"first exchange not accepted":       {call("", "rejected"), call(ContractComparisonsPurpose, OutcomeAccepted)},
		"three calls of a purpose":          {call("", OutcomeAccepted), call(DefectPerspectivesPurpose, "rejected"), call(DefectPerspectivesPurpose, "rejected"), call(DefectPerspectivesPurpose, OutcomeAccepted)},
		"purposes out of order":             {call("", OutcomeAccepted), call(DefectPerspectivesPurpose, OutcomeAccepted), call(ContractComparisonsPurpose, OutcomeAccepted)},
		"four first-exchange calls":         {call("", "rejected"), call("", "rejected"), call("", "rejected"), call("", OutcomeAccepted), call(ContractComparisonsPurpose, OutcomeAccepted)},
	}
	for name, calls := range seq {
		if checkPurposeCalls(Record{Calls: calls}) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	m := base()
	m.ReviewOptions = []string{OptionRepositoryMap}
	m.Passes, m.Calls = nil, []Call{call("", OutcomeAccepted)}
	m.RepositoryMap = &RepositoryMap{State: MapSent, Files: 3, Symbols: 4, Relations: 1, Bytes: 900}
	if err := checkOptions(m); err != nil {
		t.Fatal(err)
	}
	m.RepositoryMap = &RepositoryMap{State: MapNoRoom, Files: 3}
	if checkOptions(m) == nil {
		t.Fatal("a map not sent with files")
	}
}

func slicesDel(c []Call, i int) []Call { return append(append([]Call{}, c[:i]...), c[i+1:]...) }
