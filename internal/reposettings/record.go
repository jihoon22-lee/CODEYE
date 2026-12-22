package reposettings

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Record states.
const (
	// StateApplied: the file was read and its valid entries applied
	// (Rejected lists the others).
	StateApplied = "applied"
	// StateAbsent: no settings file where the run reads it.
	StateAbsent = "absent"
	// StateIgnored: the project's ignore_repository_settings switch is on;
	// the file was read (SHA256) and nothing of it applied.
	StateIgnored = "ignored_by_project"
	// StateRejected: the file as a whole was refused (Reason).
	StateRejected = "rejected"
	// StateUnavailable: a pull-request run could not read the base
	// revision's file (Reason); the run applies no settings.
	StateUnavailable = "unavailable"
)

// Where a run reads the file (Record.Source).
const (
	SourceHead = "head" // the snapshot (branch, local folder)
	SourceBase = "base" // the pull request's pinned base commit
)

// Why a pull-request run has no base settings (Record.Reason of
// StateUnavailable).
const (
	// ReasonBaseUnavailable: the host did not serve the base commit.
	ReasonBaseUnavailable = "base_unavailable"
	// ReasonBaseUnreadable: git could not list or read the file at base.
	ReasonBaseUnreadable = "base_unreadable"
	// ReasonBaseNotRecorded: the snapshot has no base settings record (a
	// snapshot taken before them, or a controller that sends no base).
	ReasonBaseNotRecorded = "base_not_recorded"
)

// How a pull request changes the settings file (Record.PullRequestChange).
const (
	ChangeChanged   = "changed"
	ChangeUnchanged = "unchanged"
	ChangeUnknown   = "unknown"
)

// Record is what the worker writes into the result manifest
// (repository_settings): where the file came from, its digest, the entries
// applied and refused, and the number of snapshot files excluded. The
// report builder rebuilds the effect from it (Build) and checks the count.
type Record struct {
	State  string `json:"state"`
	Source string `json:"source"`
	// BaseSHA is the base commit read for a pull-request run.
	BaseSHA string `json:"base_sha,omitempty"`
	// SHA256 is the digest of the file bytes read ("" when there is none).
	SHA256 string `json:"sha256,omitempty"`
	Reason string `json:"reason,omitempty"`
	// HeadSHA256 and PullRequestChange: for a pull-request run, the digest
	// of the head snapshot's file ("" when absent) and whether the pull
	// request changes the file.
	HeadSHA256        string      `json:"head_sha256,omitempty"`
	PullRequestChange string      `json:"pull_request_change,omitempty"`
	Exclude           []string    `json:"exclude"`
	Include           []string    `json:"include"`
	DisableRules      []Rule      `json:"disable_rules"`
	Rejected          []Rejection `json:"rejected"`
	// IgnoredFiles are other files named like the settings file (in
	// subdirectories, or .codeye.yaml); they are never read.
	IgnoredFiles  []string `json:"ignored_files"`
	ExcludedFiles int      `json:"excluded_files"`
	// ExcludedModules are the modules whose every source file the exclude
	// patterns match: their analyzers were not planned (A220). Absent when
	// there is none, or when the controller does not read them.
	ExcludedModules []ExcludedModule `json:"excluded_modules,omitempty"`
}

// ExcludedModule is a module the settings leave out as a whole: its
// language ecosystem and its directory ("." the project's root).
type ExcludedModule struct {
	Ecosystem string `json:"ecosystem"`
	Path      string `json:"path"`
}

// CompareModules orders excluded modules by ecosystem, then path.
func CompareModules(a, b ExcludedModule) int {
	return cmp.Or(strings.Compare(a.Ecosystem, b.Ecosystem), strings.Compare(a.Path, b.Path))
}

// Settings is the record's applied entries.
func (r Record) Settings() Settings {
	return Settings{Exclude: r.Exclude, Include: r.Include, DisableRules: r.DisableRules, Rejected: r.Rejected}
}

// Applied is the record's effect on a run whose requested scope is requested.
func (r Record) Applied(requested domain.Scope) *Applied {
	if r.State != StateApplied {
		return Build(Settings{}, requested)
	}
	return Build(r.Settings(), requested)
}

var (
	hex64        = regexp.MustCompile(`^[0-9a-f]{64}$`)
	objectID     = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	reasonCode   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	ecosystem    = regexp.MustCompile(`^[a-z][a-z0-9]{0,31}$`)
	entryPattern = regexp.MustCompile(`^(?:version|exclude|include|disable_rules|key)$`)
)

