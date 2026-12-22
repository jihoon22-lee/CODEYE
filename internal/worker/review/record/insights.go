package record

import (
	"regexp"
	"slices"
	"unicode"
)

// Bounds of what one documents review could hold.
const (
	MaxDocumentQuality     = 4
	MaxContractComparisons = 6
	maxComparisonCode      = 4
)

type DocumentQuality struct {
	Aspect      string   `json:"aspect"`
	Assessment  string   `json:"assessment"`
	Statement   string   `json:"statement"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type Strength struct {
	Title       string   `json:"title"`
	Benefit     string   `json:"benefit"`
	Scope       string   `json:"scope"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type ContractComparison struct {
	ContractIndex       int      `json:"contract_index"`
	AppliesTo           string   `json:"applies_to"`
	Status              string   `json:"status"`
	Reason              string   `json:"reason"`
	DocumentEvidenceIDs []string `json:"document_evidence_ids"`
	CodeEvidenceIDs     []string `json:"code_evidence_ids"`
}

func ValidQuality(aspect, assessment string) bool {
	return slices.Contains([]string{"clarity", "completeness", "actionability", "consistency"}, aspect) &&
		slices.Contains([]string{"strength", "weakness"}, assessment)
}

func ValidComparison(status string) bool {
	return slices.Contains([]string{"match", "partial", "mismatch", "unknown"}, status)
}

var insightQuote = regexp.MustCompile("`[^`\n]*`|\"[^\"\n]*\"|'[^'\n]*'|“[^”\n]*”|‘[^’\n]*’|「[^」\n]*」|『[^』\n]*』")

// foreignInsightProse catches clearly non-Korean Han-script narration while
// allowing short names and quoted original text.
func foreignInsightProse(s string) bool {
	han := 0
	for _, r := range insightQuote.ReplaceAllString(s, "") {
		switch {
		case unicode.Is(unicode.Hangul, r), unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
			return false
		case unicode.Is(unicode.Han, r):
			han++
		}
	}
	return han >= 4
}

func insightTextWithin(s string, limit int) bool {
	return ProseText(s, limit) && !foreignInsightProse(s)
}

// ValidWithin checks a document quality item: its prose is bounded to text
// bytes and it cites documents of the catalog.
func (d DocumentQuality) ValidWithin(catalog map[string]Excerpt, text int) bool {
	return ValidQuality(d.Aspect, d.Assessment) && insightTextWithin(d.Statement, text) && refs(d.EvidenceIDs, catalog, 4, "document")
}

// ValidWithin checks a strength: its prose is bounded to text bytes and it
// cites code of its scope.
func (s Strength) ValidWithin(catalog map[string]Excerpt, text int) bool {
	return insightTextWithin(s.Title, text) && insightTextWithin(s.Benefit, text) && ValidScopePath(s.Scope) &&
		refs(s.EvidenceIDs, catalog, 4, "code", "test") && scopedCode(s.EvidenceIDs, s.Scope, catalog)
}

// ValidWithin checks a comparison of a documented contract with the code:
// the reason is bounded to text bytes, the documents support the scope and
// the cited code lies in it. An implementation must not be the cited
// in-source document itself (a doc comment, docstring or rustdoc of the
// same file): code evidence overlapping it does not count. Only an unknown
// comparison may cite no code.
func (c ContractComparison) ValidWithin(catalog map[string]Excerpt, text int) bool {
	if c.ContractIndex < 1 || c.ContractIndex > MaxContractComparisons || !ValidScopePath(c.AppliesTo) ||
		!insightTextWithin(c.Reason, text) || !ValidComparison(c.Status) || !refs(c.DocumentEvidenceIDs, catalog, 4, "document") ||
		!documentsSupportScope(c.DocumentEvidenceIDs, catalog, c.AppliesTo, "", true) {
		return false
	}
	unknown := c.Status == "unknown"
	if len(c.CodeEvidenceIDs) == 0 {
		return unknown && c.CodeEvidenceIDs != nil
	}
	if !refs(c.CodeEvidenceIDs, catalog, maxComparisonCode, "code", "test") || !scopedCode(c.CodeEvidenceIDs, c.AppliesTo, catalog) {
		return false
	}
	return unknown || slices.ContainsFunc(c.CodeEvidenceIDs, func(id string) bool {
		code := catalog[id]
		return code.Kind == "code" && !slices.ContainsFunc(c.DocumentEvidenceIDs, func(docID string) bool {
			doc := catalog[docID]
			return (doc.DirectivePath != "" || doc.IsJavaAPIDocument()) && doc.Path == code.Path && doc.Start <= code.End && code.Start <= doc.End
		})
	})
}

func scopedCode(ids []string, scope string, catalog map[string]Excerpt) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { return !ScopeUnder(catalog[id].Path, scope) })
}
