package prcomment

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// staged is the middle of the result comment of an analysis by stages
// (docs/GITHUB.md#결과-댓글): how many problems of the pull request each
// result item holds, the ones to see first, how many lie outside the change,
// and the stages that were not done with their reasons.
func staged(b *strings.Builder, in Input) {
	r, a := in.Report, in.Report.Analysis
	if s := r.PullRequest; s != nil {
		switch c := s.Change; {
		case c == nil || c.State == report.ChangeNotRecorded:
			b.WriteString("- " + msg("staged.not_recorded") + "\n")
		case c.State == report.ChangeUnavailable:
			fmt.Fprintf(b, "- "+msg("staged.whole_files")+"\n", s.Review.Reviewable)
		default:
			fmt.Fprintf(b, "- "+msg("staged.files")+"\n", c.FilesChanged, c.LinesAdded, c.LinesRemoved)
		}
	}
	for _, line := range settingsLines(r, in.Pin) {
		b.WriteString("- " + line + "\n")
	}
	label := report.Korean.Label
	fmt.Fprintf(b, "\n| %s | %s |\n|---|---|\n", label("analysis.col.item"), label("analysis.field.result"))
	row := func(item, result string) { fmt.Fprintf(b, "| %s | %s |\n", label("analysis.item."+item), result) }
	problems := func(item string) {
		x := a.Results.Of(item)
		out := fmt.Sprintf(label("analysis.count"), x.Count)
		if x.Folded > 0 {
			out += fmt.Sprintf(msg("staged.folded"), x.Folded)
			if r.SharedPriorities() {
				out += " · " + fmt.Sprintf(label("analysis.listed"), x.Count-x.Folded)
			}
		}
		if x.Unconfirmed > 0 {
			out += " · " + fmt.Sprintf(label("analysis.unconfirmed"), x.Unconfirmed)
		}
		row(item, out)
	}
	problems(report.ItemError)
	problems(report.ItemVulnerability)
	i := a.Results.Implementation
	row("implementation", fmt.Sprintf("%s %d · %s %d · %s %d", label("analysis.value.works"), i.Works, label("analysis.value.broken"), i.Broken, label("analysis.value.unchecked"), i.Unchecked))
	problems(report.ItemDocGap)
	problems(report.ItemImprovement)
	row("not_done", fmt.Sprintf(label("analysis.count"), a.Results.NotDone.Count))
	b.WriteString("\n")
	if n := a.ToolResultsUnread(); n > 0 {
		fmt.Fprintf(b, msg("staged.tools_unread")+"\n\n", n)
	}

	if first := report.FirstProblems(*r); len(first) > 0 {
		b.WriteString("#### " + label("analysis.first") + "\n\n")
		for i, f := range first[:min(len(first), maxFindings)] {
			fmt.Fprintf(b, "%d. **[%s] %s**", i+1, severity(f.Severity), oneLine(f.Title))
			if len(f.Locations) > 0 {
				b.WriteString(" — " + place(f.Locations[0].Path, f.Locations[0].StartLine))
			}
			if f.Problem.Verdict == report.VerdictUnconfirmed {
				b.WriteString(" · " + label("analysis.value.unconfirmed"))
			}
			if in.OnLines[f.ID] {
				b.WriteString(" · " + msg("on_lines"))
			}
			if link := FindingLink(in.PublicOrigin, in.ProjectID, in.RunID, f.ID); link != "" {
				b.WriteString(" · [" + msg("finding_link") + "](" + link + ")")
			}
			b.WriteString("\n")
			if impact := oneLine(f.Impact); impact != "" {
				b.WriteString("   " + impact + "\n")
			}
		}
		b.WriteString("\n")
	}
	outside := 0
	for _, item := range report.ProblemItems {
		outside += len(a.Results.Of(item).OutsideFindingIDs)
	}
	if outside > 0 {
		fmt.Fprintf(b, msg("staged.outside")+"\n\n", outside)
	}
	if line := inlineLine(in.Inline, true); line != "" {
		b.WriteString(line + "\n\n")
	}
	if line := earlierLine(in.NotFoundAgain); line != "" {
		b.WriteString(line + "\n\n")
	}
	if lines := undoneStages(a); len(lines) > 0 {
		b.WriteString("#### " + msg("staged.not_done") + "\n\n")
		for _, line := range lines {
			b.WriteString("- " + line + "\n")
		}
		b.WriteString("\n")
	}
}

// undoneStages are the stages that were not done or done in part, the ones
// with one reason on one line, and the names of those the change gave
// nothing to look at.
func undoneStages(a *report.Analysis) []string {
	type why struct{ status, reason, unblock string }
	names := map[why][]string{}
	var order []why
	var none []string
	for _, s := range a.Stages {
		switch s.Status {
		case report.StageNotApplicable:
			none = append(none, plain(s.Title))
		case report.StageNotDone, report.StagePartial:
			k := why{s.Status, s.Reason, s.Unblock}
			if names[k] == nil {
				order = append(order, k)
			}
			names[k] = append(names[k], plain(s.Title))
		}
	}
	slices.SortStableFunc(order, func(x, y why) int { return strings.Compare(statusOrder[x.status], statusOrder[y.status]) })
	var out []string
	for _, k := range order {
		line := fmt.Sprintf("%s(%s): %s", strings.Join(names[k], ", "), report.Korean.Label("analysis.value."+k.status), strings.TrimRight(oneLine(k.reason), "."))
		if k.unblock != "" {
			line += ". " + fmt.Sprintf(msg("staged.unblock"), strings.TrimRight(oneLine(k.unblock), "."))
		}
		out = append(out, line)
	}
	if len(none) > 0 {
		out = append(out, fmt.Sprintf(msg("staged.not_applicable"), strings.Join(none, ", ")))
	}
	return out
}

var statusOrder = map[string]string{report.StageNotDone: "0", report.StagePartial: "1"}
