package report

import (
	"encoding/json"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// SessionReviewDecoder validates the record of a direct review session
// (schema 0.10, docs/REVIEW.md#직접-검토-세션) attached to its own optional
// session task, and the record of a recheck attached to its recheck task. This builder does not show the session's candidates yet
// (the recheck decides them): the record contributes its public
// limitations, among them record.LimDirectReviewNotShown, and no review
// result.
type SessionReviewDecoder struct{}

func (SessionReviewDecoder) Key() DecoderKey {
	return DecoderKey{MediaType: record.MediaType, SchemaVersion: record.SchemaVersionSession}
}

func (SessionReviewDecoder) Decode(ctx DecodeContext, art ArtifactRef, body []byte) (Contribution, error) {
	if slot, ok := record.RecheckTask(ctx.Task.Key); ok {
		return recheckContribution(ctx, art, slot, body)
	}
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

// recheckContribution validates the record of a recheck
// (docs/REVIEW.md#후보-다시-확인) attached to its own optional recheck task.
// This builder does not show the outcome yet: the record contributes its
// public limitations only.
func recheckContribution(ctx DecodeContext, art ArtifactRef, slot string, body []byte) (Contribution, error) {
	if art.Role != "other" || ctx.Task.Required {
		return Contribution{}, invalidf("recheck record attached to unexpected task or role")
	}
	r, err := record.Decode(body, record.Expect{Snapshot: ctx.Snapshot.ManifestDigest,
		RunID: ctx.RunID, AttemptID: ctx.AttemptID, Stage: record.StageRecheck, Lookup: ctx.Source.Lookup})
	if err != nil {
		return Contribution{}, err
	}
	if r.Recheck.Slot != slot {
		return Contribution{}, invalidf("recheck record of another slot")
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

// SessionLogDecoder reads the tool log of a direct review session
// (explore.SessionLogMediaType) attached to its session task. This builder
// shows nothing of it; it checks that the log is the session task's and
// well formed, so the artifact is not reported unrecognized.
type SessionLogDecoder struct{}

func (SessionLogDecoder) Key() DecoderKey {
	return DecoderKey{MediaType: explore.SessionLogMediaType, SchemaVersion: explore.SessionLogSchema}
}

func (SessionLogDecoder) Decode(ctx DecodeContext, art ArtifactRef, body []byte) (Contribution, error) {
	if _, ok := record.SessionTask(ctx.Task.Key); !ok || art.Role != "other" || ctx.Task.Required {
		return Contribution{}, invalidf("session log attached to unexpected task or role")
	}
	var doc explore.SessionLog
	if err := json.Unmarshal(body, &doc); err != nil || doc.SchemaVersion != explore.SessionLogSchema || doc.Calls == nil ||
		(doc.Digest != "" && !hex64.MatchString(doc.Digest)) {
		return Contribution{}, invalidf("session log")
	}
	return Contribution{}, nil
}
