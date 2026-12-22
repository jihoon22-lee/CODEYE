package run

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// saveSourceExcerpts runs after the analyzers and review roles, so even a
// partial secret scan can withhold the files it reported. Excerpt availability
// does not change the recorded status of a tool or model task.
func (w *worker) saveSourceExcerpts(a *attempt, tasks []*taskRun) {
	files := map[string]source.Entry{}
	for _, e := range a.snapshot.Manifest.Entries {
		if e.Kind == "file" && e.ExcludedReason == "" {
			files[e.Path] = e
		}
	}
	lookup := func(p string) (string, bool) { e, ok := files[p]; return e.SHA256, ok }
	g := excerptGroups{ends: map[excerptRequest]int{}}
	withheld := map[string]bool{}
	var scope domain.Scope
	if len(a.job.Scope) > 0 {
		_ = json.Unmarshal(a.job.Scope, &scope)
	}
	var host *taskRun
	for _, task := range tasks {
		if !task.started || a.ctx.Err() != nil {
			continue
		}
		for _, art := range task.result.Artifacts {
			switch art.MediaType {
			case analysis.MediaObservations:
				body := readExcerptInput(art.Path, obsdoc.MaxBytes)
				if len(body) == 0 {
					continue
				}
				var group []excerptRequest
				for _, key := range diagnosticAnchors(body, task.spec.Key, a.snapshot.Digest, lookup, withheld, scope) {
					group = append(group, excerptRequest{Key: key})
				}
				if len(group) > 0 {
					g.diagnostics = append(g.diagnostics, group)
				}
			case stagedoc.MediaType:
				// A stage that did not finish has its record too.
				d, err := stagedoc.Decode(readExcerptInput(art.Path, stagedoc.MaxBytes), stagedoc.Expect{RunID: a.job.Attempt.RunID, AttemptID: a.job.Attempt.ID,
					Snapshot: a.snapshot.Digest, TaskKey: task.spec.Key})
				if err != nil {
					continue
				}
				if part, err := stagedoc.ReadPart(d.Result); err == nil {
					g.addStage(part, lookup)
				}
			case record.MediaType:
				if task.status != domain.TaskSucceeded {
					continue
				}
				_, slice, _ := record.SliceTask(task.spec.Key)
				if _, slot, triage := record.TriageTask(task.spec.Key); triage {
					slice = slot
				}
				body := readExcerptInput(art.Path, record.MaxBytes)
				rec, err := record.Decode(body, record.Expect{RunID: a.job.Attempt.RunID, AttemptID: a.job.Attempt.ID,
					Snapshot: a.snapshot.Digest, Slice: slice, Lookup: lookup})
				if err != nil || !rec.Accepted() {
					continue
				}
				if rec.Session != nil || rec.Recheck != nil {
					g.addDirect(rec, lookup)
					continue
				}
				g.addRecord(rec, task.spec.Key == "review.investigate")
			}
		}
		if host == nil && task.status.Terminal() && len(task.manifest.Artifacts) > 0 {
			host = task
		}
	}
	if host == nil || g.empty() {
		return
	}
	root, err := os.OpenRoot(a.snapshot.SnapshotDir)
	if err != nil {
		return
	}
	defer root.Close()

	wide := slices.Contains(a.job.SourceExcerptEditions, sourceexcerpt.WideVersion)
	omissions := slices.Contains(a.job.SourceExcerptEditions, sourceexcerpt.OmittedVersion)
	doc := g.collect(a.job.Attempt.RunID, a.job.Attempt.ID, a.snapshot.Digest, files, withheld, snapshotReader{root, omissions}, func() bool { return a.ctx.Err() != nil }, wide, omissions)
	if len(doc.Items)+len(doc.Omitted) == 0 || a.ctx.Err() != nil {
		return
	}
	body, err := sourceexcerpt.Encode(doc)
	if err != nil || len(body) > sourceexcerpt.MaxBytes {
		return
	}
	p := filepath.Join(a.scratch, "source-excerpts.json")
	if err := os.WriteFile(p, body, 0600); err != nil {
		return
	}
	id, err := w.upload(a, p, nodeproto.RoleOther, sourceexcerpt.MediaType)
	if err == nil {
		host.manifest.Artifacts = append(host.manifest.Artifacts, analysis.ManifestArtifact{
			ArtifactID: id, Role: nodeproto.RoleOther, MediaType: sourceexcerpt.MediaType,
			SHA256: domain.Digest(body), SizeBytes: int64(len(body)),
		})
	}
}

