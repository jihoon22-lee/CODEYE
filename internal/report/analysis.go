package report

import (
	"fmt"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// AnalysisSince is the first builder that reads the records of a stages run
// (docs/REPORT.md#분석-결과): the report of such a run starts with the
// analysis, its problems are findings, and the static analysis stage's
// judgements and the recheck decide where a tool result stands.
const AnalysisSince = 43

// SeldomFoldedSince is the first builder whose problems say how often they
// happen: the recheck argues every problem again, the improvements too, and
// the ones that are rare or do not happen now stand folded below the others
// of their item.
const SeldomFoldedSince = 44

// SharedPrioritiesSince is the first builder that joins identical problems
// across stages and derives the opening and summary from analysis.priorities.
const SharedPrioritiesSince = 45

// Analysis is the first part of a stages run's report: the thirteen stages,
// the six result items and the records behind them. Every number is counted
// from the stages' records; every text is the model's.
type Analysis struct {
	Assessment *Assessment `json:"assessment,omitempty"`
	Overview   string      `json:"overview,omitempty"`
	// Earlier is absent for an analysis that went on from none.
	Earlier    *AnalysisEarlier   `json:"earlier,omitempty"`
	Stages     []AnalysisStage    `json:"stages"`
	Results    AnalysisResults    `json:"results"`
	Priorities []AnalysisPriority `json:"priorities"`
	Checklist  []AnalysisChecked  `json:"checklist"`
	Promises   []AnalysisPromise  `json:"promises"`
	Recipes    []AnalysisRecipe   `json:"recipes"`
	Commands   []AnalysisCommand  `json:"commands"`
}

// AnalysisEarlier is the analysis this one went on from, with how many of the
// problems listed in the result items this one found (New) and how many come
// from it, by what became of them (ProblemEarlier.State). The Fixed ones are
// listed apart (AnalysisProblems.FixedFindingIDs); those found wrong or hidden
// by a person are counted in none.
type AnalysisEarlier struct {
	RunID string `json:"run_id"`
	// FinishedAt is when that analysis ended.
	FinishedAt string `json:"finished_at"`
	New        int    `json:"new"`
	Kept       int    `json:"kept"`
	Confirmed  int    `json:"confirmed"`
	Fixed      int    `json:"fixed"`
	NotChecked int    `json:"not_checked"`
}

// Carried is how many of the listed problems the last analysis left.
func (e AnalysisEarlier) Carried() int { return e.Kept + e.Confirmed + e.NotChecked }

// Stage statuses of the analysis.
const (
	StageDone          = "done"
	StagePartial       = "partial"
	StageNotDone       = "not_done"
	StageNotApplicable = "not_applicable"
)

// StageRecordMissing is AnalysisStage.DecidedBy of a stage whose task left
// no record the report could read: the run ended before it.
const StageRecordMissing = "stage_record_missing"

// AnalysisStage is one stage: how it ended and how much it did.
type AnalysisStage struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Order     int    `json:"order"`
	TaskKey   string `json:"task_key"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	Unblock   string `json:"unblock,omitempty"`
	DecidedBy string `json:"decided_by"`
	Condition string `json:"condition,omitempty"`
	Recorded  bool   `json:"recorded"`
	StartedAt string `json:"started_at,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
	// GuideSHA256 is the guide the stage worked by, Models the models that
	// answered its conversations.
	GuideSHA256 string              `json:"guide_sha256,omitempty"`
	Models      []AnalysisModel     `json:"models,omitempty"`
	Counts      AnalysisStageCounts `json:"counts"`
	// Records are the stage's lists that have no place of their own in the
	// report, as the stage recorded them (docs/REPORT.md#분석-결과).
	Records map[string][]map[string]any `json:"records,omitempty"`
}

type AnalysisModel struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

type AnalysisStageCounts struct {
	Conversations  int `json:"conversations"`
	Commands       int `json:"commands"`
	CommandsFailed int `json:"commands_failed"`
	Screens        int `json:"screens"`
	Records        int `json:"records"`
	Problems       int `json:"problems"`
}

// AnalysisResults are the result items in the order a reader sees them.
type AnalysisResults struct {
	Error          AnalysisProblems       `json:"error"`
	Vulnerability  AnalysisProblems       `json:"vulnerability"`
	Implementation AnalysisImplementation `json:"implementation"`
	DocGap         AnalysisProblems       `json:"doc_gap"`
	Improvement    AnalysisProblems       `json:"improvement"`
	NotDone        AnalysisNotDone        `json:"not_done"`
}

// Result items that hold problems.
const (
	ItemError         = "error"
	ItemVulnerability = "vulnerability"
	ItemDocGap        = "doc_gap"
	ItemImprovement   = "improvement"
)

