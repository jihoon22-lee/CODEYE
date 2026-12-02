package report

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// A model writes in a finding's prose the platform IDs it saw in its input:
// candidate IDs (investigate_3, interpret_1, triage_2) and evidence IDs
// (ev_<24 hex>). They mean nothing to a reader. From builder
// ExcerptOmittedSince the report writes such a reference as what it names:
// a candidate of the same review as the title of its finding in quotes, an
// evidence as its file and lines. Only IDs of this report are replaced, so an
// identifier of the analysed code that merely looks alike stays as written
// unless it equals one of them (docs/REPORT.md#발견-문장의-내부-식별자).

// identifierRun is a maximal ASCII identifier run: "investigate_3과" holds
// the token investigate_3 and "investigate_30" never matches investigate_3.
var identifierRun = regexp.MustCompile(`[A-Za-z0-9_]+`)

// reviewFindingID splits a model finding ID review_[<slice or slot>_]<candidate>.
var reviewFindingID = regexp.MustCompile(`^review_((?:s|t)[0-9]{3}_)?([a-z]+_[0-9]+)$`)

// ProseOtherCandidate stands for a candidate reference inside a title, which
// never quotes another title.
const ProseOtherCandidate = "다른 검토 후보"

type proseRefs struct {
	// titles[namespace][candidate] and full[finding ID] give the title of
	// the finding a candidate became.
	titles   map[string]map[string]string
	full     map[string]string
	evidence map[string]string
}

func newProseRefs(findings []Finding, records []*record.Record) proseRefs {
	p := proseRefs{titles: map[string]map[string]string{}, full: map[string]string{}, evidence: map[string]string{}}
	// Every evidence ID the review records hold, cited or not (context,
	// declarations, served reads): the model may name any it was sent.
	for _, rec := range records {
		for _, e := range rec.Evidence {
			p.evidence[e.ID] = proseLocation(e.Path, e.Start, e.End)
		}
	}
	for _, f := range findings {
		for _, e := range f.Evidence {
			if l := e.Location; l != nil {
				p.evidence[e.ID] = proseLocation(l.Path, l.StartLine, l.EndLine)
			}
		}
		m := reviewFindingID.FindStringSubmatch(f.ID)
		if m == nil {
			continue
		}
		if p.titles[m[1]] == nil {
			p.titles[m[1]] = map[string]string{}
		}
		p.titles[m[1]][m[2]] = ""
		p.full[f.ID] = ""
		if m[1] != "" {
			// A bare candidate ID belongs to its own scope only (titles);
			// the slice-qualified form names one finding anywhere.
			p.full[m[1]+m[2]] = ""
		}
	}
	// Titles first, with every candidate reference neutral, so a quoted
	// title holds no reference of its own.
	for _, f := range findings {
		if m := reviewFindingID.FindStringSubmatch(f.ID); m != nil {
			title := p.rewrite(m[1], f.Title, true)
			p.titles[m[1]][m[2]] = title
			p.full[f.ID] = title
			if m[1] != "" {
				p.full[m[1]+m[2]] = title
			}
		}
	}
	return p
}

func proseLocation(path string, start, end int) string {
	if start == end {
		return path + ":" + strconv.Itoa(start)
	}
	return path + ":" + strconv.Itoa(start) + "-" + strconv.Itoa(end)
}

// rewrite replaces the IDs outside code: a backtick span or fenced block
// quotes code, whose identifiers stay verbatim.
func (p proseRefs) rewrite(namespace, s string, title bool) string {
	return outsideCode(s, func(text string) string { return p.rewriteText(namespace, text, title) })
}

// outsideCode applies f to the parts of s outside backtick code: a run of n
// backticks opens code that the next run of exactly n backticks closes (an
// inline span or a fenced block). An unclosed run is ordinary text.
func outsideCode(s string, f func(string) string) string {
	var b strings.Builder
	text := 0
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		closing := -1
		for j := i + n; j < len(s); {
			if s[j] != '`' {
				j++
				continue
			}
			m := 0
			for j+m < len(s) && s[j+m] == '`' {
				m++
			}
			if m == n {
				closing = j
				break
			}
			j += m
		}
		if closing < 0 {
			i += n
			continue
		}
		b.WriteString(f(s[text:i]))
		b.WriteString(s[i : closing+n])
		i = closing + n
		text = i
	}
	b.WriteString(f(s[text:]))
	return b.String()
}

func (p proseRefs) rewriteText(namespace, s string, title bool) string {
	return identifierRun.ReplaceAllStringFunc(s, func(token string) string {
		if loc, ok := p.evidence[token]; ok {
			return loc
		}
		named, ok := p.titles[namespace][token]
		if !ok {
			named, ok = p.full[token]
		}
		switch {
		case !ok:
			return token
		case title || named == "":
			return ProseOtherCandidate
		}
		return "‘" + named + "’"
	})
}

// rewriteProseReferences rewrites the prose fields of every model finding.
func rewriteProseReferences(r *Report, records []*record.Record) {
	p := newProseRefs(r.Findings, records)
	for i := range r.Findings {
		f := &r.Findings[i]
		m := reviewFindingID.FindStringSubmatch(f.ID)
		if m == nil {
			continue
		}
		ns := m[1]
		text := func(s string) string { return p.rewrite(ns, s, false) }
		list := func(l []string) {
			for j := range l {
				l[j] = text(l[j])
			}
		}
		raw := f.Title
		f.Title = p.titles[ns][m[2]]
		if f.LeadRefinement != nil {
			// The title before the follow-up refined it: a title too.
			f.LeadRefinement.OriginalTitle = p.rewrite(ns, f.LeadRefinement.OriginalTitle, true)
		}
		f.Impact, f.SeverityReason = text(f.Impact), text(f.SeverityReason)
		for j := range f.Conditions {
			f.Conditions[j].Statement = text(f.Conditions[j].Statement)
		}
		for j := range f.Claims {
			if a := f.Claims[j].Assertion; a != "" && (a == raw || shortTitlePrefix+a == raw) {
				// The claim that is the candidate's title reads as the
				// finding's title does.
				f.Claims[j].Assertion = p.rewrite(ns, a, true)
				continue
			}
			f.Claims[j].Assertion = text(f.Claims[j].Assertion)
		}
		f.Recommendation.Summary = text(f.Recommendation.Summary)
		list(f.Recommendation.Tradeoffs)
		list(f.Verification)
		list(f.Limitations)
	}
}
