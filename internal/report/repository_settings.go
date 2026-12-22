package report

import (
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The repository settings file (.codeye.yml, docs/DECISIONS.md A114): what
// it asked for and what it changed in the run. From RepositorySettingsSince
// on every report carries the section; the counts come from the worker's
// record and the report's own filtering, never from prose.

// RepositorySettingsSince is the first builder that reads the settings
// record of the result manifest, leaves the diagnostics it suppresses out
// of the report and writes the repository_settings section.
const RepositorySettingsSince = 34

// SectionRepositorySettings is the overview line and section of the
// settings file.
const SectionRepositorySettings = "repository_settings"

// SettingsNotRecorded: the accepted result manifest holds no settings
// record (a worker that does not read the file) or no result manifest was
// accepted. Nothing was applied that the report knows of.
const SettingsNotRecorded = "not_recorded"

// Report limitations of the settings file. Each is configuration of the
// repository: it repeats with the same source (skipbasis Allowed), except an
// unreadable pull-request base, which may read next time.
const (
	// LimSettingsExcludedFiles (":<n>"): n files of the requested scope were
	// excluded by the settings file and not analysed.
	LimSettingsExcludedFiles = "repository_settings_excluded_files"
	// LimSettingsRulesDisabled: the file turned analyzer rules off.
	LimSettingsRulesDisabled = "repository_settings_rules_disabled"
	// LimSettingsRejected: the file, or some of its entries, was refused.
	LimSettingsRejected = "repository_settings_rejected"
	// LimSettingsUnavailable: a pull-request run could not read the base
	// revision's file and applied no settings.
	LimSettingsUnavailable = "repository_settings_unavailable"
)

// RepositorySettings is the report's settings section.
type RepositorySettings struct {
	// State is a reposettings record state or not_recorded.
	State string `json:"state"`
	// Path is the file the run reads (.codeye.yml at the root).
	Path string `json:"path"`
	// Source is head (the snapshot) or base (a pull request's base commit).
	Source            string `json:"source,omitempty"`
	BaseSHA           string `json:"base_sha,omitempty"`
	SHA256            string `json:"sha256,omitempty"`
	Reason            string `json:"reason,omitempty"`
	HeadSHA256        string `json:"head_sha256,omitempty"`
	PullRequestChange string `json:"pull_request_change,omitempty"`
	// Exclude are the applied exclude patterns in file order, each with the
	// files it excluded first and the diagnostics left out on them.
	Exclude []SettingsExclusion `json:"exclude"`
	// Include is the applied include, with the files of the requested scope
	// outside it; absent without one.
	Include *SettingsInclude `json:"include,omitempty"`
	// DisableRules are the rules turned off, each with the diagnostics left
	// out (those on an excluded file count there).
	DisableRules []SettingsRule           `json:"disable_rules"`
	Rejected     []reposettings.Rejection `json:"rejected"`
	IgnoredFiles []string                 `json:"ignored_files"`
	// ExcludedFiles is the number of files the settings took out of the
	// requested scope (the sum of the exclusions and the include's).
	ExcludedFiles int `json:"excluded_files"`
	// ExcludedModules are the modules no analyzer was planned for because
	// the exclude patterns match all their source (A220); absent without
	// one, and in a report of a worker that did not tell them.
	ExcludedModules []reposettings.ExcludedModule `json:"excluded_modules,omitempty"`
	// SuppressedObservations and SuppressedFindings are the tool
	// diagnostics and tool findings the report leaves out for the settings.
	SuppressedObservations int `json:"suppressed_observations"`
	SuppressedFindings     int `json:"suppressed_findings"`
}

// SettingsExclusion is one exclude pattern's effect.
type SettingsExclusion struct {
	Pattern      string `json:"pattern"`
	Files        int    `json:"files"`
	Observations int    `json:"observations"`
}

// SettingsInclude is the include's effect.
type SettingsInclude struct {
	Paths        []string `json:"paths"`
	OutsideFiles int      `json:"outside_files"`
	Observations int      `json:"observations"`
}

// SettingsRule is one disabled rule's effect.
type SettingsRule struct {
	Analyzer     string `json:"analyzer"`
	Rule         string `json:"rule"`
	Observations int    `json:"observations"`
}

// settingsOf is the section of an accepted result manifest (nil: none was
// accepted) and the settings' effect on the run (nil when nothing
// applies). ok=false: the record disagrees with the snapshot or the pull
// request, and the result manifest is not to be trusted.
func settingsOf(in Input, rm *analysis.ResultManifest, m source.Manifest) (*RepositorySettings, *reposettings.Applied, bool) {
	s := &RepositorySettings{State: SettingsNotRecorded, Path: reposettings.FileName, Exclude: []SettingsExclusion{}, DisableRules: []SettingsRule{},
		Rejected: []reposettings.Rejection{}, IgnoredFiles: []string{}}
	if rm == nil || rm.RepositorySettings == nil {
		return s, nil, true
	}
	rec := *rm.RepositorySettings
	baseSHA := ""
	if in.PullRequest != nil {
		baseSHA = in.PullRequest.BaseSHA
	}
	if !reposettings.Consistent(rec, m, in.PullRequest != nil, baseSHA) {
		return s, nil, false
	}
	s.State, s.Source, s.BaseSHA, s.SHA256, s.Reason, s.HeadSHA256, s.PullRequestChange = rec.State, rec.Source, rec.BaseSHA, rec.SHA256, rec.Reason, rec.HeadSHA256, rec.PullRequestChange
	s.Rejected, s.IgnoredFiles = slices.Clone(rec.Rejected), slices.Clone(rec.IgnoredFiles)
	if rec.State != reposettings.StateApplied {
		return s, nil, rec.ExcludedFiles == 0
	}
	a := rec.Applied(domain.Scope{Kind: in.Run.ScopeKind, Paths: in.Run.ScopePaths})
	for _, p := range rec.Exclude {
		s.Exclude = append(s.Exclude, SettingsExclusion{Pattern: p})
	}
	if len(rec.Include) > 0 {
		s.Include = &SettingsInclude{Paths: slices.Clone(rec.Include)}
	}
	for _, r := range rec.DisableRules {
		s.DisableRules = append(s.DisableRules, SettingsRule{Analyzer: r.Analyzer, Rule: r.Rule})
	}
	for _, e := range m.Entries {
		if (e.Kind != "file" && e.Kind != "lfs_pointer") || e.ExcludedReason != "" {
			continue
		}
		switch i := a.Exclusion(e.Path); {
		case i == reposettings.OutsideInclude && s.Include != nil:
			s.Include.OutsideFiles++
			s.ExcludedFiles++
		case i >= 0:
			s.Exclude[i].Files++
			s.ExcludedFiles++
		}
	}
	if s.ExcludedFiles != rec.ExcludedFiles || !excludedModulesHold(rec.ExcludedModules, m, a) {
		return s, nil, false
	}
	s.ExcludedModules = slices.Clone(rec.ExcludedModules)
	if !a.Active() {
		return s, nil, true
	}
	return s, a, true
}

// excludedModulesHold reports that every module holds a source file of its
// language that an exclude pattern of a matches. Which files are a module's
// own is the plan's to say: a module inside another is not the outer one's.
func excludedModulesHold(modules []reposettings.ExcludedModule, m source.Manifest, a *reposettings.Applied) bool {
	if len(modules) == 0 {
		return true
	}
	out := source.Manifest{}
	for _, e := range m.Entries {
		if a.Exclusion(e.Path) >= 0 {
			out.Entries = append(out.Entries, e)
		}
	}
	return !slices.ContainsFunc(modules, func(x reposettings.ExcludedModule) bool {
		scope := domain.Scope{Kind: "full"}
		if x.Path != "." {
			scope = domain.Scope{Kind: "paths", Paths: []string{x.Path}}
		}
		return pack.SourceFiles(out, scope)[x.Ecosystem] == 0
	})
}

// settingsFilter leaves out of one analyzer contribution the diagnostics
// the settings suppress: those on an excluded file and those of a disabled
// rule, and the tool findings that rest on them alone. A secrets task is
// never filtered (A114). The counts go to s.
func settingsFilter(c *Contribution, task string, a *reposettings.Applied, s *RepositorySettings) {
	if a == nil || c.Review != nil || obsdoc.IsSecretTask(task) || len(c.Observations) == 0 {
		return
	}
	dropped := map[string]bool{}
	kept := c.Observations[:0:0]
	for _, o := range c.Observations {
		path := ""
		if o.Location != nil {
			path = o.Location.Path
		}
		switch i := a.Exclusion(path); {
		case path != "" && i == reposettings.OutsideInclude && s.Include != nil:
			s.Include.Observations++
		case path != "" && i >= 0:
			s.Exclude[i].Observations++
		case a.RuleDisabled(o.Tool, o.RuleID):
			for j := range s.DisableRules {
				if s.DisableRules[j].Analyzer == o.Tool && s.DisableRules[j].Rule == o.RuleID {
					s.DisableRules[j].Observations++
				}
			}
		default:
			kept = append(kept, o)
			continue
		}
		dropped[o.ID] = true
		s.SuppressedObservations++
	}
	if len(dropped) == 0 {
		return
	}
	c.Observations = kept
	findings := c.Findings[:0:0]
	for _, f := range c.Findings {
		if len(f.ObservationIDs) > 0 && !slices.ContainsFunc(f.ObservationIDs, func(id string) bool { return !dropped[id] }) {
			s.SuppressedFindings++
			continue
		}
		findings = append(findings, f)
	}
	c.Findings = findings
}

// settingsLimitations are the report limitations of the section.
func settingsLimitations(s *RepositorySettings) []string {
	var out []string
	if s.ExcludedFiles > 0 {
		out = append(out, LimSettingsExcludedFiles+":"+itoa(s.ExcludedFiles))
	}
	if len(s.DisableRules) > 0 {
		out = append(out, LimSettingsRulesDisabled)
	}
	if s.State == reposettings.StateRejected || len(s.Rejected) > 0 {
		out = append(out, LimSettingsRejected)
	}
	if s.State == reposettings.StateUnavailable {
		out = append(out, LimSettingsUnavailable)
	}
	return out
}

// settingsLine reports whether the overview has a settings line: whenever
// a settings file was there to read or a pull request changes it.
func settingsLine(s *RepositorySettings) bool {
	return s != nil && (s.State != reposettings.StateAbsent && s.State != SettingsNotRecorded || s.PullRequestChange == reposettings.ChangeChanged)
}

func boolCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

// settingsStates are the section states.
var settingsStates = []string{reposettings.StateApplied, reposettings.StateAbsent, reposettings.StateIgnored, reposettings.StateRejected, reposettings.StateUnavailable, SettingsNotRecorded}

// validRepositorySettings checks the section's shape and that its counts
// add up. Build writes it from RepositorySettingsSince on; a report of an
// earlier builder has none, and a report without it applied no settings
// the report knows of.
func validRepositorySettings(r Report) error {
	s := r.RepositorySettings
	if s == nil {
		return nil
	}
	if !slices.Contains(settingsStates, s.State) || s.Path != reposettings.FileName || s.Exclude == nil || s.DisableRules == nil || s.Rejected == nil || s.IgnoredFiles == nil {
		return invalidf("repository settings section is invalid")
	}
	files, observations := 0, 0
	for _, x := range s.Exclude {
		if x.Pattern == "" || x.Files < 0 || x.Observations < 0 {
			return invalidf("repository settings exclusion is invalid")
		}
		files, observations = files+x.Files, observations+x.Observations
	}
	if s.Include != nil {
		if len(s.Include.Paths) == 0 || s.Include.OutsideFiles < 0 || s.Include.Observations < 0 {
			return invalidf("repository settings include is invalid")
		}
		files, observations = files+s.Include.OutsideFiles, observations+s.Include.Observations
	}
	for _, x := range s.DisableRules {
		if x.Analyzer == "" || x.Rule == "" || x.Observations < 0 {
			return invalidf("repository settings rule is invalid")
		}
		observations += x.Observations
	}
	for i, x := range s.ExcludedModules {
		if x.Ecosystem == "" || x.Path == "" || len(s.Exclude) == 0 || s.ExcludedFiles == 0 || i > 0 && reposettings.CompareModules(s.ExcludedModules[i-1], x) >= 0 {
			return invalidf("repository settings excluded module is invalid")
		}
	}
	applied := s.State == reposettings.StateApplied
	if files != s.ExcludedFiles || observations != s.SuppressedObservations || s.SuppressedFindings < 0 ||
		!applied && (len(s.Exclude) > 0 || s.Include != nil || len(s.DisableRules) > 0 || s.SuppressedObservations > 0 || s.SuppressedFindings > 0) {
		return invalidf("repository settings counts do not add up")
	}
	return nil
}

// SettingsEffect is the effect of an applied settings section on a run of
// the requested scope, rebuilt from the report alone (comparisons, pull
// request comments); nil when the section applied nothing.
func SettingsEffect(s *RepositorySettings, requested domain.Scope) *reposettings.Applied {
	if s == nil || s.State != reposettings.StateApplied {
		return nil
	}
	var set reposettings.Settings
	for _, x := range s.Exclude {
		set.Exclude = append(set.Exclude, x.Pattern)
	}
	if s.Include != nil {
		set.Include = s.Include.Paths
	}
	for _, x := range s.DisableRules {
		set.DisableRules = append(set.DisableRules, reposettings.Rule{Analyzer: x.Analyzer, Rule: x.Rule})
	}
	a := reposettings.Build(set, requested)
	if !a.Active() {
		return nil
	}
	return a
}