// ProblemItems are the result items of problems in the order a reader sees
// them.
var ProblemItems = []string{ItemError, ItemVulnerability, ItemDocGap, ItemImprovement}

// Of is the result item of problems with that name; nil for any other name.
func (r *AnalysisResults) Of(item string) *AnalysisProblems {
	switch item {
	case ItemError:
		return &r.Error
	case ItemVulnerability:
		return &r.Vulnerability
	case ItemDocGap:
		return &r.DocGap
	case ItemImprovement:
		return &r.Improvement
	}
	return nil
}

// AnalysisProblems is one result item of problems. FindingIDs are in the
// order they are shown: the confirmed ones, the Unconfirmed ones, and the
// Folded ones, which are rare or do not happen now, confirmed or not (builder
// SeldomFoldedSince on). WrongFindingIDs were argued again and found wrong,
// FixedFindingIDs were found by an earlier analysis and are no longer there,
// HiddenFindingIDs are hidden by a person's judgement, and OutsideFindingIDs,
// of a pull request's analysis, have no place near what it changes.
type AnalysisProblems struct {
	Text              string                 `json:"text,omitempty"`
	Count             int                    `json:"count"`
	Unconfirmed       int                    `json:"unconfirmed"`
	Folded            int                    `json:"folded,omitempty"`
	FindingIDs        []string               `json:"finding_ids"`
	WrongFindingIDs   []string               `json:"wrong_finding_ids"`
	FixedFindingIDs   []string               `json:"fixed_finding_ids,omitempty"`
	HiddenFindingIDs  []string               `json:"hidden_finding_ids,omitempty"`
	OutsideFindingIDs []string               `json:"outside_finding_ids,omitempty"`
	LookedAt          []AnalysisLookedAt     `json:"looked_at"`
	Promises          *AnalysisPromiseCounts `json:"promises,omitempty"`
}

// lookedToolResults is the unit of the tool results the static analysis stage
// judges.
const lookedToolResults = "tool_results"

// AnalysisLookedAt is how much of what a stage could look at it looked at.
type AnalysisLookedAt struct {
	Stage string `json:"stage"`
	Unit  string `json:"unit"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// ToolResultsUnread is how many tool results waited for a static analysis
// stage that was not done: the problem counts say nothing about them.
func (a *Analysis) ToolResultsUnread() int {
	for _, s := range a.Stages {
		if s.ID != string(domain.StageStaticAnalysis) || s.Status != StageNotDone {
			continue
		}
		for _, x := range a.Results.Error.LookedAt {
			if x.Stage == s.ID && x.Unit == lookedToolResults && x.Done == 0 {
				return x.Total
			}
		}
	}
	return 0
}

type AnalysisPromiseCounts struct {
	Met       int `json:"met"`
	Partial   int `json:"partial"`
	Different int `json:"different"`
	Missing   int `json:"missing"`
	NotTried  int `json:"not_tried"`
	// OutsideChange counts the promises a pull request's analysis did not
	// compare because the change does not concern them; they are not listed.
	OutsideChange int `json:"outside_change,omitempty"`
}

// Implementation levels of a checklist item.
const (
	LevelWorks     = "works"
	LevelBroken    = "broken"
	LevelUnchecked = "unchecked"
)

type AnalysisImplementation struct {
	Text      string             `json:"text,omitempty"`
	Count     int                `json:"count"`
	Works     int                `json:"works"`
	Broken    int                `json:"broken"`
	Unchecked int                `json:"unchecked"`
	LookedAt  []AnalysisLookedAt `json:"looked_at"`
}

type AnalysisNotDone struct {
	Text          string           `json:"text,omitempty"`
	Count         int              `json:"count"`
	Parts         []AnalysisUndone `json:"parts"`
	NotApplicable []string         `json:"not_applicable"`
}

// What an AnalysisUndone is: a stage that did not end done, something that
// kept the project from being built or run, one check nobody could make.
const (
	UndoneStage   = "stage"
	UndoneBlocker = "blocker"
	UndoneCheck   = "check"
)

type AnalysisUndone struct {
	Stage   string `json:"stage"`
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Title   string `json:"title,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Unblock string `json:"unblock,omitempty"`
}

type AnalysisPriority struct {
	FindingID string `json:"finding_id"`
	Reason    string `json:"reason"`
}

// AnalysisPlace is a place in the project.
type AnalysisPlace struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// Ref is the place as a stage records it.
func (p AnalysisPlace) Ref() string {
	if p.EndLine > p.StartLine {
		return fmt.Sprintf("%s:%d-%d", p.Path, p.StartLine, p.EndLine)
	}
	return fmt.Sprintf("%s:%d", p.Path, p.StartLine)
}

