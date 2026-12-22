package record

import (
	"regexp"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Task keys of the review of an earlier release. A report keeps the tasks of
// its run, so the key of a review task still says which part of the review
// it was.
const (
	StageEnvironment = "environment"
	StageDocuments   = "documents"
	StageInvestigate = "investigate"
	StageInterpret   = "interpret"
	StageVerify      = "verify"
	StageContract    = "contract"
	// StageLeads is the follow-up of the open premises of an investigation.
	StageLeads = "leads"
	// StageTriage groups and classifies the tool diagnostics.
	StageTriage = "triage"
	// StageSession is one session of the direct review, which read the
	// project itself.
	StageSession = "session"
	// StageRecheck is the independent recheck of one result.
	StageRecheck = "recheck"

	// TaskScope fixed the files of every slice and made no model call.
	TaskScope = "review.scope"
	// TaskContract compared one documented contract with the code again.
	TaskContract = "review.contract"
	// TaskLeads is the follow-up of the whole-run investigation; a slice's
	// is TaskLeads + "." + slice key.
	TaskLeads = "review." + StageLeads
	// TaskSessionPrefix starts the key of a session task; the slot is
	// d01..d06.
	TaskSessionPrefix = "review." + StageSession + "."
	// TaskRecheckPrefix starts the key of a recheck task; the slot is
	// r001..r030 for the direct review's candidates and o001..o030 for the
	// static analysis results the report shows first.
	TaskRecheckPrefix = "review." + StageRecheck + "."
	// MaxRecheckSlots bounds the targets of each kind one run rechecked.
	MaxRecheckSlots = 30
	// RecheckRuns is the independent runs planned for each target.
	RecheckRuns = 2
)

// Stages are the whole-run roles in plan order.
var Stages = []string{StageEnvironment, StageDocuments, StageInvestigate, StageInterpret, StageVerify}

var (
	taskKey       = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	moduleRef     = regexp.MustCompile(`^(cpp|go|java|javascript|python|rust):(\.|[^:\x00-\x1f]+)$`)
	sliceKey      = regexp.MustCompile(`^s(00[1-9]|0[1-9][0-9]|[1-9][0-9]{2})$`)
	triageKey     = regexp.MustCompile(`^t(0[0-9][1-9]|0[1-9][0-9]|[1-9][0-9]{2})$`)
	sessionKey    = regexp.MustCompile(`^d0[1-6]$`)
	recheckKey    = regexp.MustCompile(`^[ro]0(0[1-9]|[12][0-9]|30)$`)
	leadID        = regexp.MustCompile(`^lead_[1-9]$`)
	leadsSlotTask = regexp.MustCompile(`^review\.leads(\.(s(00[1-9]|0[1-9][0-9]|[1-9][0-9]{2})))?$`)
)

// AnalyzerTaskKey reports whether key can name an analyzer task: a valid
// task key outside discovery, dependencies, test execution and model review.
func AnalyzerTaskKey(key string) bool {
	return taskKey.MatchString(key) && key != "env.discover" && key != "docs.discover" &&
		!strings.HasPrefix(key, "review.") && !strings.HasPrefix(key, "deps.") && !strings.HasPrefix(key, "test.")
}

// ValidModuleRef accepts a module ID <ecosystem>:<dir>.
func ValidModuleRef(id string) bool {
	_, dir, _ := strings.Cut(id, ":")
	return moduleRef.MatchString(id) && (dir == "." || domain.ValidateEvidencePath(dir) == nil)
}

// ValidSliceKey accepts s001 through s999.
func ValidSliceKey(k string) bool { return sliceKey.MatchString(k) }

// SliceTask splits a slice task key (review.investigate.s001,
// review.verify.s001) into its stage and slice key.
func SliceTask(key string) (stage, slice string, ok bool) {
	return slotTask(key, StageInvestigate, ValidSliceKey)
}

// ValidTriageKey accepts t001 through t999.
func ValidTriageKey(k string) bool { return triageKey.MatchString(k) }

// TriageTask splits a triage slot task key (review.triage.t001,
// review.verify.t001) into its stage and slot key.
func TriageTask(key string) (stage, slot string, ok bool) {
	return slotTask(key, StageTriage, ValidTriageKey)
}

// slotTask splits review.<stage>.<slot> where the stage is first or verify.
func slotTask(key, first string, valid func(string) bool) (stage, slot string, ok bool) {
	rest, found := strings.CutPrefix(key, "review.")
	if !found {
		return "", "", false
	}
	stage, slot, found = strings.Cut(rest, ".")
	if !found || (stage != first && stage != StageVerify) || !valid(slot) {
		return "", "", false
	}
	return stage, slot, true
}

// SessionTask reports a session task key and its slot.
func SessionTask(key string) (string, bool) {
	slot, ok := strings.CutPrefix(key, TaskSessionPrefix)
	return slot, ok && sessionKey.MatchString(slot)
}

// RecheckTask reports a recheck task key and its slot.
func RecheckTask(key string) (string, bool) {
	slot, ok := strings.CutPrefix(key, TaskRecheckPrefix)
	return slot, ok && recheckKey.MatchString(slot)
}

// StaticSlot reports a slot of the recheck of static analysis results.
func StaticSlot(slot string) bool { return strings.HasPrefix(slot, "o") }

// ValidLeadID accepts lead_1 through lead_9.
func ValidLeadID(id string) bool { return leadID.MatchString(id) }

// LeadsTask splits a follow-up task key: review.leads (slot "") or
// review.leads.sNNN.
func LeadsTask(key string) (slot string, ok bool) {
	m := leadsSlotTask.FindStringSubmatch(key)
	if m == nil {
		return "", false
	}
	return m[2], true
}

// LeadsTaskKey is the follow-up task of an investigation (slot "" for the
// whole run).
func LeadsTaskKey(slot string) string {
	if slot == "" {
		return TaskLeads
	}
	return TaskLeads + "." + slot
}
