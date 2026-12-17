package domain

// Stage is the user-facing pipeline stage a planned task belongs to
// (docs/ARCHITECTURE.md#표시-단계와-task-단계). The worker sets it at plan time; the server validates and
// stores it once. Tasks recorded without a stage have none and are never
// assigned one by inference.
type Stage string

const (
	StageEnvironment    Stage = "environment"
	StageDocuments      Stage = "documents"
	StageStaticAnalysis Stage = "static_analysis"
	StageCodeReview     Stage = "code_review"
	StageBuild          Stage = "build"
	StageTest           Stage = "test"
)

// TaskStages lists the task stage keys in reading order. The display also has
// server-derived "source" (before) and "report" (after) stages that no task
// carries.
var TaskStages = []Stage{StageEnvironment, StageDocuments, StageBuild, StageTest, StageStaticAnalysis, StageCodeReview}

// Valid reports whether s is a known task stage. The empty stage is not valid;
// callers that accept legacy records must check for "" separately.
func (s Stage) Valid() bool {
	switch s {
	case StageEnvironment, StageDocuments, StageStaticAnalysis, StageCodeReview, StageBuild, StageTest:
		return true
	}
	return false
}

// Controlled skip reasons for a planned role that had nothing to review
// (docs/ARCHITECTURE.md#표시-단계와-task-단계). They are stored in the task reason with status skipped_policy
// and are never counted as a successful model review.
const (
	ReasonModelSourceNotApproved = "model_source_not_approved"
	// ReasonModelReviewNotOffered: the project chose the model review but the
	// service administrator does not offer it to runs other users start.
	ReasonModelReviewNotOffered = "model_review_not_offered"
	ReasonNoDocuments           = "no_documents"
	ReasonNoToolObservations    = "no_tool_observations"
	ReasonNoEnvironmentGap      = "no_environment_gap"
	// ReasonNoReviewScope: a review slice whose planned files the overview
	// already sent, or that are all withheld or unreadable.
	ReasonNoReviewScope = "no_review_scope"
	// Lead follow-ups that made no call (docs/REVIEW.md#단서-후속-조사):
	// ReasonLeadsNotOffered, the investigate request held its whole scope and
	// offered no leads; ReasonNoLeads, it offered leads and the investigation
	// named none; ReasonNoLeadsResolved, the platform found none of the
	// leads (each lead keeps its reason); ReasonLeadsNotAdmitted, the call
	// ceiling kept the calls for the work after it (follow-ups are dropped
	// first); ReasonLeadsSlotNotRun, the ceiling refused its slot, so there
	// was no investigation to follow.
	ReasonLeadsNotOffered  = "leads_not_offered"
	ReasonNoLeads          = "no_leads"
	ReasonNoLeadsResolved  = "no_leads_resolved"
	ReasonLeadsNotAdmitted = "leads_not_admitted"
	ReasonLeadsSlotNotRun  = "leads_slot_not_run"
	// ReasonLeadsReplaced: the investigation explored the snapshot itself
	// (docs/REVIEW.md#모델-직접-읽기), so the platform-resolved follow-up was
	// not planned for it.
	ReasonLeadsReplaced = "leads_replaced_by_exploration"
)

// Controlled skip reasons for a planned dependency task that had nothing to
// fetch or nothing that would use what it fetched
// (docs/ARCHITECTURE.md#의존성-준비). Stored with status skipped_policy.
const (
	ReasonNoDependencies                = "no_dependencies"
	ReasonVendoredDependencies          = "vendored_dependencies"
	ReasonNoDependencyConsumer          = "no_dependency_consumer"
	ReasonDependencyConsumersNotAllowed = "dependency_consumers_not_allowed"
)

// NothingToFetch reports whether reason marks a dependency task skipped
// because there was nothing to fetch or nothing would use it.
func NothingToFetch(reason string) bool {
	switch reason {
	case ReasonNoDependencies, ReasonVendoredDependencies, ReasonNoDependencyConsumer, ReasonDependencyConsumersNotAllowed:
		return true
	}
	return false
}

// Reasons of a reproduction test task that ran nothing
// (docs/REVIEW.md#재현-테스트): ReasonReproductionTestsOff, the setting is
// off on this attempt but an earlier attempt of the run planned the task;
// ReasonNoReproductionCandidate, fewer supported candidates than the
// task's number; ReasonReproductionLanguage, the candidate's cited file is
// in a language without a reproduction runner; ReasonReproductionNotConnected,
// the task found its candidate but this build does not write or run the
// test yet. Stored with status skipped_policy.
const (
	ReasonReproductionTestsOff     = "reproduction_tests_off"
	ReasonNoReproductionCandidate  = "no_reproduction_candidate"
	ReasonReproductionLanguage     = "reproduction_language_unsupported"
	ReasonReproductionNotConnected = "reproduction_not_connected"
)

// ReproductionNotRun reports a reproduction test task that ran no test, for
// any reason. Reproduction is an optional check on top of the review: such
// a task never makes the review stage partial (SkipKeepsStage) and its
// reason stays visible.
func ReproductionNotRun(reason string) bool {
	switch reason {
	case ReasonReproductionTestsOff, ReasonNoReproductionCandidate, ReasonReproductionLanguage, ReasonReproductionNotConnected:
		return true
	}
	return false
}

// NothingToDo reports whether a skipped_policy task with this reason had no
// input (a review role with nothing to review, a dependency task with
// nothing to fetch). Such a skip does not make an otherwise successful stage
// partial, and the report does not list it with the tasks that did not
// succeed.
func NothingToDo(reason string) bool { return NothingToReview(reason) || NothingToFetch(reason) }

// SkipKeepsStage reports whether a skipped_policy task with this reason
// leaves an otherwise successful stage as it is and is no gap of its
// review role: a task with nothing to do, or a lead follow-up the call
// ceiling refused (ReasonLeadsNotAdmitted). That follow-up had resolved
// leads to read, so unlike a task with nothing to do the report lists it
// with its reason among the tasks that did not run.
func SkipKeepsStage(reason string) bool {
	return NothingToDo(reason) || reason == ReasonLeadsNotAdmitted || ReproductionNotRun(reason)
}

// NothingToReview reports whether reason marks a planned role skipped because
// its input was empty (docs/ARCHITECTURE.md#표시-단계와-task-단계): no
// documents, observations, environment gap or slot lines, or a lead
// follow-up with no resolved lead to read (LeadsNotRun, but for the refusal
// by the call ceiling). Such a skip is never a successful model review, but
// it does not make an otherwise successful stage partial. Policy exclusion
// and unreadable inputs are not in this set.
func NothingToReview(reason string) bool {
	switch reason {
	case ReasonNoDocuments, ReasonNoToolObservations, ReasonNoEnvironmentGap, ReasonNoReviewScope:
		return true
	}
	return LeadsNotRun(reason) && reason != ReasonLeadsNotAdmitted
}

// LeadsNotRun reports a lead follow-up skipped without a call. An optional
// deeper reading the run did not need or could not afford: it never makes
// the review stage partial (SkipKeepsStage), and its reason stays visible.
func LeadsNotRun(reason string) bool {
	switch reason {
	case ReasonLeadsNotOffered, ReasonNoLeads, ReasonNoLeadsResolved, ReasonLeadsNotAdmitted, ReasonLeadsSlotNotRun, ReasonLeadsReplaced:
		return true
	}
	return false
}
