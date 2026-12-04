package record

import (
	"regexp"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Pull-request change context of a review record (docs/REVIEW.md#pr-변경-내용,
// A109). An investigate or verify record of a pull-request run names the
// change its requests described: the commits, the digest of the diff the
// node computed, the counts, how much of the change the requests carried
// and the removed-code blocks they sent. The field is absent from every
// other record, so their bytes do not change; it adds no schema version
// (as the exploration fields did) and the report builder that writes the
// change block is the first to read it.

// KindRemoved is the evidence kind of lines a pull request removed: they
// exist at the merge base only. Path, Start and End are base-side; SHA256
// is the diff digest (ChangeRef.Digest), so the ID binds the lines to the
// diff the node computed and to the snapshot (ExcerptID).
const KindRemoved = "removed"

// OriginRemoved is the origin of removed-code evidence.
const OriginRemoved = "removed"

// MaxRemovedBlockLines bounds one removed-code block (cited by ID alone).
const MaxRemovedBlockLines = 40

// MaxRemovedBlocks bounds the removed-code blocks of one record.
const MaxRemovedBlocks = 64

// Levels of a change context in a request, from the most to the least.
const (
	// ChangeLevelFull: the change map with hunks and removed-code blocks.
	ChangeLevelFull = "full"
	// ChangeLevelMap: the change map with hunks, no removed code.
	ChangeLevelMap = "map"
	// ChangeLevelFiles: the changed files with their status and counts only.
	ChangeLevelFiles = "files"
	// ChangeLevelCounts: the totals only.
	ChangeLevelCounts = "counts"
	// ChangeLevelNone: the requests could not carry the change context.
	ChangeLevelNone = "none"
)

var changeLevels = []string{ChangeLevelFull, ChangeLevelMap, ChangeLevelFiles, ChangeLevelCounts, ChangeLevelNone}

// ChangeLevelRank orders levels (0 the most); -1 for an unknown one.
func ChangeLevelRank(level string) int { return slices.Index(changeLevels, level) }

// Limitations of a record's change context.
const (
	// LimChangeUnavailable: the node could not compute the change
	// (ChangeRef.Unavailable names why); the requests carried none.
	LimChangeUnavailable = "change_context_unavailable"
	// LimChangeTrimmed: the request budget kept only part of the change
	// context (ChangeRef.Level).
	LimChangeTrimmed = "change_context_trimmed"
	// LimChangeOmitted: the request budget left no room for any of it.
	LimChangeOmitted = "change_context_omitted"
	// LimRemovedWithheld: removed lines of a file were not sent because
	// they look like a credential or the file's content is withheld.
	LimRemovedWithheld = "removed_lines_withheld"
	// LimDescriptionWithheld: the pull request's title or description looks
	// like a credential; the requests carried neither.
	LimDescriptionWithheld = "pull_request_description_withheld"
	// LimRemovedPatternScreened: removed lines were sent after the pattern
	// screens (record.Sensitive, the excerpt credential screen and a
	// high-entropy screen). Without LimRemovedSecretScanned beside it (a
	// node that predates the merge-base scan) no secrets analyzer scanned
	// their text.
	LimRemovedPatternScreened = "removed_lines_pattern_screened"
	// LimRemovedSecretScanned: the record holds removed lines, sent after
	// the secrets analyzer scanned the merge-base text of their files and
	// reported nothing (A116). Record only: the record adds it when it is
	// written, so it never reaches a request.
	LimRemovedSecretScanned = "removed_lines_secret_scanned"
)

// Why the removed text of a file was not sent (ChangeRef.RemovedWithheld;
// the report shows removed_lines_withheld:<reason>).
const (
	// RemovedWithheldDeleted: the pull request deletes the file.
	RemovedWithheldDeleted = "file_deleted"
	// RemovedWithheldNotInSnapshot: the head file is not an included file
	// of the snapshot (excluded, a link), so no head-side screen covered it.
	RemovedWithheldNotInSnapshot = "not_in_snapshot"
	// RemovedWithheldSecretFile: the secrets analysis withheld the file.
	RemovedWithheldSecretFile = "secret_file"
	// RemovedWithheldNotSecretScanned: the secrets analyzer did not show it
	// read the head file (A117), so the review withholds it; nothing was
	// detected there.
	RemovedWithheldNotSecretScanned = "not_secret_scanned"
	// RemovedWithheldNotSource: the base path is not source or not a safe
	// path.
	RemovedWithheldNotSource = "not_source"
	// RemovedWithheldCredential: the removed text matches a credential
	// pattern.
	RemovedWithheldCredential = "credential_pattern"
	// RemovedWithheldHighEntropy: the removed text holds a high-entropy
	// token.
	RemovedWithheldHighEntropy = "high_entropy"
	// RemovedWithheldBaseSecret: the secrets analyzer reported the
	// merge-base text of the file (A116).
	RemovedWithheldBaseSecret = "base_secret"
	// RemovedWithheldBaseNotScanned: the merge-base text of the file was
	// not scanned by the secrets analyzer (BaseScanRef.NotScannedReasons
	// says why).
	RemovedWithheldBaseNotScanned = "base_not_scanned"
	// RemovedWithheldRepositorySettings: the repository settings file
	// excludes the file from the analysis (A114); its merge-base text is
	// still scanned for secrets.
	RemovedWithheldRepositorySettings = "repository_settings"
)

var removedWithheldReasons = []string{RemovedWithheldDeleted, RemovedWithheldNotInSnapshot, RemovedWithheldSecretFile, RemovedWithheldNotSource,
	RemovedWithheldCredential, RemovedWithheldHighEntropy, RemovedWithheldBaseSecret, RemovedWithheldBaseNotScanned, RemovedWithheldRepositorySettings, RemovedWithheldNotSecretScanned}

// Why the merge-base text of files was not scanned
// (BaseScanRef.NotScannedReasons; the node's codes,
// internal/worker/source/base_scan.go).
var baseNotScannedReasons = []string{"blob_unavailable", "not_recorded", "path_not_read", "scan_failed", "size_budget", "time_budget", "tool_not_configured"}

// BaseScanRef is the secrets scan of the merge-base text of the changed
// files whose removed lines the review could send (A116), as counts: the
// same for every record of a run, since the node scans once. A file's
// state is the analyzer's (clean, flagged) or not scanned. Of a flagged
// file the base path and the rule IDs are named, so that the owner can
// act on a credential still in the history; the matched text and the
// lines stay on the node.
type BaseScanRef struct {
	// Analyzer is the analyzer that scanned ("" when none ran).
	Analyzer   string `json:"analyzer,omitempty"`
	Files      int    `json:"files"`
	Clean      int    `json:"clean"`
	Flagged    int    `json:"flagged"`
	Findings   int    `json:"findings"`
	NotScanned int    `json:"not_scanned"`
	// NotScannedReasons are why files were not scanned, sorted.
	NotScannedReasons []string `json:"not_scanned_reasons,omitempty"`
	// FlaggedFiles are the first MaxBaseScanFlags flagged files by base
	// path, with the IDs of the rules that matched.
	FlaggedFiles []BaseScanFlag `json:"flagged_files,omitempty"`
}

// MaxBaseScanFlags bounds BaseScanRef.FlaggedFiles.
const MaxBaseScanFlags = 20

// maxBaseScanRules bounds the rule IDs named for one flagged file.
const maxBaseScanRules = 8

// BaseScanFlag is a flagged file of the merge-base scan.
type BaseScanFlag struct {
	// Path is the base path.
	Path string `json:"path"`
	// Rules are the analyzer's rule IDs, sorted.
	Rules []string `json:"rules"`
}

// ruleID is an analyzer's rule ID (gitleaks: "generic-api-key").
var ruleID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// UnknownRule names a flagged file whose rule IDs are not of ruleID's form.
const UnknownRule = "unknown-rule"

// ValidRuleID reports whether r can be named as a rule ID.
func ValidRuleID(r string) bool { return ruleID.MatchString(r) }

// validFlags checks the flagged files a scan summary names.
func (b BaseScanRef) validFlags() bool {
	if len(b.FlaggedFiles) != min(b.Flagged, MaxBaseScanFlags) {
		return false
	}
	for i, f := range b.FlaggedFiles {
		if domain.ValidateEvidencePath(f.Path) != nil || (i > 0 && b.FlaggedFiles[i-1].Path >= f.Path) ||
			len(f.Rules) == 0 || len(f.Rules) > maxBaseScanRules || !slices.IsSorted(f.Rules) || len(slices.Compact(slices.Clone(f.Rules))) != len(f.Rules) ||
			slices.ContainsFunc(f.Rules, func(r string) bool { return !ruleID.MatchString(r) }) {
			return false
		}
	}
	return true
}

// Valid checks a scan summary's counts and codes.
func (b BaseScanRef) Valid() bool {
	reasons := slices.IsSorted(b.NotScannedReasons) && len(slices.Compact(slices.Clone(b.NotScannedReasons))) == len(b.NotScannedReasons) &&
		!slices.ContainsFunc(b.NotScannedReasons, func(x string) bool { return !slices.Contains(baseNotScannedReasons, x) })
	return b.Files >= 0 && b.Clean >= 0 && b.Flagged >= 0 && b.NotScanned >= 0 && b.Clean+b.Flagged+b.NotScanned == b.Files &&
		b.Findings >= b.Flagged && (b.Flagged == 0) == (b.Findings == 0) && (b.NotScanned == 0) == (len(b.NotScannedReasons) == 0) && reasons &&
		(b.Analyzer == "" || code.MatchString(b.Analyzer)) && b.validFlags()
}

// Description states of a request (ChangeRef.Description).
const (
	DescriptionSent      = "sent"
	DescriptionTruncated = "truncated"
	DescriptionNone      = "none"
	DescriptionWithheld  = "withheld"
)

// ChangeRef is the change context of a record.
type ChangeRef struct {
	BaseSHA string `json:"base_sha"`
	HeadSHA string `json:"head_sha"`
	// MergeBase and Digest identify the diff; both empty when Unavailable.
	MergeBase   string `json:"merge_base,omitempty"`
	Digest      string `json:"digest,omitempty"`
	Unavailable string `json:"unavailable,omitempty"`
	// Files, Added and Removed are the diff's totals.
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
	// Level is the least change context any of the record's requests
	// carried; FilesListed the changed files the fullest request listed.
	Level       string `json:"level,omitempty"`
	FilesListed int    `json:"files_listed"`
	// Description is whether the requests carried the pull request's
	// description.
	Description string `json:"description,omitempty"`
	// RemovedBlocks are the removed-code blocks the record's evidence
	// holds (base path and lines), in evidence order.
	RemovedBlocks []RemovedBlock `json:"removed_blocks"`
	// RemovedWithheld are why the removed text of files the requests sent
	// was not sent (RemovedWithheld*), sorted; absent when none was held
	// back.
	RemovedWithheld []string `json:"removed_withheld,omitempty"`
	// BaseScan is the secrets scan of the merge-base text (A116); absent
	// when the node did not scan it (a controller that predates the scan,
	// a record of a node that predates it, or no change).
	BaseScan *BaseScanRef `json:"base_scan,omitempty"`
}

// RemovedBlock is one block of removed lines.
type RemovedBlock struct {
	Path  string `json:"path"`
	Start int    `json:"start_line"`
	End   int    `json:"end_line"`
}

// Available reports a change context with a diff.
func (c *ChangeRef) Available() bool { return c != nil && c.Unavailable == "" }

func checkChangeRef(r Record) error {
	c := r.ChangeContext
	if c == nil {
		for _, e := range r.Evidence {
			if e.Kind == KindRemoved {
				return invalid("removed-code evidence without a change context")
			}
		}
		return nil
	}
	switch {
	case r.Stage != StageInvestigate && r.Stage != StageVerify && r.Stage != StageLeads:
		return invalid("change context on a %s record", r.Stage)
	case !domain.ValidObjectID(c.BaseSHA) || !domain.ValidObjectID(c.HeadSHA) || c.RemovedBlocks == nil || len(c.RemovedBlocks) > MaxRemovedBlocks:
		return invalid("change context")
	case c.Files < 0 || c.Added < 0 || c.Removed < 0 || c.FilesListed < 0 || c.FilesListed > c.Files:
		return invalid("change context counts")
	}
	if c.Unavailable != "" {
		if c.MergeBase != "" || c.Digest != "" || c.Level != "" || c.Description != "" || c.Files != 0 || c.Added != 0 || c.Removed != 0 || len(c.RemovedBlocks) != 0 ||
			!ValidCode(c.Unavailable) || !slices.Contains(r.Limitations, LimChangeUnavailable) {
			return invalid("unavailable change context")
		}
	} else if !domain.ValidObjectID(c.MergeBase) || !hex64.MatchString(c.Digest) || ChangeLevelRank(c.Level) < 0 ||
		!slices.Contains([]string{DescriptionSent, DescriptionTruncated, DescriptionNone, DescriptionWithheld}, c.Description) {
		return invalid("change context identity")
	}
	if c.BaseScan != nil && (c.Unavailable != "" || !c.BaseScan.Valid()) {
		return invalid("base scan of the change context")
	}
	if slices.Contains(r.Limitations, LimRemovedSecretScanned) && (c.BaseScan == nil || c.BaseScan.Clean == 0 || len(c.RemovedBlocks) == 0) {
		return invalid("removed lines said scanned without a clean base scan")
	}
	if len(c.RemovedWithheld) > 0 && (!slices.IsSorted(c.RemovedWithheld) || len(slices.Compact(slices.Clone(c.RemovedWithheld))) != len(c.RemovedWithheld) ||
		!slices.Contains(r.Limitations, LimRemovedWithheld) || slices.ContainsFunc(c.RemovedWithheld, func(x string) bool { return !slices.Contains(removedWithheldReasons, x) })) {
		return invalid("withheld removed lines")
	}
	blocks := map[RemovedBlock]bool{}
	for _, b := range c.RemovedBlocks {
		if domain.ValidateEvidencePath(b.Path) != nil || b.Start < 1 || b.End < b.Start || b.End-b.Start+1 > MaxRemovedBlockLines || blocks[b] {
			return invalid("removed-code block")
		}
		blocks[b] = true
	}
	held := 0
	for _, e := range r.Evidence {
		if e.Kind != KindRemoved {
			continue
		}
		held++
		if !c.Available() || !blocks[RemovedBlock{e.Path, e.Start, e.End}] {
			return invalid("removed-code evidence is not a block of the change context")
		}
	}
	if held != len(c.RemovedBlocks) {
		return invalid("removed-code blocks and evidence differ")
	}
	return nil
}

// checkRemovedExcerpt checks one removed-code evidence entry: its location
// is base-side, so it is bound to the record's diff digest instead of the
// snapshot manifest (checkChangeRef binds it to a block).
func checkRemovedExcerpt(e Excerpt, snapshot string, c *ChangeRef) error {
	switch {
	case c == nil || !c.Available():
		return invalid("removed-code evidence without a change context")
	case domain.ValidateEvidencePath(e.Path) != nil || e.SHA256 != c.Digest || e.Start < 1 || e.End < e.Start || e.End-e.Start+1 > MaxRemovedBlockLines:
		return invalid("removed-code evidence location")
	case e.Origin != OriginRemoved || e.Text != "" || e.Within != "" || e.Symbol != "" || e.DirectivePath != "" || !e.PackageReference.IsZero():
		return invalid("removed-code evidence attributes")
	case e.ID != ExcerptID(snapshot, e.Path, e.SHA256, e.Start, e.End):
		return invalid("evidence id is not bound to its location")
	}
	return nil
}