var errRecord = errors.New("repository settings record is invalid")

// Validate checks a record's structure: the closed vocabularies, the
// bounds, and that every applied entry is one Parse would accept.
func (r Record) Validate() error {
	bad := func(ok bool) bool { return !ok }
	switch {
	case !slices.Contains([]string{StateApplied, StateAbsent, StateIgnored, StateRejected, StateUnavailable}, r.State),
		r.Source != SourceHead && r.Source != SourceBase,
		r.BaseSHA != "" && !objectID.MatchString(r.BaseSHA),
		(r.Source == SourceBase) != (r.BaseSHA != ""),
		r.SHA256 != "" && !hex64.MatchString(r.SHA256),
		r.HeadSHA256 != "" && !hex64.MatchString(r.HeadSHA256),
		r.Reason != "" && !reasonCode.MatchString(r.Reason),
		r.Exclude == nil || r.Include == nil || r.DisableRules == nil || r.Rejected == nil || r.IgnoredFiles == nil,
		len(r.Exclude) > MaxPatterns, len(r.Include) > MaxIncludePaths, len(r.DisableRules) > MaxRules,
		len(r.Rejected) > MaxRejected, len(r.IgnoredFiles) > MaxIgnoredFiles, r.ExcludedFiles < 0:
		return errRecord
	}
	if r.Source == SourceBase {
		if !slices.Contains([]string{ChangeChanged, ChangeUnchanged, ChangeUnknown}, r.PullRequestChange) {
			return errRecord
		}
	} else if r.PullRequestChange != "" || r.HeadSHA256 != "" {
		return errRecord
	}
	// What each state carries.
	withFile := r.SHA256 != ""
	settings := len(r.Exclude)+len(r.Include)+len(r.DisableRules)+len(r.Rejected) > 0 || r.ExcludedFiles > 0
	switch r.State {
	case StateApplied:
		if bad(withFile) || r.Reason != "" {
			return errRecord
		}
	case StateAbsent:
		if withFile || r.Reason != "" || settings {
			return errRecord
		}
	case StateIgnored:
		// A pull request whose base was not read has no digest.
		if bad(withFile) && r.Source != SourceBase || r.Reason != "" || settings {
			return errRecord
		}
	case StateRejected:
		if r.Reason == "" || settings {
			return errRecord
		}
	case StateUnavailable:
		if r.Source != SourceBase || r.Reason == "" || withFile || settings {
			return errRecord
		}
	}
	spent := 0
	for i, p := range r.Exclude {
		c, why := compilePattern(p)
		if spent += c.cost; why != "" || slices.Contains(r.Exclude[:i], p) || spent > MaxPatternCost {
			return errRecord
		}
	}
	for i, p := range r.Include {
		if domain.ValidateEvidencePath(p) != nil || slices.Contains(r.Include[:i], p) {
			return errRecord
		}
	}
	for i, x := range r.DisableRules {
		if !analyzerPattern.MatchString(x.Analyzer) || !rulePattern.MatchString(x.Rule) || slices.Contains(r.DisableRules[:i], x) {
			return errRecord
		}
	}
	for _, x := range r.Rejected {
		if !entryPattern.MatchString(x.Entry) || !reasonCode.MatchString(x.Reason) || x.Index < -1 || (x.Value != "" && SafeValue(x.Value) != x.Value) ||
			(x.Analyzer != "" && (x.Entry != KeyDisableRules || !analyzerPattern.MatchString(x.Analyzer))) {
			return errRecord
		}
	}
	if len(r.ExcludedModules) > 0 && (r.State != StateApplied || len(r.Exclude) == 0 || r.ExcludedFiles == 0) {
		return errRecord
	}
	for i, x := range r.ExcludedModules {
		if !ecosystem.MatchString(x.Ecosystem) || (x.Path != "." && domain.ValidateEvidencePath(x.Path) != nil) ||
			(i > 0 && CompareModules(r.ExcludedModules[i-1], x) >= 0) {
			return errRecord
		}
	}
	for i, p := range r.IgnoredFiles {
		if domain.ValidateEvidencePath(p) != nil || (i > 0 && r.IgnoredFiles[i-1] >= p) {
			return errRecord
		}
	}
	return nil
}
