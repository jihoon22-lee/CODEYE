package report

import (
	"slices"
	"strconv"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// reviewRecord reports a record of the model review of an earlier release.
// No builder reads one any more (LimReviewRecordsNotRead).
func reviewRecord(mediaType string) bool {
	return slices.Contains([]string{record.MediaType, record.ScopeMediaType, explore.SessionLogMediaType}, mediaType)
}

// reviewRecordKey is the decoder key a published report names on the review
// records of one schema version its builder read.
func reviewRecordKey(schemaVersion string) DecoderKey {
	return DecoderKey{MediaType: record.MediaType, SchemaVersion: schemaVersion}
}

const ContractReviewSince = 12
const WorkflowReviewSince = 14
const WorkflowReadingSince = 15

// CitedLinesSince is the first builder that reads review records of schema
// 0.7 (record.SchemaVersionCitedLines): line-numbered requests, narrowed
// citations, a candidate's mechanism and the request budget's longer prose.
const CitedLinesSince = 20

// proseLimit is the longest model prose field a report of this builder
// version keeps.
func proseLimit(version string) int {
	if n, err := strconv.Atoi(version); err == nil && n >= CitedLinesSince {
		return record.MaxProseText
	}
	return record.LegacyProseText
}
