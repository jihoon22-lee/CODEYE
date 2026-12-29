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

// Compare polite and plain endings only inside the very same cited
// passage. Never use a common line or a quote alone as the identity: a
// sentence can promise both an operation and a separate exception.
func claimInPassage(text string, src stagedoc.RequirementSource) string {
	if src.QuoteSHA256 == "" {
		return ""
	}
	s := wording(text)
	if stem, ok := strings.CutSuffix(s, "습니다"); ok {
		s = stem + "다"
	} else if stem, ok := strings.CutSuffix(s, "는다"); ok {
		s = stem + "다"
	} else if stem, ok := strings.CutSuffix(s, "입니다"); ok {
		s = stem + "이다"
	} else if stem, ok := strings.CutSuffix(s, "니다"); ok {
		// Hangul syllables group 28 final consonants. In the regular
		// present tense, the final ㅂ of -ㅂ니다 corresponds to ㄴ in -ㄴ다.
		r, size := utf8.DecodeLastRuneInString(stem)
		const base = '가'
		if r >= base && r <= '힣' && (r-base)%28 == ('갑'-base) {
			s = stem[:len(stem)-size] + string(r-'갑'+'간') + "다"
		}
	}
	return inputHash(src.Location, src.QuoteSHA256, s)
}

// Never retain an unmasked excerpt. Seeing a path or a matching word
// outside the cited range does not establish the origin of a promise.
func (d *documentReader) confirm(raw json.RawMessage, quote string) (stagedoc.RequirementSource, bool) {
	var e guide.Entry
	var src stagedoc.RequirementSource
	if json.Unmarshal(raw, &e) != nil {
		return src, false
	}
	location := e.Str("location")
	digest, ok := d.verifiedQuote(location, quote)
	if !ok {
		return src, false
	}
	return stagedoc.RequirementSource{ID: e.Str("id"), Role: d.role, Location: location, QuoteSHA256: digest}, true
}

func (d *documentReader) verifiedQuote(location, quote string) (string, bool) {
	return d.verifyPassage(location, quote, comparableQuote)
}

func (d *documentReader) verifyPassage(location, quote string, format func(string) string) (string, bool) {
	q := format(quote)
	if q == "" {
		return "", false
	}
	at, ok := guide.ParsePlace(location)
	if !ok || at.Start < 1 || at.End < at.Start {
		return "", false
	}
	d.seen.mu.Lock()
	saw := d.seen.saw(location)
	d.seen.mu.Unlock()
	if !saw {
		return "", false
	}
	lines, code, err := d.view.Lines(at.Path)
	if err != nil || code != "" || at.End > len(lines) {
		return "", false
	}
	passage := format(strings.Join(lines[at.Start-1:at.End], " "))
	if !strings.Contains(passage, q) || (utf8.RuneCountInString(q) < 5 && q != passage) {
		return "", false
	}
	return domain.Digest([]byte(q)), true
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

// The same document can supply a product condition to one reader and
// explain a scope limit to the other. Keep the latter with the file.
func combineReadingNotes(first, next guide.Entry) guide.Entry {
	if first.Str("result") != next.Str("result") {
		if next.Str("result") == "read" {
			first, next = next, first
		}
		out := maps.Clone(first)
		out["note"] = first.Str("note") + "\n다른 담당자가 건너뛴 이유 · " + next.Str("note")
		return out
	}
	out := maps.Clone(first)
	if normalized(first.Str("note")) != normalized(next.Str("note")) {
		out["note"] = first.Str("note") + "\n" + next.Str("note")
	}
	return out
}

func (a *attempt) combineDocuments(st *guide.Stage, f facts, results []submission) outcome {
	book := a.guide.NewBook(st, a.before, a.world(f))
	used := map[string]bool{}
	claims := map[string]string{}
	passages := map[string]string{}
	files := map[string]guide.Entry{}
	var refs []stagedoc.RequirementSource
	var omitted int
	// Alternate readers to keep coverage from both when nearing the form's
	// limit. Preserve negations, units, limits and distinct conditions.
	for i := 0; ; i++ {
		more := false
		for _, r := range results {
			if rows := r.lists[listFiles]; i < len(rows) {
				more = true
				e := rows[i]
				path := e.Str("path")
				prev := files[path]
				if prev != nil {
					e = combineReadingNotes(prev, e)
				}
				if err := book.Put(listFiles, e); err != nil {
					omitted++
				} else {
					files[path] = e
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
			var src stagedoc.RequirementSource
			if r.citations != nil {
				src = r.citations.sources[original]
			}
			if src.Location != e.Str("location") {
				src = stagedoc.RequirementSource{}
			}
			anchor := claimInPassage(key, src)
			id := claims[key]
			if id == "" && anchor != "" {
				id = passages[anchor]
			}
			if id == "" {
				id = uniqueRecordID(used, original)
				n := maps.Clone(e)
				n["id"] = id
				if err := book.Put(listPromises, n); err != nil {
					omitted++
					continue
				}
				used[id] = true
			}
			claims[key] = id
			if anchor != "" {
				passages[anchor] = id
				src.ID = id
				refs = append(refs, src)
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
