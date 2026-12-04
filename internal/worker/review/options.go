package review

import (
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// The review's comparison options (docs/REVIEW.md#조사-분리와-보충-후보):
// the attempt's caller decides them once per task; all off, every request,
// record and count is the one before the options existed.

// reviewOptions are the attempt's options: those of a caller that has them,
// none otherwise.
func (s *roleStage) reviewOptions() opencode.ReviewOptions {
	if c, ok := s.h.Caller.(OptionsCaller); ok {
		return c.ReviewOptions(s.j.Scratch)
	}
	return opencode.ReviewOptions{}
}

// optionNames are the names of the options on, sorted; nil when none is.
func (s *roleStage) optionNames() []string { return s.opts.Names() }

// counterKey is the call ledger's key of the exchange in progress.
func (s *roleStage) counterKey() string {
	if s.purpose != "" {
		return record.PurposeTask(s.task, s.purpose)
	}
	return s.task
}

// attachSupplements adds the supplementary instructions of the stage's role
// when review_supplements is on: the diagnostic cause to the interpretation
// and the triage, the snapshot answers to the verification and the triage,
// the contract comparison form to the contract follow-up. The whole-run
// investigation and the verification attach theirs once their inputs are
// known (attachDiagnosticCause, investigate).
func (s *roleStage) attachSupplements() error {
	if !s.opts.ReviewSupplements {
		return nil
	}
	var add []string
	switch s.role {
	case record.StageInterpret:
		add = []string{reviewpack.DiagnosticCauseFile}
	case record.StageTriage:
		add = []string{reviewpack.DiagnosticCauseFile, reviewpack.SnapshotAnswersFile}
	case record.StageVerify:
		add = []string{reviewpack.SnapshotAnswersFile}
	case record.StageContract:
		add = []string{reviewpack.ContractComparisonFile}
	}
	return s.attach(add...)
}

// attach adds option instructions to the stage's selection.
func (s *roleStage) attach(files ...string) error {
	for _, f := range files {
		sel, err := reviewpack.WithOption(s.pack, f)
		if err != nil {
			return err
		}
		s.pack = sel
	}
	return nil
}

// attachDiagnosticCause adds the diagnostic cause instruction to a
// verification whose candidates include a triage or interpretation
// candidate.
func (s *roleStage) attachDiagnosticCause(candidates []record.Candidate) error {
	if !s.opts.ReviewSupplements || !slices.ContainsFunc(candidates, func(c record.Candidate) bool {
		return strings.HasPrefix(c.ID, "triage_") || strings.HasPrefix(c.ID, "interpret_")
	}) {
		return nil
	}
	return s.attach(reviewpack.DiagnosticCauseFile)
}
