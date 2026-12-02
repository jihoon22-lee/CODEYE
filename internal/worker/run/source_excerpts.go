package run

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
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

	doc := g.collect(a.job.Attempt.RunID, a.job.Attempt.ID, a.snapshot.Digest, files, withheld, snapshotReader{root}, func() bool { return a.ctx.Err() != nil })
	if len(doc.Items) == 0 || a.ctx.Err() != nil {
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
	if keys := g.model(rec.FindingEvidence()); len(keys) > 0 {
		g.findings = append(g.findings, keys)
	}
	if keys := g.model(rec.CitedEvidence()); len(keys) > 0 {
		g.cited = append(g.cited, keys)
	}
	if investigate && rec.WorkflowReading != nil {
		g.workflow = append(g.workflow, g.model(rec.WorkflowReadingEvidence()))
	}
}

func (g excerptGroups) empty() bool {
	return len(g.findings)+len(g.cited)+len(g.workflow)+len(g.diagnostics) == 0
}

// excerptReader reads windows of a snapshot file (snapshotReader in a run).
type excerptReader interface {
	Range(entry source.Entry, start, end int) (sourceexcerpt.Excerpt, bool)
	DocumentRange(entry source.Entry, start, end int) (sourceexcerpt.Excerpt, bool)
	Diagnostic(entry source.Entry, anchor int) (sourceexcerpt.Excerpt, bool)
}

type snapshotReader struct{ root *os.Root }

func (r snapshotReader) Range(e source.Entry, start, end int) (sourceexcerpt.Excerpt, bool) {
	return sourceexcerpt.ReadRange(r.root, e, start, end)
}

func (r snapshotReader) DocumentRange(e source.Entry, start, end int) (sourceexcerpt.Excerpt, bool) {
	return sourceexcerpt.ReadDocumentRange(r.root, e, start, end)
}

func (r snapshotReader) Diagnostic(e source.Entry, anchor int) (sourceexcerpt.Excerpt, bool) {
	return sourceexcerpt.Read(r.root, e, anchor)
}

// collect reads the windows in the order they get room: the citations of
// report findings first (up to half the items), the workflow triple, the
// other model citations, tool diagnostics, then whatever citations remain.
// Each pass takes one request of every group in turn, so one large record
// cannot crowd out another. The byte cap is the same for every edition; a
// bundle of more than sourceexcerpt.NarrowMaxItems windows is written as
// sourceexcerpt.WideVersion.
func (g excerptGroups) collect(run, attempt, snapshot string, files map[string]source.Entry, withheld map[string]bool, read excerptReader, stopped func() bool) sourceexcerpt.Document {
	doc := sourceexcerpt.Document{SchemaVersion: sourceexcerpt.Version, RunID: run,
		AttemptID: attempt, Snapshot: snapshot, Items: []sourceexcerpt.Item{}}
	budget := newSourceExcerptBudget(doc)
	seen := map[excerptRequest]bool{}
	windows := map[sourceexcerpt.WindowKey]bool{}
	documents := false
	addItem := func(item sourceexcerpt.Item) bool {
		bounds := item.WindowKey()
		if windows[bounds] {
			return true
		}
		if !budget.admit(item, len(doc.Items) > 0) {
			return false
		}
		windows[bounds] = true
		doc.Items = append(doc.Items, item)
		documents = documents || item.Kind == sourceexcerpt.DocumentKind
		return true
	}
	add := func(groups [][]excerptRequest, limit int) {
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
				if seen[req] || withheld[req.Path] {
					continue
				}
				seen[req] = true
				entry, ok := files[req.Path]
				if !ok || entry.SHA256 != req.SHA256 {
					continue
				}
				remaining--
				item := sourceexcerpt.Item{Path: req.Path, SHA256: req.SHA256, Anchor: req.Line}
				if req.model {
					end := g.ends[req]
					if req.document {
						item.Excerpt, ok = read.DocumentRange(entry, req.Line, end)
						if ok {
							if !item.Excerpt.ValidCitation(req.Line, end) {
								item.Kind = sourceexcerpt.DocumentKind
							}
							ok = addItem(item)
						}
					}
					if !req.document || !ok {
						item.Kind = ""
						item.Excerpt, ok = read.Range(entry, req.Line, end)
						if ok {
							addItem(item)
						}
					}
				} else if item.Excerpt, ok = read.Diagnostic(entry, req.Line); ok {
					addItem(item)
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
	add(g.findings, sourceexcerpt.MaxItems/2)
	add(g.workflow, min(sourceexcerpt.MaxItems, len(doc.Items)+3))
	add(g.cited, min(sourceexcerpt.MaxItems, len(doc.Items)+sourceexcerpt.NarrowMaxItems/2))
	add(g.diagnostics, sourceexcerpt.MaxItems)
	add(g.cited, sourceexcerpt.MaxItems)
	switch {
	case len(doc.Items) > sourceexcerpt.NarrowMaxItems:
		doc.SchemaVersion = sourceexcerpt.WideVersion
	case documents:
		doc.SchemaVersion = sourceexcerpt.DocumentVersion
	}
	return doc
}

// Keep the bundle within its existing byte cap even when source paths or
// complete document citations take more room. JSON array separators and
// item bytes are the only growth. Both active editions have equal length.
type sourceExcerptBudget int

func newSourceExcerptBudget(doc sourceexcerpt.Document) sourceExcerptBudget {
	body, _ := sourceexcerpt.Encode(doc) // The empty header has no failing JSON field type.
	return sourceExcerptBudget(sourceexcerpt.MaxBytes - len(body))
}

func (b *sourceExcerptBudget) admit(item sourceexcerpt.Item, comma bool) bool {
	body, err := json.Marshal(item)
	need := len(body)
	if comma {
		need++
	}
	if err != nil || need > int(*b) {
		return false
	}
	*b -= sourceExcerptBudget(need)
	return true
}

func diagnosticAnchors(body []byte, task, snapshot string, lookup func(string) (string, bool), withheld map[string]bool, scope domain.Scope) []sourceexcerpt.Key {
	if d, err := obsdoc.Decode(body, obsdoc.Expect{TaskKey: task, Snapshot: snapshot, Lookup: lookup}); err == nil {
		if d.Analyzer.IsSecrets() {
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
