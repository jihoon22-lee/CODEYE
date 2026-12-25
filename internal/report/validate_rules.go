package report

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// rules are the helpers whose answer follows the rules of this release
// rather than the shape of the stored data: derivations (the summary, the
// overview, the verdict, path classes, the shipped-code markers) and policy
// predicates (secret patterns, execution claims, credential file names,
// excerpt windows, document scopes). A later release may change any of them
// without a new builder version, so a stored revision is never checked
// against them: ValidateStored takes no rules (a nil *rules), ValidateBuilt
// takes the ones of this binary. Tests pass changed rules to show that a
// check depends on them and that reading a stored revision does not
// (docs/DECISIONS.md A107).
type rules struct {
	summary            func([]Finding, []Observation) Summary
	priorityProjection func(Report, Summary) Summary
	verdict            func(Report) string
	testStatus         func([]Task, map[string]Execution) string
	pathClass          func(path string) string
	// resultPathClass is the display rule of test and example code
	// (builder 36 on): a located diagnostic there is graded reference.
	resultPathClass      func(path string) string
	legacyPathClass      func(path string) string
	packSetsAside        func(packVersion string) bool
	hypothesisNotShipped func(c record.Candidate, observationPath func(string) (string, bool), catalog map[string]record.Excerpt) bool
	carriesRelated       func(analyzerID string) bool
	overview             func(Report) Overview
	opening              func(Report) *OverviewOpening
	triageEligible       func(Report) []string
	triageBucket         func(classification string, finding *Finding) string
	ledgerStatus         func(ReviewLedger, []Task) string
	sensitive            func([]byte) bool
	proseText            func(s string, limit int) bool
	safePath             func(path string) bool
	safeDiagnosticText   func(string) bool
	diagnosticExcerpt    func(e sourceexcerpt.Excerpt, anchor int) bool
	citationExcerpt      func(e sourceexcerpt.Excerpt, start, end int, kind, builder string) bool
	sourceKind           func(path string) string
	claimCovers          func(ids []string, catalog map[string]record.Excerpt, scope, statement string) bool
	userGuide            func(doc envdoc.Doc, scope string) bool
	forbiddenClaim       func(string) bool
	qualityWithin        func(q record.DocumentQuality, catalog map[string]record.Excerpt, limit int) bool
	strengthWithin       func(s record.Strength, catalog map[string]record.Excerpt, limit int) bool
	comparisonWithin     func(c record.ContractComparison, catalog map[string]record.Excerpt, limit int) bool
	additionalWithin     func(c record.ContractComparison, catalog map[string]record.Excerpt, original []record.Excerpt) bool
	directivePath        func(record.Excerpt) bool
	packageReference     func(e record.Excerpt, redacted bool) bool
	excerptScreen        func(text string) bool
	changeRelation       func(scope string) string
	// audit, when set, makes the rules audit rules: validation runs as on
	// read and each content policy predicate that fails reports its code
	// here instead of failing (ContentPolicy).
	audit func(code string)
}

// currentRules are the rules of this binary, the ones Build applies.
func currentRules() *rules {
	return &rules{
		summary:              ComputeSummary,
		priorityProjection:   Report.withPriorities,
		verdict:              reportVerdict,
		testStatus:           overallTestStatus,
		pathClass:            record.PathClass,
		resultPathClass:      record.ResultPathClass,
		legacyPathClass:      record.LegacyPathClass,
		packSetsAside:        record.PackSetsAside,
		hypothesisNotShipped: record.Candidate.HypothesisNotShipped,
		carriesRelated:       carriesRelated,
		overview:             overviewOf,
		opening:              openingOf,
		triageEligible:       diagnosticIDs,
		triageBucket:         triageBucket,
		ledgerStatus:         ledgerStatus,
		sensitive:            record.Sensitive,
		proseText:            record.ProseText,
		safePath:             sourceexcerpt.SafePath,
		safeDiagnosticText:   sourceexcerpt.SafeDiagnosticText,
		diagnosticExcerpt:    sourceexcerpt.Excerpt.ValidDiagnostic,
		citationExcerpt:      validReportCitation,
		sourceKind:           record.SourceKind,
		claimCovers:          record.DocumentClaimCovers,
		userGuide:            envdoc.UserGuide,
		forbiddenClaim:       containsForbidden,
		qualityWithin:        record.DocumentQuality.ValidWithin,
		strengthWithin:       record.Strength.ValidWithin,
		comparisonWithin:     record.ContractComparison.ValidWithin,
		additionalWithin:     validAdditionalObservation,
		directivePath:        record.Excerpt.ValidDirectivePath,
		packageReference:     record.Excerpt.ValidPackageReference,
		excerptScreen:        sourceexcerpt.SafeExcerptText,
		changeRelation:       changeRelationOf,
	}
}

