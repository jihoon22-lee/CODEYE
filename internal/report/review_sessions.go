package report

import (
	"encoding/json"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// SessionReviewDecoder validates a record of the direct review path (schema
// 0.10, docs/REVIEW.md#직접-검토-세션): the record of a session on its own
// optional session task, or the record of a recheck on its recheck task.
// The record is kept for composeDirect, which turns the sessions'
// candidates and the rechecks' outcomes into findings and counts
// (review_direct.go). Records of both stages share the media type and
// schema version, so the task the record is attached to decides the stage
// it must name, as CitedReviewDecoder does for the excerpt path's roles.
type SessionReviewDecoder struct{}

func (SessionReviewDecoder) Key() DecoderKey {
	return DecoderKey{MediaType: record.MediaType, SchemaVersion: record.SchemaVersionSession}
}

func (SessionReviewDecoder) Decode(ctx DecodeContext, art ArtifactRef, body []byte) (Contribution, error) {
	if art.Role != "other" || ctx.Task.Required {
		return Contribution{}, invalidf("direct review record attached to unexpected task or role")
	}
	stage, slot := record.StageSession, ""
	if s, ok := record.SessionTask(ctx.Task.Key); ok {
		slot = s
	} else if s, ok := record.RecheckTask(ctx.Task.Key); ok {
		stage, slot = record.StageRecheck, s
	} else {
		return Contribution{}, invalidf("direct review record attached to unexpected task or role")
	}
	r, err := record.Decode(body, record.Expect{Snapshot: ctx.Snapshot.ManifestDigest,
		RunID: ctx.RunID, AttemptID: ctx.AttemptID, Stage: stage, Lookup: ctx.Source.Lookup})
	if err != nil {
		return Contribution{}, err
	}
	switch {
	case stage == record.StageSession && r.Session.Key != slot:
		return Contribution{}, invalidf("session record of another slot")
	case stage == record.StageRecheck && r.Recheck.Slot != slot:
		return Contribution{}, invalidf("recheck record of another slot")
	}
	// The worker of the builder before DirectReviewSince marked every
	// session record as not shown; this builder shows them, so the code
	// does not reach the report.
	lims := r.PublicLimitations()
	for i, l := range lims {
		if l == record.LimDirectReviewNotShown {
			lims = append(append([]string{}, lims[:i]...), lims[i+1:]...)
			break
		}
	}
	return Contribution{Review: &ReviewResult{Accepted: r.Accepted(), Record: &r}, Limitations: lims}, nil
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

// SessionLogDecoder reads the tool log of a direct review session or of a
// recheck (explore.SessionLogMediaType) attached to its task. The log is
// the only place that names the ranges a session's reads served and the
// files its searches showed: composeDirect binds it to its record by the
// SHA-256 the record names (SessionTools.LogSHA256) and reads the session
// coverage and the exposed files from it.
type SessionLogDecoder struct{}

func (SessionLogDecoder) Key() DecoderKey {
	return DecoderKey{MediaType: explore.SessionLogMediaType, SchemaVersion: explore.SessionLogSchema}
}

func (SessionLogDecoder) Decode(ctx DecodeContext, art ArtifactRef, body []byte) (Contribution, error) {
	_, session := record.SessionTask(ctx.Task.Key)
	_, recheck := record.RecheckTask(ctx.Task.Key)
	if !session && !recheck || art.Role != "other" || ctx.Task.Required {
		return Contribution{}, invalidf("session log attached to unexpected task or role")
	}
	var doc explore.SessionLog
	if err := json.Unmarshal(body, &doc); err != nil || doc.SchemaVersion != explore.SessionLogSchema || doc.Calls == nil ||
		(doc.Digest != "" && !hex64.MatchString(doc.Digest)) {
		return Contribution{}, invalidf("session log")
	}
	for _, c := range doc.Calls {
		if c.Refusal != "" {
			continue
		}
		// A served path must be a snapshot file: the coverage names it.
		if c.Tool == explore.ToolRead && c.Path != "" {
			if _, ok := ctx.Source.Lookup(c.Path); !ok || c.StartLine < 1 || c.EndLine < c.StartLine {
				return Contribution{}, invalidf("session log read outside the snapshot")
			}
		}
		for _, p := range c.HitPaths {
			if _, ok := ctx.Source.Lookup(p); !ok {
				return Contribution{}, invalidf("session log search outside the snapshot")
			}
		}
	}
	return Contribution{SessionLog: &SessionLogRef{Log: doc, SHA256: art.SHA256}}, nil
}

// SessionLogRef is a decoded tool log and the SHA-256 of its bytes.
type SessionLogRef struct {
	Log    explore.SessionLog
	SHA256 string
}
