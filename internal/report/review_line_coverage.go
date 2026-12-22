package report

import (
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

const (
	LineCoverageSince     = 16
	lineBudgetExhausted   = "review_budget_exhausted"
	lineInputTrimmed      = "review_input_trimmed"
	lineReviewUnaccepted  = "requested_without_accepted_response"
	lineReviewUnconfirmed = "request_unconfirmed"
	lineNotRequested      = "not_requested"
	lineAccepted          = "accepted"
)

func (f LedgerFile) hasReason(reason string) bool {
	return slices.ContainsFunc(f.Remaining, func(r LedgerRange) bool { return r.Reason == reason })
}

func validateLedgerLines(l *ReviewLedger, x *rules) error {
	if l.Files == nil {
		for _, row := range l.Modules {
			if row.FilesRequested != nil || row.FilesAccepted != nil {
				return invalidf("ledger request counts lack file coverage")
			}
		}
		return nil
	}
	rows := map[string]*LedgerModule{}
	for _, row := range l.Modules {
		rows[row.ModuleID] = &LedgerModule{FilesAccepted: new(int)}
	}
	prev := ""
	for _, f := range l.Files {
		row := rows[f.ModuleID]
		if row == nil || domain.ValidateEvidencePath(f.Path) != nil || x.built() && x.sourceKind(f.Path) == "" || f.Path <= prev || f.Remaining == nil ||
			f.ReviewedLines < 0 || f.ReviewedLines > f.SentLines || f.SentLines > f.TotalLines || f.TotalLines > record.MaxSourceBytes ||
			(f.TotalLines == 0) != (f.Reason != "") ||
			(f.Reason != "" && !slices.Contains([]string{record.ScopeReasonWithheld, record.ScopeReasonNotSecretScanned, record.ScopeReasonUnreadable, record.ScopeReasonEmpty, record.ScopeReasonTooLarge}, f.Reason)) {
			return invalidf("review ledger file %s", f.Path)
		}
		prev = f.Path
		row.FilesEligible++
		if f.SentLines > 0 {
			row.FilesSentToModel++
			if f.SentLines < f.TotalLines {
				row.FilesTruncated++
			}
		}
		if f.ReviewedLines > 0 {
			(*row.FilesAccepted)++
		}
		end, missing, unverified := 0, 0, 0
		for _, r := range f.Remaining {
			if r.StartLine <= end || r.StartLine > r.EndLine || r.EndLine > f.TotalLines ||
				!slices.Contains([]string{lineReviewUnaccepted, lineReviewUnconfirmed, lineNotRequested, lineInputTrimmed, lineBudgetExhausted,
					record.ScopeReasonLineLimit, record.ScopeReasonSlotLimit, record.ScopeReasonBlankRange}, r.Reason) {
				return invalidf("review ledger range %s", f.Path)
			}
			end = r.EndLine
			missing += r.EndLine - r.StartLine + 1
			if r.Reason == lineReviewUnaccepted {
				unverified += r.EndLine - r.StartLine + 1
			}
		}
		if missing != f.TotalLines-f.ReviewedLines || unverified != f.SentLines-f.ReviewedLines {
			return invalidf("review ledger file %s lines do not add up", f.Path)
		}
		status := lineNotRequested
		switch {
		case f.ReviewedLines > 0:
			status = lineAccepted
		case f.SentLines > 0:
			status = lineReviewUnaccepted
		case f.hasReason(lineReviewUnconfirmed):
			status = lineReviewUnconfirmed
		}
		if f.Investigation != status {
			return invalidf("review ledger file %s request status differs from input", f.Path)
		}
	}
	for _, row := range l.Modules {
		got := rows[row.ModuleID]
		if got.FilesEligible != row.FilesEligible || got.FilesSentToModel != row.FilesSentToModel || got.FilesTruncated != row.FilesTruncated ||
			row.FilesRequested == nil || *row.FilesRequested != got.FilesSentToModel ||
			row.FilesAccepted == nil || *row.FilesAccepted != *got.FilesAccepted || row.FilesWithCompletedReview > *row.FilesAccepted {
			return invalidf("review ledger line counts do not match module %s", row.ModuleID)
		}
	}
	return nil
}