// excerptRequest is one window to read: a model citation (the range from
// its first line to the longest end among citations sharing that start) or
// the context of a tool diagnostic.
type excerptRequest struct {
	sourceexcerpt.Key
	model, document bool
}

// excerptGroups holds an attempt's requests by kind, one group per record or
// observation document. findings are the citations of candidates and
// verifications (what a report finding shows), cited every other citation
// of model output, workflow the read-change-test triple of the whole
// investigation.
type excerptGroups struct {
	findings, cited, workflow, diagnostics [][]excerptRequest
	ends                                   map[excerptRequest]int
}

func (g *excerptGroups) model(evidence []record.Excerpt) []excerptRequest {
	var keys []excerptRequest
	for _, e := range evidence {
		req := excerptRequest{Key: sourceexcerpt.Key{Path: e.Path, SHA256: e.SHA256, Line: e.Start}, model: true, document: e.Kind == "document"}
		keys = append(keys, req)
		g.ends[req] = max(g.ends[req], e.End)
	}
	return keys
}

func (g *excerptGroups) addRecord(rec record.Record, investigate bool) {
	findings := rec.FindingEvidence()
	if keys := g.model(findings); len(keys) > 0 {
		g.findings = append(g.findings, keys)
	}
	// The other citations only: a finding citation the budget refused
	// waits for the findings' own later pass, not the other class's share.
	other := slices.DeleteFunc(rec.CitedEvidence(), func(e record.Excerpt) bool {
		return slices.ContainsFunc(findings, func(f record.Excerpt) bool { return f.ID == e.ID })
	})
	if keys := g.model(other); len(keys) > 0 {
		g.cited = append(g.cited, keys)
	}
	if investigate && rec.WorkflowReading != nil {
		g.workflow = append(g.workflow, g.model(rec.WorkflowReadingEvidence()))
	}
}

// addDirect asks for the windows a direct review finding shows
// (docs/REPORT.md#직접-검토): the locations of an accepted session's
// candidates and the code a refuting recheck cited.
func (g *excerptGroups) addDirect(rec record.Record, lookup func(string) (string, bool)) {
	var evidence []record.Excerpt
	if s := rec.Session; s != nil {
		for _, c := range s.Candidates {
			locs := c.Locations
			if f := s.CandidateFinding(c); f != nil {
				locs = f.Locations
			}
			for _, l := range locs {
				if sha, ok := lookup(l.Path); ok {
					evidence = append(evidence, record.Excerpt{Path: l.Path, SHA256: sha, Start: l.StartLine, End: l.EndLine,
						Kind: cmp.Or(record.SourceKind(l.Path), "document")})
				}
			}
		}
	}
	if rec.Recheck != nil {
		evidence = append(evidence, rec.Evidence...)
	}
	if keys := g.model(evidence); len(keys) > 0 {
		g.findings = append(g.findings, keys)
	}
}

// addStage asks for the lines a stage's problems, and what the recheck said
// of them, point at.
func (g *excerptGroups) addStage(part stagedoc.Part, lookup func(string) (string, bool)) {
	var keys []excerptRequest
	for _, e := range slices.Concat(part.Lists["problems"], part.Lists["verdicts"]) {
		places, _ := e["locations"].([]any)
		for _, x := range places {
			text, _ := x.(string)
			at, ok := guide.ParsePlace(text)
			if !ok {
				continue
			}
			sha, ok := lookup(at.Path)
			if !ok {
				continue
			}
			req := excerptRequest{Key: sourceexcerpt.Key{Path: at.Path, SHA256: sha, Line: at.Start}, model: true, document: stagedoc.DocumentPath(at.Path)}
			keys = append(keys, req)
			g.ends[req] = max(g.ends[req], at.End)
		}
	}
	if len(keys) > 0 {
		g.findings = append(g.findings, keys)
	}
}

func (g excerptGroups) empty() bool {
	return len(g.findings)+len(g.cited)+len(g.workflow)+len(g.diagnostics) == 0
}

// excerptReader reads windows of a snapshot file (snapshotReader in a run).
type excerptReader interface {
	// Range returns "" or why no window (sourceexcerpt.ReadRangeWhy).
	Range(entry source.Entry, start, end int) (sourceexcerpt.Excerpt, string)
	DocumentRange(entry source.Entry, start, end int) (sourceexcerpt.Excerpt, bool)
	Diagnostic(entry source.Entry, anchor int) (sourceexcerpt.Excerpt, bool)
}

