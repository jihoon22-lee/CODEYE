package review

import (
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The recheck of static analysis results (docs/REVIEW.md#정적-분석-결과-다시-확인,
// A188). On the direct path with the recheck on (opencode.PathChoice.
// RecheckStatic), static slot k (review.recheck.oNNN) takes the k-th row the
// report would show first in the static analysis area, in severity order,
// then plan order, then observation ID, and rechecks it as a candidate is
// rechecked, with the static texts (reviewpack.ListRecheckStatic). Which
// rows are shown first is the report's own rule
// (report.StaticRowsShownFirst), read from the analyzer documents the report
// builder reads; the tool's diagnostic is never changed.

// staticRecheckItems reads every planned analyzer task's observations
// artifact and returns the rows the report shows first in recheck order,
// with the upstream entry of every analyzer task and the number of rows left
// out because the session's tools would refuse to read their file (the
// secrets screen withholds it, its path looks like a credential, or another
// gate of the read tool refuses it): no session could read it, so they are
// not rechecked and keep their place.
func (s *roleStage) staticRecheckItems() ([]recheckItem, []record.Upstream, int, error) {
	full := s.fullJob()
	plan, err := s.h.Static.Plan(s.ctx, full)
	if err != nil {
		return nil, nil, 0, err
	}
	withheld := 0
	// The read tool's own gates decide which files a session can read.
	src := s.newExploreSource()
	readable := map[string]bool{}
	canRead := func(p string) (bool, error) {
		if ok, seen := readable[p]; seen {
			return ok, nil
		}
		_, refused, err := src.Lines(p)
		if err != nil {
			return false, err
		}
		readable[p] = refused == ""
		return readable[p], nil
	}
	files := s.fullEntries()
	lookup := func(p string) (string, bool) { e, ok := files[p]; return e.SHA256, ok }
	// The configuration record the report grades with: the run records it
	// when the controller asks for the tool settings (analysis.Job.RawConfidence
	// carries that request), and it is a pure function of the snapshot. The
	// report makes it and reads it; this stage only passes it back.
	var tools report.StaticToolConfig
	if full.RawConfidence {
		tools = report.ReadStaticToolConfig(full.Snapshot, full.ToolOptions)
	}
	var items []recheckItem
	ups := []record.Upstream{}
	for _, t := range plan {
		if !record.AnalyzerTaskKey(t.Key) {
			continue
		}
		u := record.Upstream{Source: t.Key}
		rows, b, reason := s.staticRows(t.Key, report.StaticRecheckInput{TaskKey: t.Key, Lookup: lookup, Tools: tools, Settings: full.RepositorySettings})
		if reason != "" {
			u.State, u.Reason = record.UpstreamUnavailable, reason
			ups = append(ups, u)
			continue
		}
		u.State, u.SHA256 = record.UpstreamAccepted, digestOf(b)
		ups = append(ups, u)
		for _, r := range rows {
			ok, err := canRead(r.Path)
			if err != nil {
				return nil, nil, 0, err
			}
			if !ok {
				withheld++
				continue
			}
			items = append(items, recheckItem{id: r.ObservationID, task: t.Key, digest: u.SHA256, severity: r.Severity, tool: r.Tool, rule: r.RuleID,
				message: r.Message, path: r.Path, line: r.StartLine, order: len(items)})
		}
	}
	sortRecheckItems(items)
	return items, ups, withheld, nil
}

// staticRows decodes one analyzer task's observations artifact (the generic
// envelope, else a go vet 0.1 document, as readToolDoc reads them) and
// returns its rows shown first with the artifact's bytes.
func (s *roleStage) staticRows(key string, in report.StaticRecheckInput) ([]report.StaticRecheckRow, []byte, string) {
	if b, err := readBounded(obsdoc.ArtifactPath(s.j.Scratch, key), obsdoc.MaxBytes); err == nil {
		d, err := obsdoc.Decode(b, obsdoc.Expect{TaskKey: key, Snapshot: s.j.Snapshot.Digest, Lookup: in.Lookup})
		if err != nil {
			return nil, nil, reasonRecordInvalid
		}
		in.Succeeded = d.Outcome.TaskStatus == domain.TaskSucceeded
		return report.StaticRowsShownFirst(d, in), b, ""
	}
	if !pack.Owns(govet.HandlerName, key) {
		return nil, nil, reasonRecordMissing
	}
	b, err := readBounded(govet.ObservationsPath(s.j.Scratch, key), 8<<20)
	if err != nil {
		return nil, nil, reasonRecordMissing
	}
	var d govet.Document
	if domain.DecodeStrict(b, &d) != nil || d.SchemaVersion != govet.DocumentSchemaVersion || d.Kind != govet.DocumentKind || d.AnalyzerID != govet.AnalyzerID ||
		d.TaskKey != key || d.ManifestDigest != s.j.Snapshot.Digest || d.Observations == nil || len(d.Observations) != d.Parse.Observations {
		return nil, nil, reasonRecordInvalid
	}
	in.Succeeded = d.Outcome.TaskStatus == domain.TaskSucceeded
	return report.GoVetRowsShownFirst(d, in), b, ""
}
