package stagedoc

import (
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

func TestTrialFollowsRecordedCommandOrder(t *testing.T) {
	now := time.Unix(18000, 0).UTC()
	plan := Trial{PlannedAt: now, CommandsAtPlan: 9}
	for _, id := range []string{"C1", "C9", "C010", "C-1", "C", "A11"} {
		if plan.AfterPlan(id, now) {
			t.Errorf("accepted earlier or invalid command %s at equal time", id)
		}
	}
	if !plan.AfterPlan("C10", now) || plan.AfterPlan("C11", now.Add(-time.Nanosecond)) || plan.AfterPlan("C9", now.Add(time.Second)) {
		t.Fatal("both recorded order and command time must support the observation")
	}
}

func TestTrialBindsTwoCompletedObservationsToItsPlan(t *testing.T) {
	base := sample()
	base.Stage, base.TaskKey = "test", "stage.test"
	rev := domain.NewAnalysisRevision(strings.Repeat("a", 64))
	base.Revision, base.GuideSHA256 = &rev, rev.GuideSHA256
	base.Conversations[0].Role, base.Conversations[0].WorkKey = "functional", "test.functional.1"
	base.Conversations[0].StartedAt = base.StartedAt
	base.Commands = append(base.Commands, base.Commands[0])
	base.Commands[1].ID = "C2"
	plan := Trial{ProblemID: "limit", Condition: "초과", Control: "이내", Expected: "reject", Actual: "pass", ControlExpected: "pass", ControlActual: "pass", Experiment: "C1", Normal: "C2", PlannedAt: base.StartedAt.Add(time.Second)}
	for _, variant := range []string{"valid", "planned", "zero", "swapped", "twice", "foreign", "not_started", "failed", "late", "before_plan", "missing", "draft", "discarded", "unversioned"} {
		t.Run(variant, func(t *testing.T) {
			d := base
			d.Commands = append([]Command(nil), base.Commands...)
			d.Conversations = append([]Conversation(nil), base.Conversations...)
			x := plan
			switch variant {
			case "planned":
				x.Experiment, x.Normal, x.Actual, x.ControlActual = "", "", "", ""
			case "zero":
				x.PlannedAt = time.Time{}
			case "swapped":
				x.Experiment = x.Normal
			case "twice":
				x.Control = x.Condition
			case "foreign":
				d.Commands[1].Conversation = 2
			case "not_started":
				d.Commands[0].State = "not_started"
			case "failed":
				code := 1
				d.Commands[0].ExitCode = &code
			case "before_plan":
				x.CommandsAtPlan = 1
				d.Commands[0].StartedAt = x.PlannedAt
			case "late":
				x.PlannedAt = d.EndedAt.Add(time.Second)
			case "missing":
				d.Commands[0].Output = nil
			case "draft":
				x.ControlActual = ""
			case "discarded":
				d.Conversations[0].Discarded = true
			case "unversioned":
				d.Revision = nil
			}
			d.Conversations[0].Trials = []Trial{x}
			if err := d.checkTrials(); (err == nil) != (variant == "valid" || variant == "planned") {
				t.Fatalf("%s: %v", variant, err)
			}
		})
	}
}