// AnalysisChecked is a checklist item with what the stages made of it.
type AnalysisChecked struct {
	ID         string             `json:"id"`
	Kind       string             `json:"kind"`
	Name       string             `json:"name"`
	HowToCheck string             `json:"how_to_check"`
	Location   AnalysisPlace      `json:"location"`
	Level      string             `json:"level"`
	Test       AnalysisTestCheck  `json:"test"`
	CodeReview AnalysisReviewPair `json:"code_review"`
	App        AnalysisAppCheck   `json:"app"`
	FindingIDs []string           `json:"finding_ids"`
	// Saved: the item was in the project's saved checklist when the analysis
	// started, so its id means the same item in another analysis.
	Saved bool `json:"saved,omitempty"`
}

// ResultNotTried is a check nobody made.
const ResultNotTried = "not_tried"

type AnalysisTestCheck struct {
	Result   string   `json:"result"`
	Origin   string   `json:"origin,omitempty"`
	TestPath string   `json:"test_path,omitempty"`
	Note     string   `json:"note,omitempty"`
	Commands []string `json:"commands,omitempty"`
}

type AnalysisReviewPair struct {
	Errors   AnalysisReviewCheck `json:"errors"`
	Security AnalysisReviewCheck `json:"security"`
}

type AnalysisReviewCheck struct {
	Result string   `json:"result"`
	Files  []string `json:"files,omitempty"`
	Note   string   `json:"note,omitempty"`
}

type AnalysisAppCheck struct {
	Result string           `json:"result"`
	Checks []AnalysisAppTry `json:"checks"`
}

// AnalysisAppTry is one thing done with the running app. Screen is the
// command whose saved screen shows it.
type AnalysisAppTry struct {
	ID       string   `json:"id"`
	Result   string   `json:"result"`
	Action   string   `json:"action,omitempty"`
	Expected string   `json:"expected,omitempty"`
	Actual   string   `json:"actual,omitempty"`
	Note     string   `json:"note,omitempty"`
	Commands []string `json:"commands,omitempty"`
	Screen   string   `json:"screen,omitempty"`
}

// AnalysisPromise is what a document promises and what the code does.
type AnalysisPromise struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Text       string          `json:"text"`
	Location   AnalysisPlace   `json:"location"`
	Result     string          `json:"result"`
	Locations  []AnalysisPlace `json:"locations"`
	Searched   string          `json:"searched,omitempty"`
	Note       string          `json:"note,omitempty"`
	Commands   []string        `json:"commands,omitempty"`
	FindingIDs []string        `json:"finding_ids"`
}

// AnalysisRecipe is how a component was installed, built, tested and run
// here, with the commands that showed it.
type AnalysisRecipe struct {
	ComponentID string   `json:"component_id"`
	Install     string   `json:"install,omitempty"`
	Build       string   `json:"build,omitempty"`
	Test        string   `json:"test,omitempty"`
	Start       string   `json:"start,omitempty"`
	ReadyCheck  string   `json:"ready_check,omitempty"`
	Stop        string   `json:"stop,omitempty"`
	Settings    []string `json:"settings"`
	Services    []string `json:"services"`
	Commands    []string `json:"commands"`
}

// AnalysisCommand is one command a stage ran.
type AnalysisCommand struct {
	ID        string             `json:"id"`
	Stage     string             `json:"stage"`
	Kind      string             `json:"kind"`
	Purpose   string             `json:"purpose,omitempty"`
	Command   string             `json:"command"`
	State     string             `json:"state"`
	ExitCode  *int               `json:"exit_code"`
	Signal    string             `json:"signal,omitempty"`
	StartedAt string             `json:"started_at"`
	EndedAt   string             `json:"ended_at,omitempty"`
	Ready     *bool              `json:"ready,omitempty"`
	Output    *AnalysisSavedFile `json:"output,omitempty"`
	Screen    *AnalysisSavedFile `json:"screen,omitempty"`
}

// AnalysisSavedFile is a command's output or screen: the artifact that holds
// it, or why none does.
type AnalysisSavedFile struct {
	Name       string `json:"name,omitempty"`
	ArtifactID string `json:"artifact_id,omitempty"`
	Bytes      int64  `json:"bytes"`
	Cut        bool   `json:"cut,omitempty"`
	NotSaved   string `json:"not_saved,omitempty"`
}

// Verdicts of the recheck on a problem.
const (
	VerdictReproduced  = "reproduced"
	VerdictByCode      = "confirmed_by_code"
	VerdictWrong       = "wrong"
	VerdictUnconfirmed = "unconfirmed"
	// VerdictFixed: an earlier analysis found it, and it is no longer there.
	VerdictFixed = "fixed"
)