// snapshotReader reads a run's snapshot. placeholders is whether the
// controller reads sourceexcerpt.OmittedVersion, whose bundle check accepts
// the excerpt screen's placeholder exception (sourceexcerpt.ReadWhy).
type snapshotReader struct {
	root         *os.Root
	placeholders bool
}

func (r snapshotReader) Range(e source.Entry, start, end int) (sourceexcerpt.Excerpt, string) {
	return sourceexcerpt.ReadRangeWhy(r.root, e, start, end, r.placeholders)
}

func (r snapshotReader) DocumentRange(e source.Entry, start, end int) (sourceexcerpt.Excerpt, bool) {
	return sourceexcerpt.ReadDocumentRangeWith(r.root, e, start, end, r.placeholders)
}

func (r snapshotReader) Diagnostic(e source.Entry, anchor int) (sourceexcerpt.Excerpt, bool) {
	x, why := sourceexcerpt.ReadWhy(r.root, e, anchor, r.placeholders)
	return x, why == ""
}

// Byte floors of the excerpt bundle (sourceexcerpt.MaxBytes in all): what
// the finding citations, the read-change-test triple and the other model
// citations must leave for the classes after them. A window is at most about
// 2 KB (1,800 bytes of text plus path and bounds), so the triple's floor
// holds three of them, the other citations' about 15 and the diagnostics'
// about 30 (more of their 9-line windows, which are usually smaller).
const (
	excerptFloorWorkflow    = 8 << 10
	excerptFloorCited       = 32 << 10
	excerptFloorDiagnostics = 64 << 10
	// excerptOmissionRoom is held back from the windows for the omissions
	// list of sourceexcerpt.OmittedVersion: about 50 entries.
	excerptOmissionRoom = 8 << 10
)

