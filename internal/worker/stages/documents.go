package stages

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

type documentReader struct {
	role    string
	view    explore.Source
	seen    *reviewEvidence
	mu      sync.Mutex
	sources map[string]stagedoc.RequirementSource
}

func newDocumentReader(role string, view explore.Source) *documentReader {
	return &documentReader{role: role, view: view, seen: newReviewEvidence(nil), sources: map[string]stagedoc.RequirementSource{}}
}

func normalized(s string) string { return strings.Join(strings.Fields(s), " ") }

var quoteTypography = strings.NewReplacer("“", "", "”", "", "‘", "'", "’", "'", "**", "", "`", "", "\"", "")

func comparableQuote(s string) string { return normalized(quoteTypography.Replace(s)) }
func wording(s string) string {
	return strings.TrimSuffix(strings.ReplaceAll(normalized(s), "·", ", "), ".")
}

// Never retain an unmasked excerpt. Seeing a path or a matching word
// outside the cited range does not establish the origin of a promise.
func (d *documentReader) confirm(raw json.RawMessage, quote string) (stagedoc.RequirementSource, bool) {
	var e guide.Entry
	var src stagedoc.RequirementSource
	q := comparableQuote(quote)
	if q == "" || json.Unmarshal(raw, &e) != nil {
		return src, false
	}
	location := e.Str("location")
	at, ok := guide.ParsePlace(location)
	if !ok || at.Start < 1 || at.End < at.Start {
		return src, false
	}
	d.seen.mu.Lock()
	saw := d.seen.saw(location)
	d.seen.mu.Unlock()
	if !saw {
		return src, false
	}
	lines, code, err := d.view.Lines(at.Path)
	if err != nil || code != "" || at.End > len(lines) {
		return src, false
	}
	passage := comparableQuote(strings.Join(lines[at.Start-1:at.End], " "))
	if !strings.Contains(passage, q) || (utf8.RuneCountInString(q) < 5 && q != passage) {
		return src, false
	}
	return stagedoc.RequirementSource{ID: e.Str("id"), Role: d.role, Location: location, QuoteSHA256: domain.Digest([]byte(q))}, true
}

func (d *documentReader) keep(s stagedoc.RequirementSource) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sources[s.ID] = s
}

func (a *attempt) documents(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner) outcome {
	results := a.readers(ctx, st, f, runner, []reader{{role: "clauses"}, {role: "journey"}})
	return a.combineDocuments(st, f, results)
}

func (a *attempt) combineDocuments(st *guide.Stage, f facts, results []submission) outcome {
	book := a.guide.NewBook(st, a.before, a.world(f))
	used := map[string]bool{}
	claims := map[string]string{}
	files := map[string]guide.Entry{}
	var refs []stagedoc.RequirementSource
	var omitted int
	// Alternate readers to keep coverage from both when nearing the form's
	// limit. Exact wording preserves negations, units, limits and conditions.
	for i := 0; ; i++ {
		more := false
		for _, r := range results {
			if rows := r.lists[listFiles]; i < len(rows) {
				more = true
				e := rows[i]
				path := e.Str("path")
				prev := files[path]
				if prev == nil || prev.Str("result") != "read" && e.Str("result") == "read" {
					if err := book.Put(listFiles, e); err != nil {
						omitted++
					} else {
						files[path] = e
					}
				}
			}
			rows := r.lists[listPromises]
			if i >= len(rows) {
				continue
			}
			more = true
			e := rows[i]
			original := e.Str("id")
			key := wording(e.Str("text"))
			id, exists := claims[key]
			if !exists {
				id = uniqueRecordID(used, original)
				n := maps.Clone(e)
				n["id"] = id
				if err := book.Put(listPromises, n); err != nil {
					omitted++
					continue
				}
				used[id], claims[key] = true, id
			}
			if r.citations != nil {
				if src, ok := r.citations.sources[original]; ok && src.Location == e.Str("location") {
					src.ID = id
					refs = append(refs, src)
				}
			}
		}
		if !more {
			break
		}
	}
	out := a.joinReaders(st, f, results, book.Lists(), omitted)
	out.requirements = refs
	return out
}
