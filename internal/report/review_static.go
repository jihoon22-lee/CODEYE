package report

import (
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The recheck of the static analysis rows the report shows first
// (docs/REPORT.md#정적-분석-결과-다시-확인, A188). On the direct path the
// worker rechecks each such row (StaticRowsShownFirst) in a static slot
// review.recheck.oNNN; the report binds each record to its row and places
// the row by the record's combined outcome alone: supported stays on the
// default list, refuted and inconclusive go to reference with their own
// reason, anything else leaves the row where it was. The tool's diagnostic
// is never changed or deleted: only the grade of the row's observations that
// were on the default list changes, and the row carries the recheck.

// StaticRecheckSince is the first builder that places static analysis rows
// by their recheck.
const StaticRecheckSince = 41

// StaticRecheckCounts count the static analysis rows the recheck could take
// and how each slot ended. Rows are the rows shown first that the recheck
// could read (record.Recheck.Candidates; at least the planned slots);
// Withheld the rows shown first left out because no session could read
// their file (record.Recheck.WithheldRows), which keep their place. Planned
// are the static slots that had a row (at most record.MaxRecheckSlots);
// Answered those that ended supported, refuted or inconclusive. The five
// outcome counts sum to Rows: NotRechecked are planned slots that ended
// without an answer or with a record that does not bind, NotRun the rows past
// the planned slots and the slots the time budget stopped before they
// started. RunsPlanned, RunsAnswered and RunsFailed are as in RecheckCounts.
type StaticRecheckCounts struct {
	Rows         int `json:"rows"`
	Withheld     int `json:"withheld"`
	Planned      int `json:"planned"`
	Answered     int `json:"answered"`
	Supported    int `json:"supported"`
	Refuted      int `json:"refuted"`
	Inconclusive int `json:"inconclusive"`
	NotRechecked int `json:"not_rechecked"`
	NotRun       int `json:"not_run"`
	RunsPlanned  int `json:"runs_planned"`
	RunsAnswered int `json:"runs_answered"`
	RunsFailed   int `json:"runs_failed"`
}

// composeStatic binds the static slots' records to the report's tool
// findings and counts them. A record binds when it targets an observation,
// its record_sha256 is the digest of the analyzer task's accepted
// observations artifact, the observation is one of that task's in this
// report and a static analysis diagnostic (not a secret or a measurement),
// and the tool finding holding it has no recheck yet. A run whose static
// slots all found no row gets no counts (nil). The finding
// then carries the recheck (recheckOf); gradeResults places it.
func composeStatic(r *Report, states map[string]*taskState, limits *stringSet, keys []string, sha func(string) string) *StaticRecheckCounts {
	obs := make(map[string]Observation, len(r.Observations))
	for _, o := range r.Observations {
		obs[o.ID] = o
	}
	owner := map[string]*Finding{}
	for i := range r.Findings {
		f := &r.Findings[i]
		if strings.HasPrefix(f.ID, "review_") {
			continue
		}
		for _, id := range f.ObservationIDs {
			owner[id] = f
		}
	}
	c := &StaticRecheckCounts{}
	for _, k := range keys {
		st := states[k]
		if st.facts.Status == string(domain.TaskSkippedPolicy) && deref(st.facts.Reason) == domain.ReasonNoStaticRecheckRow {
			continue
		}
		c.Planned++
		var rec *record.Record
		if !st.rejected && st.reviewResult != nil {
			rec = st.reviewResult.Record
		}
		if rec == nil {
			c.RunsPlanned += record.RecheckRuns
			if sessionDidNotRun(st.facts.Status) {
				c.NotRun++
			} else {
				c.NotRechecked++
			}
			continue
		}
		x := rec.Recheck
		c.Rows, c.Withheld = max(c.Rows, x.Candidates), max(c.Withheld, x.WithheldRows)
		t := x.Target
		o, held := obs[t.ObservationID]
		f := owner[t.ObservationID]
		up := states[t.Task]
		if t.Kind != record.RecheckTargetObservation || !held || o.TaskKey != t.Task || ObservationArea(o) != AreaStatic || o.Metric != nil || f == nil || f.Recheck != nil ||
			up == nil || up.rejected || up.decodedSHA[analysis.MediaObservations] != t.RecordSHA256 {
			limits.add(LimReviewLineage + ":" + k)
			st.lineageRejected = true
			c.RunsPlanned += record.RecheckRuns
			c.NotRechecked++
			continue
		}
		rc := recheckOf(f, rec, r.Inputs.SnapshotID, sha)
		f.Recheck = &rc
		switch rc.Outcome {
		case RecheckOutcomeSupported:
			c.Supported++
		case RecheckOutcomeRefuted:
			c.Refuted++
		case RecheckOutcomeInconclusive:
			c.Inconclusive++
		case RecheckOutcomeNotRun:
			c.NotRun++
		default:
			c.NotRechecked++
		}
		c.RunsPlanned += rc.RunsPlanned
		c.RunsAnswered += rc.RunsDone
		for _, run := range x.Runs {
			if run.Outcome == record.RunFailed {
				c.RunsFailed++
			}
		}
	}
	if c.Planned == 0 {
		// Every slot found no row: nothing was rechecked and no record
		// says how many rows were withheld.
		return nil
	}
	c.Rows = max(c.Rows, c.Planned)
	c.NotRun += c.Rows - c.Planned
	c.Answered = c.Supported + c.Refuted + c.Inconclusive
	return c
}

// staticPlacement is the reference reason a static row's recheck gives the
// row's observations that were on the default list: refuted and
// inconclusive move the row; every other outcome leaves it ("").
func staticPlacement(x *FindingRecheck) string {
	if x == nil {
		return ""
	}
	switch x.Outcome {
	case RecheckOutcomeRefuted:
		return RefRecheckRefuted
	case RecheckOutcomeInconclusive:
		return RefRecheckInconclusive
	}
	return ""
}

// placeStatic moves the rows a recheck refuted or left unconfirmed: each of
// the tool finding's observations on the default list takes the recheck's
// reason. An observation already reference keeps its reason (a row the
// report folds anyway stays folded for that reason).
func placeStatic(r *Report, ai map[string]bool) {
	at := make(map[string]int, len(r.Observations))
	for i, o := range r.Observations {
		at[o.ID] = i
	}
	for _, f := range r.Findings {
		code := staticPlacement(f.Recheck)
		if ai[f.ID] || code == "" {
			continue
		}
		for _, id := range f.ObservationIDs {
			if i, ok := at[id]; ok && !r.Observations[i].Suppressed && r.Observations[i].Reference == "" {
				r.Observations[i].Reference = code
			}
		}
	}
}

// validStaticGrade checks an observation graded by a static recheck: only
// from StaticRecheckSince, on a tool finding whose recheck gives that
// reason.
func validStaticGrade(r Report, o Observation, owner map[string]Finding) bool {
	f, ok := owner[o.ID]
	return builderAtLeast(r.Builder.Version, StaticRecheckSince) && ok && staticPlacement(f.Recheck) == o.Reference
}

// validStaticRecheck checks the static recheck counts against the tool
// findings that carry a recheck (static: outcome counts, runs).
func validStaticRecheck(r Report, ai map[string]bool) error {
	var o *StaticRecheckCounts
	if r.CodeReview != nil {
		o = r.CodeReview.StaticRecheck
	}
	byOutcome := map[string]int{}
	runsDone := 0
	for _, f := range r.Findings {
		if f.Recheck == nil || ai[f.ID] {
			continue
		}
		if o == nil {
			return invalidf("finding %s carries a recheck without a static recheck", f.ID)
		}
		byOutcome[f.Recheck.Outcome]++
		runsDone += f.Recheck.RunsDone
	}
	if o == nil {
		return nil
	}
	switch {
	case !builderAtLeast(r.Builder.Version, StaticRecheckSince) || r.CodeReview.Sessions == nil:
		return invalidf("code_review.static_recheck outside a builder %d direct review", StaticRecheckSince)
	case o.Supported != byOutcome[RecheckOutcomeSupported] || o.Refuted != byOutcome[RecheckOutcomeRefuted] || o.Inconclusive != byOutcome[RecheckOutcomeInconclusive] ||
		o.NotRechecked < byOutcome[RecheckOutcomeNotRechecked] || o.NotRun < byOutcome[RecheckOutcomeNotRun] ||
		o.Supported+o.Refuted+o.Inconclusive+o.NotRechecked+o.NotRun != o.Rows || o.Answered != o.Supported+o.Refuted+o.Inconclusive ||
		o.Planned > min(o.Rows, record.MaxRecheckSlots) || o.Answered > o.Planned || o.Withheld < 0 ||
		o.RunsAnswered != runsDone || o.RunsAnswered+o.RunsFailed > o.RunsPlanned:
		return invalidf("code_review.static_recheck counts are invalid")
	}
	return nil
}

// staticOwners maps each observation of a tool finding with a recheck to
// that finding.
func staticOwners(r Report, ai map[string]bool) map[string]Finding {
	out := map[string]Finding{}
	for _, f := range r.Findings {
		if f.Recheck == nil || ai[f.ID] {
			continue
		}
		for _, id := range f.ObservationIDs {
			out[id] = f
		}
	}
	return out
}

// staticRecheckSlot reports a static recheck task key.
func staticRecheckSlot(k string) bool {
	slot, ok := record.RecheckTask(k)
	return ok && record.StaticSlot(slot)
}
