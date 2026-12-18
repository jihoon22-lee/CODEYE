package report

import (
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// SessionReviewDecoder validates the record of a direct review session
// (schema 0.10, docs/REVIEW.md#직접-검토-세션) attached to its own optional
// session task. This builder does not show the session's candidates yet
// (the recheck decides them): the record contributes its public
// limitations, among them record.LimDirectReviewNotShown, and no review
// result.
type SessionReviewDecoder struct{}

func (SessionReviewDecoder) Key() DecoderKey {
	return DecoderKey{MediaType: record.MediaType, SchemaVersion: record.SchemaVersionSession}
}

func (SessionReviewDecoder) Decode(ctx DecodeContext, art ArtifactRef, body []byte) (Contribution, error) {
	slot, ok := record.SessionTask(ctx.Task.Key)
	if !ok || art.Role != "other" || ctx.Task.Required {
		return Contribution{}, invalidf("session record attached to unexpected task or role")
	}
	r, err := record.Decode(body, record.Expect{Snapshot: ctx.Snapshot.ManifestDigest,
		RunID: ctx.RunID, AttemptID: ctx.AttemptID, Stage: record.StageSession, Lookup: ctx.Source.Lookup})
	if err != nil {
		return Contribution{}, err
	}
	if r.Session.Key != slot {
		return Contribution{}, invalidf("session record of another slot")
	}
	return Contribution{Limitations: r.PublicLimitations()}, nil
}

// directSessions reports a plan with direct review sessions.
func directSessions(states map[string]*taskState) bool {
	for k := range states {
		if _, ok := record.SessionTask(k); ok {
			return true
		}
	}
	return false
}