// The methods below are the checks that read a policy predicate. On a nil
// *rules (a stored revision) each keeps only the part that follows from the
// stored bytes themselves. On audit rules (ContentPolicy) each answers as on
// read and reports, through audit, what today's content policy would have
// refused.

// built reports build-time validation.
func (x *rules) built() bool { return x != nil && x.audit == nil }

// reading reports read-time validation, also when auditing.
func (x *rules) reading() bool { return x == nil || x.audit != nil }

// secret reports text that today's secret patterns flag (never on read).
func (x *rules) secret(s string) bool {
	if x == nil {
		return false
	}
	flagged := x.sensitive([]byte(s))
	if x.audit != nil {
		if flagged {
			x.audit(PolicySecretInText)
		}
		return false
	}
	return flagged
}

// prose accepts model prose: non-blank on read; at build time also the
// length bound of its builder, the secret patterns and the execution claims.
func (x *rules) prose(s string, limit int) bool {
	if x.reading() {
		ok := strings.TrimSpace(s) != ""
		if ok && x != nil && x.sensitive([]byte(s)) {
			x.audit(PolicySecretInText)
		}
		return ok
	}
	return x.proseText(s, limit)
}

// excerptPath accepts the path of a shown excerpt: a snapshot-relative path
// on read; at build time also not a conventional credential file.
func (x *rules) excerptPath(p string) bool {
	if x.reading() {
		ok := domain.ValidateEvidencePath(p) == nil
		if ok && x != nil && !x.safePath(p) {
			x.audit(PolicyCredentialPath)
		}
		return ok
	}
	return x.safePath(p)
}

// diagnosticText accepts a tool note: UTF-8 without NUL on read (the caller
// also checks its length and control characters with obsdoc.SafeText); at
// build time also the credential screen.
func (x *rules) diagnosticText(s string) bool {
	if x.reading() {
		ok := utf8.ValidString(s) && !strings.ContainsRune(s, 0)
		if ok && x != nil && !x.safeDiagnosticText(s) {
			x.audit(PolicyCredentialInToolNote)
		}
		return ok
	}
	return x.safeDiagnosticText(s)
}

// diagnostic accepts the window of a tool diagnostic.
func (x *rules) diagnostic(e sourceexcerpt.Excerpt, anchor int) bool {
	if x.reading() {
		return x.wellFormedShown(e)
	}
	return x.diagnosticExcerpt(e, anchor)
}

// citation accepts the window of a model citation.
func (x *rules) citation(e sourceexcerpt.Excerpt, start, end int, kind, builder string) bool {
	if x.reading() {
		return x.wellFormedShown(e)
	}
	return x.citationExcerpt(e, start, end, kind, builder)
}

// wellFormedShown is wellFormedExcerpt; auditing, it also reports a window
// whose text today's excerpt credential screen withholds.
func (x *rules) wellFormedShown(e sourceexcerpt.Excerpt) bool {
	ok := wellFormedExcerpt(e)
	if ok && x != nil && !x.excerptScreen(e.Text) {
		x.audit(PolicyCredentialInExcerpt)
	}
	return ok
}

// wellFormedExcerpt is what a renderer relies on in a stored window: lines
// from 1, as many text lines as the range says, and text without NUL or
// control characters other than newline and tab. Which window a citation
// gets, its size and the credential screen are rules of the builder.
func wellFormedExcerpt(e sourceexcerpt.Excerpt) bool {
	return e.StartLine >= 1 && e.EndLine >= e.StartLine && e.EndLine-e.StartLine == strings.Count(e.Text, "\n") &&
		strings.TrimSpace(e.Text) != "" && wellFormedText(e.Text)
}

func wellFormedText(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) < 0
}