// FindingProblem is what the stages recorded of the problem a finding
// stands for (builder AnalysisSince on). The finding's own fields hold its
// text, places, severity and evidence.
type FindingProblem struct {
	ID    string `json:"id"`
	Stage string `json:"stage"`
	// ResultItem is the item it stands in. RecordedItem is the one the stage
	// gave it when the recheck found no broken promise and no harm to a user
	// and it moved to the improvements.
	ResultItem   string `json:"result_item"`
	RecordedItem string `json:"recorded_item,omitempty"`
	// RecordedSeverity is the stage's severity when the recheck changed it.
	RecordedSeverity string `json:"recorded_severity,omitempty"`
	// Occurs is how often it happens: the recheck's word, the stage's where
	// the recheck gave none, "" of a record from before the field.
	Occurs string `json:"occurs,omitempty"`
	// Verdict is the recheck's; unconfirmed when it gave none. Before builder
	// SeldomFoldedSince an improvement was not argued again and has none.
	Verdict       string   `json:"verdict,omitempty"`
	VerdictReason string   `json:"verdict_reason,omitempty"`
	BrokenPromise string   `json:"broken_promise,omitempty"`
	UserHarm      string   `json:"user_harm,omitempty"`
	ChecklistID   string   `json:"checklist_id,omitempty"`
	PromiseID     string   `json:"promise_id,omitempty"`
	Commands      []string `json:"commands"`
	// Earlier is where a problem of an earlier analysis comes from; absent for
	// one this analysis found.
	Earlier *ProblemEarlier `json:"earlier,omitempty"`
}

// ProblemEarlier is where a problem an earlier analysis found comes from and
// what this one made of it. The next analysis reads it to go on with the
// problem (EarlierAnalysis).
type ProblemEarlier struct {
	State string `json:"state"`
	// FoundRunID is the analysis that found it first, FoundAt when that one
	// ended.
	FoundRunID string `json:"found_run_id"`
	FoundAt    string `json:"found_at"`
	// Commands are the commands of EvidenceRunID, the analysis the verdict
	// carried to this one is of.
	EvidenceRunID string   `json:"evidence_run_id"`
	Commands      []string `json:"commands"`
	// Changed: its code changed since it was last seen to be there, and Gone
	// are the places it had in files that are no longer there. A problem that
	// was seen again, which is one that was reproduced or confirmed by the
	// code, has neither.
	Changed bool     `json:"changed,omitempty"`
	Gone    []string `json:"gone,omitempty"`
}

// What an analysis made of a problem of an earlier one: the problem keeps the
// verdict it had, was argued again, which its verdict says the outcome of, was
// found fixed, or keeps its verdict because nobody got to arguing it again.
const (
	EarlierKept       = "kept"
	EarlierConfirmed  = "confirmed"
	EarlierFixed      = "fixed"
	EarlierNotChecked = "not_checked"
)

// ObservationJudgement is what the static analysis stage said of a tool
// result after reading the code (builder AnalysisSince on): worth fixing or
// not, and the problem it became.
type ObservationJudgement struct {
	Verdict   string `json:"verdict"`
	Reason    string `json:"reason"`
	FindingID string `json:"finding_id,omitempty"`
}

const (
	JudgedFix  = "fix"
	JudgedSkip = "skip"
)

// problems counts the open problems of a pull request's analysis, those of its
// change apart from the others.
func (a *Analysis) problems() (inside, outside int) {
	for _, item := range ProblemItems {
		x := a.Results.Of(item)
		inside, outside = inside+x.Count, outside+len(x.OutsideFindingIDs)
	}
	return inside, outside
}

// folded are the problems folded below the others of their item. Where they
// stand is stored, so a reader never decides it again.
func (a *Analysis) folded() map[string]bool {
	out := map[string]bool{}
	if a != nil {
		for _, item := range ProblemItems {
			x := a.Results.Of(item)
			for _, id := range x.FindingIDs[len(x.FindingIDs)-x.Folded:] {
				out[id] = true
			}
		}
	}
	return out
}

// staged reports a report of the stages profile with its analysis.
func (r Report) staged() bool {
	return r.Inputs.Profile == domain.ProfileStages && builderAtLeast(r.Builder.Version, AnalysisSince)
}

// RunsTests reports a profile whose run has the platform's test tasks, so
// their results are read: with-tests, and stages, whose test stage starts
// from them.
func RunsTests(profile string) bool {
	return profile == domain.ProfileWithTests || profile == domain.ProfileStages
}

// readsTests is RunsTests of a stored revision: a stages run's test results
// are read from builder AnalysisSince on.
func (r Report) readsTests() bool {
	return r.Inputs.Profile == domain.ProfileWithTests || r.staged()
}

// stageTask reports the key of an analysis stage's task.
func stageTask(key string) bool { return strings.HasPrefix(key, stagedoc.TaskPrefix) }
