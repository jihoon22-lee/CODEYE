package stagedoc

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Trial holds the intended result sealed before either command was run.
// The observations are single output lines, never a model's paraphrase.
type Trial struct {
	ProblemID       string    `json:"problem_id"`
	Condition       string    `json:"condition"`
	Expected        string    `json:"expected"`
	Control         string    `json:"control"`
	ControlExpected string    `json:"control_expected"`
	PlannedAt       time.Time `json:"planned_at"`
	CommandsAtPlan  int       `json:"commands_at_plan,omitempty"`
	Experiment      string    `json:"experiment,omitempty"`
	Actual          string    `json:"actual,omitempty"`
	Normal          string    `json:"normal,omitempty"`
	ControlActual   string    `json:"control_actual,omitempty"`
}

// AfterPlan checks both clocks. A coarse wall clock can give a command
// and a subsequent plan the same timestamp. The attempt allocates IDs
// in insertion order before the command starts.
func (t Trial) AfterPlan(id string, start time.Time) bool {
	digits, ok := strings.CutPrefix(id, "C")
	n, err := strconv.Atoi(digits)
	return ok && err == nil && strconv.Itoa(n) == digits && t.CommandsAtPlan >= 0 &&
		n > t.CommandsAtPlan && !start.Before(t.PlannedAt)
}

func (t Trial) Observed() bool {
	return t.Experiment != "" && t.Normal != "" && t.Experiment != t.Normal && t.Actual != "" && t.ControlActual != ""
}

// A failed control can signal bad setup. A repeat keeps both inputs
// and expected outputs, and must be followed by two new observations.
func (t Trial) Repeat(at time.Time, n int) (Trial, bool) {
	if !t.Observed() || t.ControlActual == t.ControlExpected || at.Before(t.PlannedAt) || n <= t.CommandsAtPlan {
		return Trial{}, false
	}
	next := Trial{ProblemID: t.ProblemID, Condition: t.Condition, Expected: t.Expected, Control: t.Control, ControlExpected: t.ControlExpected, PlannedAt: at, CommandsAtPlan: n}
	if next.AfterPlan(t.Normal, at) || next.AfterPlan(t.Experiment, at) {
		return Trial{}, false
	}
	return next, true
}

// Supports requires the passing control and the failing condition, joined
// to the two observed commands on the actual verdict.
func (t Trial) Supports(id string, evidence []string) bool {
	return t.ProblemID == id && t.Observed() && t.Actual != t.Expected &&
		t.ControlActual == t.ControlExpected && slices.Contains(evidence, t.Experiment) && slices.Contains(evidence, t.Normal)
}

func TrialText(text string) bool {
	return text != "" && text == strings.TrimSpace(text) && len(text) <= 2048 && !strings.ContainsAny(text, "\r\n\x00")
}

func (d Document) checkTrials() error {
	commands := make(map[string]Command, len(d.Commands))
	for _, c := range d.Commands {
		commands[c.ID] = c
	}
	for _, c := range d.Conversations {
		if len(c.Trials) == 0 {
			continue
		}
		if d.Revision == nil || c.Discarded || !slices.Contains([]string{"test", "app", "load"}, d.Stage) {
			return errors.New("trial outside a QA conversation")
		}
		seen := map[string]Trial{}
		for _, t := range c.Trials {
			if t.ProblemID == "" || t.CommandsAtPlan < 0 || t.PlannedAt.IsZero() || t.PlannedAt.Before(c.StartedAt) || t.PlannedAt.After(c.EndedAt) ||
				!TrialText(t.Condition) || !TrialText(t.Expected) || !TrialText(t.Control) || !TrialText(t.ControlExpected) || t.Condition == t.Control {
				return errors.New("invalid planned trial")
			}
			if first, exists := seen[t.ProblemID]; exists {
				plan, ok := first.Repeat(t.PlannedAt, t.CommandsAtPlan)
				if !ok || plan.Condition != t.Condition || plan.Expected != t.Expected || plan.Control != t.Control || plan.ControlExpected != t.ControlExpected ||
					t.PlannedAt.Before(*commands[first.Experiment].EndedAt) || t.PlannedAt.Before(*commands[first.Normal].EndedAt) {
					return errors.New("invalid repeated trial")
				}
				seen[t.ProblemID] = Trial{} // no further repeats
			} else {
				seen[t.ProblemID] = t
			}
			if t.Normal == "" && t.ControlActual == "" && t.Experiment == "" && t.Actual == "" {
				continue
			}
			if !t.Observed() || !TrialText(t.ControlActual) || !TrialText(t.Actual) {
				return errors.New("incomplete trial observations")
			}
			for _, id := range []string{t.Normal, t.Experiment} {
				cmd, ok := commands[id]
				if !ok || cmd.Conversation != c.Number || !t.AfterPlan(cmd.ID, cmd.StartedAt) || cmd.EndedAt == nil || cmd.EndedAt.Before(cmd.StartedAt) || cmd.EndedAt.After(c.EndedAt) ||
					cmd.State != "exited" || cmd.ExitCode == nil || *cmd.ExitCode != 0 || cmd.Output == nil || cmd.Output.Cut || cmd.Output.NotSaved != "" || cmd.Output.SavedBytes <= 0 {
					return errors.New("trial has no completed observation in its conversation")
				}
			}
		}
	}
	return nil
}