// collect reads the windows in the order they get room: the citations of
// report findings first, the workflow triple, the other model citations,
// tool diagnostics, then whatever was refused or not reached. Each class may
// spend the bytes left minus the floors of the classes after it, so no class
// is starved to nothing by an earlier one, and bytes a class leaves unused
// flow to the next. Item counts are bounded too: half the cap for finding
// citations, three more for the triple, 64 more for other citations. Each
// pass takes one request of every group in turn, so one large record cannot
// crowd out another. A window the byte budget refused is not marked done: a
// later pass with more room may still take it. wide is whether the
// controller reads sourceexcerpt.WideVersion (nodeproto.Job): only then may
// a bundle hold more than sourceexcerpt.NarrowMaxItems windows, and only such
// a bundle is written as that edition. omissions is whether it reads
// sourceexcerpt.OmittedVersion: then a finding citation left without a window
// for the credential screen or the caps is listed with that reason, and only
// a bundle with such a list is written as that edition.
func (g excerptGroups) collect(run, attempt, snapshot string, files map[string]source.Entry, withheld map[string]bool, read excerptReader, stopped func() bool, wide, omissions bool) sourceexcerpt.Document {
	doc := sourceexcerpt.Document{SchemaVersion: sourceexcerpt.Version, RunID: run,
		AttemptID: attempt, Snapshot: snapshot, Items: []sourceexcerpt.Item{}}
	capItems := sourceexcerpt.NarrowMaxItems
	if wide || omissions {
		capItems = sourceexcerpt.MaxItems
	}
	budget := newSourceExcerptBudget(doc)
	if omissions {
		budget -= excerptOmissionRoom
	}
	done := map[excerptRequest]bool{}
	// Why a finding citation has no window yet: the credential screen, or
	// the caps when it was readable (both cleared once it is stored).
	why := map[excerptRequest]string{}
	windows := map[sourceexcerpt.WindowKey]bool{}
	documents := false
	floor := 0
	addItem := func(item sourceexcerpt.Item) bool {
		bounds := item.WindowKey()
		if windows[bounds] {
			return true
		}
		if !budget.admit(item, len(doc.Items) > 0, floor) {
			return false
		}
		windows[bounds] = true
		doc.Items = append(doc.Items, item)
		documents = documents || item.Kind == sourceexcerpt.DocumentKind
		return true
	}
	add := func(groups [][]excerptRequest, limit, reserve int) {
		floor = reserve
		if len(doc.Items) >= limit {
			return
		}
		remaining := max(0, limit-len(doc.Items)) * 2
		for i := 0; i < sourceexcerpt.MaxItems && !stopped(); i++ {
			active := false
			for _, group := range groups {
				if i >= len(group) {
					continue
				}
				active = true
				req := group[i]
				if done[req] || withheld[req.Path] {
					continue
				}
				done[req] = true
				entry, ok := files[req.Path]
				if !ok || entry.SHA256 != req.SHA256 {
					continue
				}
				remaining--
				item := sourceexcerpt.Item{Path: req.Path, SHA256: req.SHA256, Anchor: req.Line}
				stored, refused := false, false
				if req.model {
					end := g.ends[req]
					if req.document {
						if item.Excerpt, ok = read.DocumentRange(entry, req.Line, end); ok {
							if !item.Excerpt.ValidCitation(req.Line, end) {
								item.Kind = sourceexcerpt.DocumentKind
							}
							stored = addItem(item)
							refused = !stored
						}
					}
					if !stored {
						item.Kind = ""
						var reason string
						if item.Excerpt, reason = read.Range(entry, req.Line, end); reason == "" {
							stored = addItem(item)
							refused = !stored
						} else if reason == sourceexcerpt.OmitCredentialScreen {
							why[req] = reason
						}
					}
				} else if item.Excerpt, ok = read.Diagnostic(entry, req.Line); ok {
					stored = addItem(item)
					refused = !stored
				}
				if refused {
					// Only the budget said no: a later pass may have room.
					done[req] = false
					why[req] = sourceexcerpt.OmitBundleLimit
				}
				if stored {
					delete(why, req)
				}
				if len(doc.Items) == limit || remaining == 0 {
					return
				}
			}
			if !active {
				return
			}
		}
	}
	add(g.findings, capItems/2, excerptFloorWorkflow+excerptFloorCited+excerptFloorDiagnostics)
	add(g.workflow, min(capItems, len(doc.Items)+3), excerptFloorCited+excerptFloorDiagnostics)
	add(g.cited, min(capItems, len(doc.Items)+sourceexcerpt.NarrowMaxItems/2), excerptFloorDiagnostics)
	add(g.diagnostics, capItems, 0)
	add(g.findings, capItems, 0)
	add(g.workflow, capItems, 0)
	add(g.cited, capItems, 0)
	add(g.diagnostics, capItems, 0)
	if omissions {
		budget += excerptOmissionRoom
		doc.Omitted = g.omitted(doc.Items, why, done, files, withheld, int(budget))
	}
	switch {
	case len(doc.Omitted) > 0:
		doc.SchemaVersion = sourceexcerpt.OmittedVersion
	case len(doc.Items) > sourceexcerpt.NarrowMaxItems:
		doc.SchemaVersion = sourceexcerpt.WideVersion
	case documents:
		doc.SchemaVersion = sourceexcerpt.DocumentVersion
	}
	return doc
}

// omitted lists the finding citations without a window, in the order the
// windows were requested, as far as the bytes left allow. A citation never
// reached because the window cap was full has the caps as its reason too.
func (g excerptGroups) omitted(items []sourceexcerpt.Item, why map[excerptRequest]string, done map[excerptRequest]bool, files map[string]source.Entry, withheld map[string]bool, room int) []sourceexcerpt.Omission {
	// A window at the same first line (another citation's) serves the
	// citation in the report, so it is no omission.
	stored := map[sourceexcerpt.Key]bool{}
	for _, item := range items {
		stored[item.Key()] = true
	}
	var out []sourceexcerpt.Omission
	room -= len(`,"omitted":[]`)
	for i := 0; i < sourceexcerpt.MaxItems; i++ {
		active := false
		for _, group := range g.findings {
			if i >= len(group) {
				continue
			}
			active = true
			req := group[i]
			reason, ok := why[req]
			if !ok && !done[req] {
				reason, ok = sourceexcerpt.OmitBundleLimit, true
			}
			if !ok || stored[req.Key] || withheld[req.Path] || files[req.Path].SHA256 != req.SHA256 {
				continue
			}
			o := sourceexcerpt.Omission{Path: req.Path, SHA256: req.SHA256, Anchor: req.Line, Reason: reason}
			body, err := json.Marshal(o)
			need := len(body)
			if len(out) > 0 {
				need++
			}
			if err != nil || need > room || len(out) == sourceexcerpt.MaxItems || !sourceexcerpt.SafePath(req.Path) {
				continue
			}
			room -= need
			stored[req.Key] = true
			out = append(out, o)
		}
		if !active {
			break
		}
	}
	return out
}

