package report

import (
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
)

// settingsBlock is the repository settings section of both layouts: what
// the file asked for, what each entry took out of the run, what was refused
// and why. Every number is read from the stored section.
func settingsBlock(r Report, l Locale) (secBlock, bool) {
	s := r.RepositorySettings
	if s == nil {
		return secBlock{}, false
	}
	b := secBlock{ID: SectionRepositorySettings, Title: lab(l, "section", SectionRepositorySettings)}
	b.Parts = append(b.Parts, secPart{Paras: settingsParas(s, l)})
	if len(s.Exclude) > 0 {
		t := &secTable{Head: []string{l.Label("settings.col.pattern"), l.Label("settings.col.files"), l.Label("settings.col.observations")}}
		for _, x := range s.Exclude {
			t.Rows = append(t.Rows, []secCell{code(x.Pattern), num(x.Files), num(x.Observations)})
		}
		b.Parts = append(b.Parts, secPart{Heading: l.Label("settings.exclude"), Table: t})
	}
	if len(s.ExcludedModules) > 0 {
		t := &secTable{Head: []string{l.Label("settings.col.language"), l.Label("settings.col.module")}}
		for _, x := range s.ExcludedModules {
			t.Rows = append(t.Rows, []secCell{txt(lab(l, "inspection.language", x.Ecosystem)), moduleCell(x.Path, l)})
		}
		b.Parts = append(b.Parts, secPart{Heading: l.Label("settings.excluded_modules"), Table: t})
	}
	if in := s.Include; in != nil {
		b.Parts = append(b.Parts, secPart{Heading: l.Label("settings.include"),
			Paras: []string{tf(l, "settings.include_line", strings.Join(in.Paths, ", "), in.OutsideFiles, in.Observations)}})
	}
	if len(s.DisableRules) > 0 {
		t := &secTable{Head: []string{l.Label("settings.col.analyzer"), l.Label("settings.col.rule"), l.Label("settings.col.observations")}}
		for _, x := range s.DisableRules {
			t.Rows = append(t.Rows, []secCell{code(x.Analyzer), code(x.Rule), num(x.Observations)})
		}
		b.Parts = append(b.Parts, secPart{Heading: l.Label("settings.disable_rules"), Table: t})
	}
	if len(s.Rejected) > 0 {
		t := &secTable{Head: []string{l.Label("settings.col.entry"), l.Label("settings.col.value"), l.Label("settings.col.reason")}}
		for _, x := range s.Rejected {
			entry := x.Entry
			if x.Analyzer != "" {
				entry += " · " + x.Analyzer
			}
			if x.Index >= 0 {
				entry += " #" + strconv.Itoa(x.Index+1)
			}
			value := x.Value
			if value == "" {
				value = "-"
			}
			t.Rows = append(t.Rows, []secCell{code(entry), code(value), txt(lab(l, "settings_reason", x.Reason))})
		}
		b.Parts = append(b.Parts, secPart{Heading: l.Label("settings.rejected"), Paras: []string{l.Label("settings.rejected_lead")}, Table: t})
	}
	if len(s.IgnoredFiles) > 0 {
		var items []secItem
		for _, p := range s.IgnoredFiles {
			items = append(items, secItem{Text: p})
		}
		b.Parts = append(b.Parts, listPart(l.Label("settings.ignored_files"), items, ""))
	}
	return b, true
}

// moduleCell is a module's directory, the root in words.
func moduleCell(p string, l Locale) secCell {
	if p == "." {
		return txt(l.Label("settings.module_root"))
	}
	return code(p)
}

// settingsParas are the section's sentences: the state, and for a pull
// request where the file came from and whether the pull request changes it.
func settingsParas(s *RepositorySettings, l Locale) []string {
	digest := ""
	if s.SHA256 != "" {
		digest = s.SHA256[:12]
	}
	var out []string
	switch s.State {
	case reposettings.StateApplied:
		out = append(out, tf(l, "settings.applied", digest, s.ExcludedFiles, s.SuppressedObservations, s.SuppressedFindings))
		if s.ExcludedFiles > 0 {
			out = append(out, l.Label("settings.excluded_not_clean"))
		}
	case reposettings.StateIgnored:
		if digest == "" {
			// A pull request whose base was not read.
			out = append(out, l.Label("settings.ignored_unread"))
		} else {
			out = append(out, tf(l, "settings.ignored", digest))
		}
	case reposettings.StateRejected:
		out = append(out, tf(l, "settings.file_rejected", lab(l, "settings_reason", s.Reason)))
	case reposettings.StateUnavailable:
		out = append(out, tf(l, "settings.unavailable", lab(l, "settings_reason", s.Reason)))
	case SettingsNotRecorded:
		out = append(out, l.Label("settings.not_recorded"))
	default:
		out = append(out, l.Label("settings.absent"))
	}
	if s.Source == reposettings.SourceBase {
		out = append(out, tf(l, "settings.from_base", short(s.BaseSHA)))
		switch s.PullRequestChange {
		case reposettings.ChangeChanged:
			out = append(out, l.Label("settings.pr_changed"))
		case reposettings.ChangeUnknown:
			out = append(out, l.Label("settings.pr_change_unknown"))
		}
	}
	if s.State == reposettings.StateApplied || s.State == reposettings.StateIgnored {
		out = append(out, l.Label("settings.secrets_exempt"))
	}
	return out
}
