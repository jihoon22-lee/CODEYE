package record

import (
	"regexp"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// How much of a pull request's change the requests of a review carried,
// from the most to the least (docs/REPORT.md#변경-범위).
const (
	// ChangeLevelFull: the changed files with their hunks and the removed
	// lines.
	ChangeLevelFull = "full"
	// ChangeLevelMap: the changed files with their hunks.
	ChangeLevelMap = "map"
	// ChangeLevelFiles: the changed files with their status and counts.
	ChangeLevelFiles = "files"
	// ChangeLevelCounts: the totals.
	ChangeLevelCounts = "counts"
	// ChangeLevelNone: nothing of the change.
	ChangeLevelNone = "none"
)

var changeLevels = []string{ChangeLevelFull, ChangeLevelMap, ChangeLevelFiles, ChangeLevelCounts, ChangeLevelNone}

// ChangeLevelRank orders levels (0 the most); -1 for an unknown one.
func ChangeLevelRank(level string) int { return slices.Index(changeLevels, level) }

// Why the merge-base text of files was not scanned
// (BaseScanRef.NotScannedReasons; the node's codes,
// internal/worker/source/base_scan.go).
var baseNotScannedReasons = []string{"blob_unavailable", "not_recorded", "path_not_read", "scan_failed", "size_budget", "time_budget", "tool_not_configured"}

// BaseScanRef is the secrets scan of the merge-base text of the changed
// files whose removed lines a model may be shown (A116), as counts. A
// file's state is the analyzer's (clean, flagged) or not scanned. Of a
// flagged file the base path and the rule IDs are named, so that the owner
// can act on a credential still in the history; the matched text and the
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

// Whether the requests carried the pull request's description.
const (
	DescriptionSent      = "sent"
	DescriptionTruncated = "truncated"
	DescriptionNone      = "none"
	DescriptionWithheld  = "withheld"
)