// Keep the bundle within its existing byte cap even when source paths or
// complete document citations take more room. JSON array separators and
// item bytes are the only growth. Both active editions have equal length.
type sourceExcerptBudget int

func newSourceExcerptBudget(doc sourceexcerpt.Document) sourceExcerptBudget {
	body, _ := sourceexcerpt.Encode(doc) // The empty header has no failing JSON field type.
	return sourceExcerptBudget(sourceexcerpt.MaxBytes - len(body))
}

// admit takes item when it fits and leaves at least floor bytes.
func (b *sourceExcerptBudget) admit(item sourceexcerpt.Item, comma bool, floor int) bool {
	body, err := json.Marshal(item)
	need := len(body)
	if comma {
		need++
	}
	if err != nil || need > int(*b)-floor {
		return false
	}
	*b -= sourceExcerptBudget(need)
	return true
}

func diagnosticAnchors(body []byte, task, snapshot string, lookup func(string) (string, bool), withheld map[string]bool, scope domain.Scope) []sourceexcerpt.Key {
	if d, err := obsdoc.Decode(body, obsdoc.Expect{TaskKey: task, Snapshot: snapshot, Lookup: lookup}); err == nil {
		if d.Analyzer.IsSecrets() {
			// Files kept from the model without an observation (public
			// values, A158) are withheld here too.
			for _, p := range d.WithheldFromModel {
				withheld[p] = true
			}
			for _, o := range d.Observations {
				if o.Path != nil {
					withheld[*o.Path] = true
				}
				if o.Location != nil {
					withheld[o.Location.Path] = true
				}
			}
			return nil
		}
		if d.Analyzer.Purpose == obsdoc.PurposeMetrics {
			return metricAnchors(d.Observations)
		}
		var keys []sourceexcerpt.Key
		for _, o := range d.Observations {
			if l := o.Location; l != nil && !o.Suppressed {
				keys = append(keys, sourceexcerpt.Key{Path: l.Path, SHA256: l.BlobSHA256, Line: l.StartLine})
			}
		}
		if d.Analyzer.ID == "cpp.cppcheck" || d.Analyzer.ID == "cpp.clang_tidy" {
			for _, o := range d.Observations {
				if o.Suppressed {
					continue
				}
				for _, related := range o.Related {
					if l := related.Location; l != nil && pack.PathInScope(l.Path, scope) {
						keys = append(keys, sourceexcerpt.Key{Path: l.Path, SHA256: l.BlobSHA256, Line: l.StartLine})
					}
				}
			}
		}
		return slices.Compact(keys)
	}
	if !strings.HasPrefix(task, "go-vet") {
		return nil
	}
	var d govet.Document
	if json.Unmarshal(body, &d) != nil || d.Kind != govet.DocumentKind || d.TaskKey != task || d.ManifestDigest != snapshot {
		return nil
	}
	var keys []sourceexcerpt.Key
	for _, o := range d.Observations {
		if l := o.Location; l != nil {
			keys = append(keys, sourceexcerpt.Key{Path: l.Path, SHA256: l.BlobSHA256, Line: l.StartLine})
		}
	}
	return slices.Compact(keys)
}

func metricAnchors(observations []obsdoc.Observation) []sourceexcerpt.Key {
	observations = slices.Clone(observations)
	sort.SliceStable(observations, func(i, j int) bool {
		return observations[i].Metric.Value > observations[j].Metric.Value
	})
	seen := map[sourceexcerpt.Key]bool{}
	var out []sourceexcerpt.Key
	add := func(l *obsdoc.Location) {
		if l == nil || len(out) >= 8 {
			return
		}
		key := sourceexcerpt.Key{Path: l.Path, SHA256: l.BlobSHA256, Line: l.StartLine}
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	for _, o := range observations {
		if len(out) >= 8 {
			break
		}
		add(o.Location)
		if o.Metric.Name == "duplicated_lines" && len(o.Related) == 1 {
			add(o.Related[0].Location)
		}
	}
	return out
}

func readExcerptInput(path string, limit int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil
	}
	return b
}
