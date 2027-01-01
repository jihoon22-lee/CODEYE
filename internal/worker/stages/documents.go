package stages

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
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

func (d *documentReader) readLocation(location string) bool {
	d.seen.mu.Lock()
	defer d.seen.mu.Unlock()
	return d.seen.saw(location)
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
	if !d.readLocation(location) {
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

// A discovered name alone says nothing about the text this reader saw.
// A folder note can cover a selection of files below that folder.
func (d *documentReader) sawText(path string) bool {
	d.seen.mu.Lock()
	defer d.seen.mu.Unlock()
	if len(d.seen.lines[path]) > 0 {
		return true
	}
	for file, spans := range d.seen.lines {
		if len(spans) > 0 && guide.Covers(path, file) {
			return true
		}
	}
	return false
}

// Prefer the most specific reading note. An explicit skip inside a folder
// is an exception to the folder note, in either submission order.
func missingReadingNotes(files []guide.Entry, refs []stagedoc.RequirementSource) []string {
	if len(refs) == 0 {
		return nil
	}
	notes := make(map[string]string, len(files))
	for _, e := range files {
		notes[strings.TrimSuffix(e.Str("path"), "/")] = e.Str("result")
	}
	missing := map[string]bool{}
	for _, ref := range refs {
		file := pathOf(ref.Location)
		if file == "" || path.IsAbs(file) || ref.QuoteSHA256 == "" {
			continue
		}
		// Walk the same slash-separated parents accepted by guide.Covers.
		at := file
		for notes[at] == "" && at != "." {
			at = path.Dir(at)
		}
		if notes[at] != "read" {
			missing[file] = true
		}
	}
	return slices.Sorted(maps.Keys(missing))
}

// Check at finish so the reader can submit file notes and promises in
// either order. Only the latest accepted citation of an ID is relevant.
func (d *documentReader) gaps(lists map[string][]guide.Entry) []guide.Gap {
	d.mu.Lock()
	var refs []stagedoc.RequirementSource
	for _, e := range lists[listPromises] {
		if src, ok := d.sources[e.Str("id")]; ok && src.Location == e.Str("location") {
			refs = append(refs, src)
		}
	}
	d.mu.Unlock()
	if missing := missingReadingNotes(lists[listFiles], refs); len(missing) > 0 {
		return []guide.Gap{{What: "인용한 문서의 files 기록을 read로 남기고 note에 읽은 범위와 제외한 부분을 적는다", Names: missing}}
	}
	return nil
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
	// A reader may have stopped before recording the file, while the
	// other skipped it. Keep the verified lines and the original boundary
	// without claiming that the whole document was reviewed.
	missing := missingReadingNotes(book.Lists()[listFiles], refs)
	for _, path := range missing {
		note := "약속에 인용한 구간을 확인했다. 나머지 범위의 검토 여부는 알 수 없다."
		if prev := files[path]; prev != nil {
			note += "\n기존 기록에서 건너뛴 이유 · " + prev.Str("note")
		}
		if err := book.Put(listFiles, guide.Entry{"path": path, "result": "read", "note": note}); err != nil {
			omitted++
		}
	}
	out := a.joinReaders(st, f, results, book.Lists(), omitted)
	if len(missing) != 0 && out.Status != guide.StatusNotDone {
		out.Status, out.Why = guide.StatusPartial, guide.WhyIncomplete
		out.Reason = coverageReason(fmt.Sprintf("문서 %d개는 인용한 구간 밖의 검토 범위를 확인하지 못했다", len(missing)), []string{out.Reason})
	}
	out.requirements = refs
	return out
}
