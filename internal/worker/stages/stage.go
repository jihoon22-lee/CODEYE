package stages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Limitations a stage's task carries.
const (
	// LimWithoutCommands: a stage that can use commands was held without
	// them.
	LimWithoutCommands = "stage_held_without_commands"
	// LimWithoutPictures: a conversation used the browser and was shown the
	// text and the controls of its screens only, for the model's server had
	// failed one that was shown pictures. The code of that failure follows
	// it.
	LimWithoutPictures = "stage_held_without_pictures"
	// LimNotScreened: no complete secrets analysis chose what the model may
	// read; the filters on names and values still apply.
	LimNotScreened = "model_input_not_secret_screened"
	// LimSecretLinesHidden: a conversation was shown lines of the project
	// without the secrets they hold.
	LimSecretLinesHidden = "model_input_secret_lines_hidden"
	// LimNotRestored: the project's files in the working copy could not be
	// put back, so no later stage runs commands.
	LimNotRestored = "workspace_restore_failed"
)

// failuresInARow ends the conversations of an attempt whose model answered
// before: the provider did not answer that many of them one after another,
// each after its wait.
const failuresInARow = 3

// attempt is what the stages of one attempt share. The stages run one after
// another. Independent readers have private copies of the stage state.
type attempt struct {
	takeWork    analysis.TakeWork
	work        *agentHistory
	role        string
	citations   *documentReader
	partition   int
	reviewRoots int
	prior       string
	disputes    map[string][]string
	initial     *assessment
	currentTask string
	h           *Handler
	guide       *guide.Pack
	limits      Limits
	job         analysis.Job
	deadline    time.Time
	tools       *toolWork
	places      *places
	// kept is the saved checklist and the recipes the project keeps, earlier
	// what its last analysis left.
	kept    *kept
	earlier *earlier
	// change is the pull request the attempt analyzes, nil for none.
	change *change
	// before is the result of the stages that ended.
	before *guide.Result
	// held are the condition codes of the stages no conversation was held
	// for.
	held map[string]string

	ready    bool
	view     explore.Source
	mask     func(string) string
	secrets  []string
	screened bool

	prepared *stagedoc.Preparation
	site     *site
	evidence *evidence
	// restored are the project's files that commands changed so far.
	restored []string
	// asked is how many addresses the package gateways had been asked for
	// when the last stage ended.
	asked int

	// halted is the code that ends every later conversation of the attempt.
	halted string
	// failures counts the conversations in a row the provider did not
	// answer, and answered is whether it answered any of the attempt. One
	// that went away in the middle is waited for, since the work before it
	// is worth the time; one that never answered is waited for once, and
	// every later conversation only asks.
	failures int
	answered bool
	// unpictured is why no later conversation is shown pictures, "" while
	// they are: the code the model's server refused a conversation with that
	// was shown some, once it answered the one that went on without them. A
	// server that was away or fell silent says nothing of the pictures.
	unpictured string
	// tell tells which of its conversations the running stage holds (nil:
	// nobody reads it).
	tell func(number, total int)
}

// site is where the commands of an attempt run.
type site struct {
	// code is why there is none.
	code      string
	workspace string
	guard     *source.WorkspaceGuard
}

func newAttempt(h *Handler, job analysis.Job) *attempt {
	p := newPlaces(job.Snapshot)
	project := guide.Project{Name: job.ProjectName, Revision: job.Snapshot.Manifest.SourceSHA, Scope: slices.Clone(job.Scope.Paths)}
	if project.Name == "" {
		project.Name = "project"
	}
	if project.Revision == "" {
		project.Revision = "unknown"
	}
	pack := h.cfg.Guide
	if job.Revision != nil {
		pack = pack.Combined()
	}
	c, e := newChange(job, p), newEarlier(job, p, pack)
	return &attempt{h: h, work: &agentHistory{}, change: c, guide: pack, limits: h.cfg.Limits, job: job, deadline: time.Now().Add(h.cfg.Limits.Attempt), kept: newKept(job.Checklist, job.Scope, p), earlier: e,
		tools: &toolWork{job: job, change: c, results: map[string]analysis.TaskResult{}}, places: p, held: map[string]string{},
		before: &guide.Result{Project: project, Stages: map[string]*guide.StageResult{}, Earlier: e.result()}, evidence: newEvidence(nil, "", p.original)}
}

// prepare reads the secrets analysis before the first conversation: it
// decides which files a model may read and which values are masked.
func (a *attempt) prepare() {
	if a.ready {
		return
	}
	a.ready = true
	var found []sourceview.Found
	complete := true
	for _, t := range a.tools.all(func(s analysis.TaskSpec) bool { return a.h.purpose(s.Key) == obsdoc.PurposeSecrets }) {
		d, _, ok := t.observations()
		if ok {
			found = append(found, sourceview.Found{Doc: d, Spans: t.result.SecretSpans})
		}
		complete = complete && ok && sourceview.Completed(d)
	}
	a.screened = complete && len(found) > 0
	m := a.job.Snapshot.Manifest
	masked, hidden := sourceview.SecretValues(a.job.Snapshot.SnapshotDir, m, found...)
	a.secrets = masked
	a.view = sourceview.New(a.job.Snapshot, sourceview.NewScreen(m, a.job.Scope, found...), hidden)
	a.mask = newMask(a.secrets)
	a.earlier.hide(a.mask)
}

func (a *attempt) dir() string { return filepath.Join(a.job.Scratch, "stages") }

// place opens the working copy of the stages once. It is their own: the
// platform's tools go on reading the attempt's untouched one, while what a
// stage builds here is there for the next.
func (a *attempt) place(ctx context.Context) {
	if a.site != nil {
		return
	}
	a.site = &site{workspace: filepath.Join(a.dir(), "work")}
	fail := func(err error) {
		if a.site.code = space.RefusalCode(err); a.site.code == "" {
			a.site.code = ReasonWorkspace
		}
	}
	if a.h.cfg.Spaces == nil {
		a.site.code = space.ReasonUnsupportedOS
		return
	}
	if err := os.MkdirAll(a.dir(), 0o700); err != nil {
		fail(err)
		return
	}
	if err := source.CloneBelow(ctx, a.job.Snapshot, a.job.Scratch, a.site.workspace); err != nil {
		fail(err)
		return
	}
	guard, err := source.NewWorkspaceGuard(a.job.Snapshot, a.site.workspace, pack.DataDir)
	if err != nil {
		fail(err)
		return
	}
	spaces, err := a.h.cfg.Spaces(ctx, SpaceRequest{Workspace: a.site.workspace, Dir: filepath.Join(a.dir(), "space"), Temp: filepath.Join(a.job.Scratch, "tmp"), Original: a.places.original,
		Secrets: a.secrets, Protected: []string{a.job.Snapshot.SnapshotDir}})
	if err != nil {
		fail(err)
		return
	}
	a.site.guard = guard
	a.evidence = newEvidence(spaces, a.site.workspace, a.places.original)
}

// commands says whether a stage's conversations may run commands, and the
// code of what keeps them from it.
func (a *attempt) commands(ctx context.Context, st *guide.Stage) (bool, string) {
	if st.Commands == guide.CommandsNone {
		return false, ""
	}
	if !a.job.AllowRepositoryCode {
		return false, pack.RepositoryCodeReason(a.job)
	}
	a.place(ctx)
	return a.site.code == "", a.site.code
}

// outcome is what became of one stage.
type outcome struct {
	guide.Settled
	lists        map[string][]guide.Entry
	turns        []guide.Turn
	requirements []stagedoc.RequirementSource
	reviews      []stagedoc.Review
	// condition is the code of a stage no conversation was held for.
	condition   string
	status      domain.TaskStatus
	reason      string
	limitations []string
	talks       []stagedoc.Conversation
	changed     []string
	stopped     []executor.ProcessIdentity
	// first is the attempt's command count when the stage began, and begun
	// the count when each conversation did.
	first int
	begun []int
}

// stage runs one stage to its record.
func (a *attempt) stage(ctx context.Context, order int, spec analysis.TaskSpec, runner executor.Runner, tell func(number, total int)) analysis.TaskResult {
	if ctx.Err() != nil {
		return analysis.TaskResult{Status: domain.TaskCancelled, Reason: pack.ReasonCancelled}
	}
	st := &a.guide.Stages[order]
	a.currentTask = spec.Key
	started := time.Now().UTC()
	a.tell = tell
	a.prepare()
	f := a.tools.of(st.ID)
	if st.ID == "environment" {
		a.reviewRoots = f.reviewRoots
	}
	a.tellPreparation(st.ID, &f)
	if a.change != nil && domain.Stage(st.ID) == domain.StageChecklist {
		a.kept = a.change.pick(a.kept, a.tools.goImports())
		a.kept.tellNone(&f)
	} else {
		a.kept.tell(domain.Stage(st.ID), &f)
	}
	a.earlier.tell(st.ID, &f, a.guide)
	a.tellCarried(st.ID, &f)
	a.tellCandidates(st.ID, &f)
	a.change.tell(st.ID, &f, a.before)
	var out outcome
	if st.ID == "recheck" && a.initial != nil {
		out = a.afterTrials(ctx, st, f, runner)
	} else {
		out = a.decide(ctx, st, f, runner)
	}
	if f.checks != nil {
		f.checks.settle(&out)
	}
	if a.initial != nil && executionStage(st.ID) {
		a.initial.complete(st.ID, &out)
	}
	a.before.Stages[st.ID] = &guide.StageResult{Status: out.Status, Reason: out.Reason, Unblock: out.Unblock, Lists: out.lists}
	a.held[st.ID] = out.condition
	if ctx.Err() != nil {
		// Nothing of a cancelled stage is kept; the ones before it are.
		return analysis.TaskResult{Status: domain.TaskCancelled, Reason: pack.ReasonCancelled}
	}
	files, err := a.write(st, order, spec, f, &out, started)
	if err != nil {
		return pack.Failed(analysis.ReasonHandlerError)
	}
	if spec.Key == stagedoc.JudgmentTask {
		// The first conclusions are input to selected trials only. They
		// cannot be mistaken for a final decision in the common result.
		a.initial = a.assess(out)
		delete(a.before.Stages, st.ID)
		delete(a.held, st.ID)
	} else if a.initial != nil && executionStage(st.ID) {
		a.initial.collect(out)
	}
	return analysis.TaskResult{Status: out.status, Reason: out.reason, Artifacts: files, Limitations: out.limitations, StoppedAtLimit: out.stopped, RecordStatus: out.Status}
}

// decide holds the stage's conversations, or says why there are none.
func (a *attempt) decide(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner) outcome {
	if e := a.excluded(st); e != nil {
		why := e.Str("reason")
		return a.without(st, f, condition{Code: ReasonNotApplicable, Reason: why, Status: domain.TaskSucceeded}, guide.StatusNotApplicable)
	}
	if why := a.change.nothing(st.ID, a.before); why != "" {
		return a.without(st, f, condition{Code: ReasonOutsideChange, Reason: why, Status: domain.TaskSucceeded}, guide.StatusNotApplicable)
	}
	switch id := domain.Stage(st.ID); {
	case id == domain.StageDocuments && a.earlier.unchanged():
		return a.asSaved(st, f, ReasonDocumentsUnchanged)
	case id == domain.StageChecklist && a.change == nil && a.kept.unchanged():
		return a.asSaved(st, f, ReasonListUnchanged)
	case id == domain.StageChecklist && a.change != nil && len(a.kept.start.Entries) > 0:
		return a.fromChange(st, f)
	}
	if code := a.stopped(); code != "" {
		return a.without(st, f, conditionOf(code), guide.StatusNotDone)
	}
	if code, rule := a.modelCondition(); code != "" {
		c := conditionOf(code)
		if rule != "" {
			c.Reason += "(" + a.mask(rule) + ")"
		}
		return a.without(st, f, c, guide.StatusNotDone)
	}
	commands, lacking := a.commands(ctx, st)
	if st.Commands == guide.CommandsRequired && !commands {
		return a.without(st, f, conditionOf(lacking), guide.StatusNotDone)
	}
	if c, cut := a.notStarted(st); cut {
		return a.without(st, f, c, guide.StatusNotDone)
	}
	shares, over, once := a.guide.Shares(st, a.change.before(st.ID, a.before), a.limits.Batch, a.limits.Problems)
	if once {
		shares = []guide.Share{nil}
	} else if len(shares) == 0 {
		return a.nothing(st, f)
	}
	if a.job.Revision != nil {
		switch domain.Stage(st.ID) {
		case domain.StageDocuments:
			return a.documents(ctx, st, f, runner)
		case domain.StageStructure:
			return a.structureReview(ctx, st, f, runner)
		case domain.StageChecklist:
			return a.discover(ctx, st, f, runner)
		case domain.StageCodeReview, domain.StageConformance:
			return a.inspect(ctx, st, f, runner)
		case domain.StageSummary:
			return a.compose(ctx, st, runner)
		case domain.StageRecheck:
			return a.judge(ctx, st, f, runner, shares, over)
		case domain.StageEnvironment, domain.StageBuild, domain.StageStaticAnalysis, domain.StageTest, domain.StageApp, domain.StageLoad:
			role := st.ID
			switch domain.Stage(st.ID) {
			case domain.StageStaticAnalysis:
				role = "checks"
			case domain.StageTest:
				role = "functional"
			case domain.StageApp:
				role = "journey_qa"
			case domain.StageLoad:
				role = "resilience"
			}
			assigned, ok := a.assignment(st, role)
			if !ok {
				return a.without(st, f, conditionOf(ReasonWorkQueue), guide.StatusNotDone)
			}
			st = assigned
			a.role = role
			defer func() { a.role = "" }()
		}
	}
	return a.hold(ctx, st, f, runner, shares, over, commands, lacking)
}

// excluded is what the environment stage said of a stage that does not
// concern the project.
func (a *attempt) excluded(st *guide.Stage) guide.Entry {
	if applies, known := a.before.Applies(st.ID); applies || !known {
		return nil
	}
	for _, e := range a.before.List("environment.applicability") {
		if e.Str("stage") == st.ID {
			return e
		}
	}
	return nil
}

// stopped is the code of what ends every conversation from now on.
func (a *attempt) stopped() string {
	if a.halted == "" && time.Until(a.deadline) < shortestMessage {
		a.halted = ReasonTimeUsed
	}
	return a.halted
}

// modelCondition is why the model of this attempt may not or cannot hold
// the conversations.
func (a *attempt) modelCondition() (code, rule string) {
	switch {
	case a.job.ModelReviewWithheld:
		return domain.ReasonModelReviewNotOffered, ""
	case !a.job.AllowModelReview:
		return domain.ReasonModelSourceNotApproved, ""
	case a.h.cfg.Model == nil:
		return opencode.ReasonNotConfigured, ""
	}
	return a.h.cfg.Model.ToolSessions(a.job.Scratch)
}

// notStarted cuts off a stage that uses the running app when the build
// stage could not start it (docs/EXECUTION.md#분석-단계-실행).
func (a *attempt) notStarted(st *guide.Stage) (condition, bool) {
	if st.ID != string(domain.StageApp) && st.ID != string(domain.StageLoad) {
		return condition{}, false
	}
	build := a.before.Stages[string(domain.StageBuild)]
	if build == nil || build.Status == guide.StatusNotApplicable {
		return condition{}, false
	}
	// kinds are the components the stage uses, by whether they have to be
	// started for it.
	served, other := map[string]bool{}, false
	for _, c := range a.before.List("environment.components") {
		switch c.Str("kind") {
		case "web_app", "api_server":
			served[c.Str("id")] = true
		case "documents":
		default:
			other = true
		}
	}
	recipes := build.Lists["recipes"]
	starts := slices.ContainsFunc(recipes, func(e guide.Entry) bool {
		return e.Str("start") != "" && (len(served) == 0 || served[e.Str("component_id")])
	})
	switch {
	case starts:
		return condition{}, false
	case st.ID == string(domain.StageApp) && other && len(recipes) > 0:
		// A command line tool or a library is used without starting it.
		return condition{}, false
	case len(served) == 0 && len(recipes) > 0:
		return condition{}, false
	}
	c := condition{Code: ReasonBuildFailed, Reason: "빌드·실행 준비에서 앱을 띄우지 못했다", Unblock: build.Unblock, Status: domain.TaskSucceeded}
	if build.Reason != "" {
		c.Reason += ". " + build.Reason
	}
	if c.Unblock == "" {
		c.Unblock = "앱이 뜨지 않은 까닭을 고친 다음 다시 분석한다"
	}
	return c, true
}

// nothing settles a stage that works through what earlier stages left when
// they left nothing: there was nothing to find, or they did not get to it.
func (a *attempt) nothing(st *guide.Stage, f facts) outcome {
	var open *guide.StageResult
	for _, list := range st.Each {
		id, _, _ := strings.Cut(list, ".")
		s := a.before.Stages[id]
		if s == nil {
			continue
		}
		if s.Status == guide.StatusDone || s.Status == guide.StatusNotApplicable {
			if st.Per == guide.PerProblem && a.earlier != nil && len(a.earlier.problems) > 0 {
				return a.asSaved(st, f, ReasonProblemsUnchanged)
			}
			return a.without(st, f, condition{Code: ReasonNothingGiven, Reason: "맡길 것이 없다", Status: domain.TaskSucceeded}, guide.StatusNotApplicable)
		}
		if open == nil {
			open = s
		}
	}
	c := condition{Code: ReasonNothingGiven, Reason: "앞 단계가 넘겨준 것이 없다", Unblock: unblockAgain, Status: domain.TaskSucceeded}
	if open != nil {
		c.Reason += ". " + open.Reason
		if open.Unblock != "" {
			c.Unblock = open.Unblock
		}
	}
	return a.without(st, f, c, guide.StatusNotDone)
}

func (a *attempt) world(f facts) guide.World {
	w := a.evidence.world(a.places, f.Findings)
	w.Mask, w.Outside = a.mask, a.change.outside
	return w
}

// without settles a stage no conversation is held for: what the platform's
// own tools left stays.
func (a *attempt) without(st *guide.Stage, f facts, c condition, status string) outcome {
	book := a.guide.NewBook(st, a.before, a.world(f))
	out := outcome{Settled: guide.Settled{Proposal: guide.Proposal{Status: status, Reason: a.mask(c.Reason)}, Why: c.Code}, condition: c.Code, status: c.Status, first: len(a.evidence.commands())}
	if status == guide.StatusNotDone {
		out.Unblock = c.Unblock
	}
	if c.Status != domain.TaskSucceeded {
		out.reason = c.Code
	}
	for _, name := range st.Lists {
		for _, e := range f.Entries[name] {
			_ = book.Put(name, e)
		}
	}
	if status != guide.StatusNotApplicable {
		a.earlier.open(st.ID, book)
		a.carry(st, book)
	}
	out.lists = book.Lists()
	return out
}

// hold holds the stage's conversations one after another and settles what
// they recorded.
func (a *attempt) hold(ctx context.Context, st *guide.Stage, f facts, runner executor.Runner, shares []guide.Share, over []guide.Entry, commands bool, lacking string) outcome {
	deadline, reserved := a.conversationWindow(st)
	if reserved != "" && time.Until(deadline) < shortestMessage {
		return a.without(st, f, conditionOf(reserved), guide.StatusNotDone)
	}
	out := outcome{first: len(a.evidence.commands())}
	before := a.change.before(st.ID, a.before)
	dir := filepath.Join(a.dir(), strings.TrimPrefix(a.currentTask, stagedoc.TaskPrefix), a.role)
	if a.partition > 0 && st.ID != "documents" {
		dir = filepath.Join(dir, fmt.Sprint(a.partition))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return a.without(st, f, conditionOf(ReasonWorkspace), guide.StatusNotDone)
	}
	book := a.guide.NewBook(st, a.before, a.world(f))
	a.open(st.ID, book)
	if a.initial != nil && st.ID == "test" {
		selected, rest := a.initial.additional(before, a.limits.Batch)
		if len(selected) > 0 {
			shares = selected
			for _, item := range rest {
				if err := book.Put("checks", guide.Entry{"checklist_id": item.Str("id"), "result": "no_test", "note": "기본 검사와 별도로 실행할 추가 시험 대상에 포함하지 않았다"}); err != nil {
					return a.without(st, f, conditionOf(ReasonWorkspace), guide.StatusNotDone)
				}
			}
		}
	}
	book.OnRecord(func(l map[string][]guide.Entry) error { return replaceFile(filepath.Join(dir, "records.json"), l) })
	var turns []guide.Turn
	var failed, broken string
	uncertain := false
	limit := func(code string) {
		if !slices.Contains(out.limitations, code) {
			out.limitations = append(out.limitations, code)
		}
	}
	if !a.screened {
		limit(LimNotScreened)
	}
	var unlinked map[string]int
	if reserved == ReasonQAWindow {
		shares, unlinked = a.initial.requestedFirst(st.ID, shares)
	}
	// A fresh conversation can take the remainder of a share. Keep both
	// receipts, but settle the share only once.
	var again *remainder
	// First give every problem a turn. Review only proposed exclusions with
	// the remaining time, in a fresh session with an empty record book.
	primary, firstTurns := book, len(shares)
	var reviews []*refutation
	for i := 0; i < len(shares); i++ {
		share, within, rest := shares[i], a.limits.Conversation, again
		book := primary
		var review *refutation
		if i >= firstTurns {
			review = reviews[i-firstTurns]
			within = review.remaining
			book = a.guide.NewBook(st, a.before, a.world(f))
		}
		if again = nil; rest != nil {
			share, within = rest.share, rest.limit
		}
		// blind is why the conversation is shown no pictures, "" when it is.
		pictures, blind := maxPictures, a.unpictured
		resumeWithoutPictures := rest != nil && rest.failed != ""
		if resumeWithoutPictures {
			blind = rest.failed
		}
		if blind != "" {
			pictures = 0
		}
		code := a.stopped()
		if code == "" && (time.Until(deadline) < shortestMessage || review != nil && within < shortestMessage) {
			code = ReasonTimeUsed
			if reserved != "" && time.Until(deadline) < shortestMessage {
				code = reserved
			}
		}
		if code != "" || ctx.Err() != nil {
			c := conditionOf(code)
			turns = append(turns, guide.Turn{Share: share, Cut: c.Reason, Unblock: c.Unblock})
			continue
		}
		if st.Commands != guide.CommandsNone && !commands {
			limit(LimWithoutCommands)
		}
		if a.tell != nil && firstTurns > 1 && rest == nil && review == nil {
			a.tell(i+1, firstTurns)
		}
		out.begun = append(out.begun, len(a.evidence.commands()))
		data, targets := a.initial.work(st, share, f, i, unlinked)
		var observations []stagedoc.Trial
		if st.Per == guide.PerProblem && a.initial != nil {
			for _, e := range share[st.Each[0]] {
				observations = append(observations, a.initial.observations(e.Str("id"))...)
			}
		}
		assigned := a.checklistContext(st, share)
		var terms map[string]usageDocument
		if a.role == "usage" {
			terms = usageDocuments(before, share, observations, a.view)
		}
		t := talk{terms: terms, targets: targets, observations: observations, role: a.role, citations: a.citations, review: review, number: len(out.talks) + 1, stage: assigned, share: share, book: book, source: a.view, mask: a.mask, commands: commands,
			packages: st.ID == string(domain.StageBuild), database: st.ID == string(domain.StageApp), evidence: a.evidence, spaces: a.evidence.spaces, model: a.h.cfg.Model,
			scratch: a.job.Scratch, protect: []string{a.job.Snapshot.SnapshotDir},
			limit: within, deadline: deadline, hold: a.limits.Hold, once: a.failures > 0 && !a.answered || rest != nil, pictures: pictures, taskID: a.currentTask, epoch: a.job.Epoch,
			gaps: func() []guide.Gap {
				lists := book.Lists()
				gaps := append(a.guide.Missing(st, before, f.known(lists), share, f.Order), guide.UnfoundGap(book.Unfound())...)
				if a.citations != nil {
					gaps = append(gaps, a.citations.gaps(lists)...)
				}
				return gaps
			},
			unseen:     func() []string { return a.guide.Unseen(st, before, book.Lists(), share) },
			unanswered: func() []guide.Entry { return a.guide.Unanswered(st, before, book.Lists()) },
			prompt: func(tools []string, minutes int) (string, error) {
				in := promptInput{peer: a.job.Revision != nil, review: review, pack: a.guide, stage: assigned, before: before, facts: a.earlier.known(st, share, a.earlier.missed(st.ID, share, book.Lists(), data)), share: a.reviewQuestions(st, share), tools: tools, restored: a.restored, minutes: minutes, limit: a.limits.PromptBytes, mask: a.mask}
				in.targets = targets
				if a.role == "usage" {
					return usagePrompt(in, observations, terms)
				}
				if (i > 0 || resumeWithoutPictures) && st.Per != guide.PerProblem && !(a.initial != nil && st.ID == "test") {
					// Problems are argued again independently of each other.
					in.earlier = book.Lists()
				}
				if lacking != "" {
					in.lacking = "\n명령 도구가 없다: " + conditionOf(lacking).Reason
				}
				return prompt(in)
			}}
		r, queueErr := a.converse(ctx, runner, t)
		if queueErr != nil {
			// Expiry while waiting cannot invalidate earlier acknowledged
			// results. A lost receipt after execution is a different failure.
			if reserved != "" && ctx.Err() == nil && r.record.WorkKey == "" && errors.Is(queueErr, context.DeadlineExceeded) {
				c := conditionOf(ReasonWorkQueue)
				if time.Until(deadline) < shortestMessage {
					c = conditionOf(reserved)
				}
				if len(out.talks) == 0 {
					return a.without(st, f, c, guide.StatusNotDone)
				}
				out.begun = out.begun[:len(out.begun)-1]
				for _, left := range shares[i:] {
					turns = append(turns, guide.Turn{Share: left, Cut: c.Reason, Unblock: c.Unblock})
				}
				limit(c.Code)
				break
			}
			// A missing grant or an unaccepted result cannot support a
			// verdict. No provisional decision from this turn is published.
			if a.partition == 0 || len(out.talks) == 0 || r.uncertain || r.broken != nil {
				return a.queueFailure(st, f, r, queueErr)
			}
			// Only the unacknowledged conversation was rolled back. Keep
			// accepted siblings and leave their remaining scope explicit.
			out.begun = out.begun[:len(out.begun)-1]
			out.stopped = append(out.stopped, r.stopped...)
			c := conditionOf(ReasonWorkQueue)
			turns = append(turns, guide.Turn{Share: share, Cut: c.Reason, Unblock: c.Unblock})
			limit(ReasonWorkQueue)
			continue
		}
		if commands && a.restore(ctx, &out) != nil {
			limit(LimNotRestored)
			commands, lacking, a.site.code = false, ReasonWorkspace, ReasonWorkspace
		}
		if r.untested {
			limit(opencode.LimVersionUntested)
		}
		if r.hid {
			limit(LimSecretLinesHidden)
		}
		if blind != "" && r.browsed() {
			limit(LimWithoutPictures + ":" + blind)
		}
		out.talks = append(out.talks, r.record)
		out.stopped = append(out.stopped, r.stopped...)
		if ctx.Err() != nil {
			return out
		}
		if r.broken != nil {
			broken = r.record.Ended
		}
		if r.answered && !a.answered {
			a.answered, a.failures = true, 0
		}
		if rest != nil && r.answered && rest.failed == ReasonRequestRefused {
			a.unpictured = rest.failed
		}
		switch {
		case r.uncertain:
			uncertain = true
			a.halted = ReasonStopped
		case r.stop != "" && a.evidence.spaces != nil && r.record.Messages == 0:
			// The space did not open: this node has none after all.
			commands, lacking, a.site.code = false, r.stop, r.stop
			switch {
			case st.Commands == guide.CommandsOptional:
				out.talks, out.begun = out.talks[:len(out.talks)-1], out.begun[:len(out.begun)-1]
				i--
				continue
			case len(out.talks) == 1:
				return a.without(st, f, conditionOf(r.stop), guide.StatusNotDone)
			}
		case r.stop != "":
			a.halted = r.stop
		case r.failed != "":
			if commands && review == nil {
				again = a.remains(st, before, book, share, within, deadline, r)
			}
			if again != nil {
				// Its turn is that of the conversation that goes on with it.
				i--
				continue
			}
			failed = r.failed
			if a.failures++; a.answered && a.failures >= failuresInARow {
				a.halted = r.failed
			}
		default:
			a.failures = 0
			if rest == nil && !commands && r.broken == nil && unansweredReview(r.record) {
				left := within - r.record.EndedAt.Sub(r.record.StartedAt)
				if left >= shortestMessage && time.Until(deadline) >= shortestMessage {
					again = &remainder{share: share, limit: left}
					i--
					continue
				}
			}
		}
		if review != nil {
			review.finish(book, r)
		} else if st.Per == guide.PerProblem {
			for _, problem := range share[st.Each[0]] {
				if check := proposedExclusion(problem, book, r, within); check != nil {
					if a.job.Revision != nil {
						check.linkPromise(before)
					}
					reviews = append(reviews, check)
					shares = append(shares, guide.Share{st.Each[0]: {problem}})
				}
			}
		}
		turns = append(turns, r.turn)
	}

	recorded := book.Recorded()
	noRecords := func() outcome {
		// Never publish provisional verdicts, even after a failed write.
		lost := a.without(st, f, conditionOf(ReasonWorkspace), guide.StatusNotDone)
		lost.stopped, lost.status, lost.reason = out.stopped, domain.TaskFailed, ReasonWorkspace
		if uncertain {
			lost.reason = nodeRecovery
		}
		return lost
	}
	unsettled := 0
	for _, review := range reviews {
		v := review.verdict(a.earlier.problem(review.problem.Str("id")))
		if err := book.Put(listVerdicts, v); err != nil {
			return noRecords()
		}
		if review.decision == nil {
			unsettled++
		}
	}
	if len(reviews) > 0 {
		if err := replaceFile(filepath.Join(dir, "records.json"), book.Lists()); err != nil {
			return noRecords()
		}
	}
	records := guide.Records{Lists: book.Lists(), Turns: turns, Findings: f.Order, Commands: a.finished(out.first), Untouched: recorded == 0, Unfound: book.Unfound(), Narrowed: a.change != nil}
	own := recorded > 0 || a.change.clean(st.ID, f)
	if own {
		a.fill(st, book, f, shares[:firstTurns], over, turns, &records)
	}
	if unsettled > 0 {
		// A fallback verdict is the platform's, not a model finish.
		records.Filled += unsettled
		records.Fill = strings.TrimSpace(fmt.Sprintf("%s 문제 %d개는 반박을 확인하지 못해 남겼다", records.Fill, unsettled))
	}
	out.turns = turns
	out.Settled = a.guide.Settle(st, before, records)
	if !own {
		// What the platform itself adds is no record of the stage.
		a.fill(st, book, f, shares[:firstTurns], over, turns, &records)
	}
	if out.Status != guide.StatusNotApplicable {
		a.carry(st, book)
	}
	out.lists = book.Lists()
	if a.role == "referee" || a.role == "usage" {
		// Coverage includes missing assignments. The independent review
		// itself must not take credit for verdicts inserted by fill.
		out.lists[listVerdicts] = book.Submitted(listVerdicts)
	}
	out.status = domain.TaskSucceeded
	switch {
	case uncertain:
		out.status, out.reason = domain.TaskFailed, nodeRecovery
	case recorded > 0:
	case broken != "":
		out.status, out.reason = domain.TaskFailed, broken
	case failed != "" && !slices.ContainsFunc(turns, func(t guide.Turn) bool { return t.Finish != nil }):
		out.status, out.reason = domain.TaskFailed, failed
	}
	return out
}

const nodeRecovery = "recovery_required"

// A paired reader that never used a tool has no evidence or partial
// submission to carry over. Its replacement must obtain its own grant.
func unansweredReview(c stagedoc.Conversation) bool {
	return c.WorkKey != "" && (c.Role == "trace" || c.Role == "counterexample") &&
		c.Ended == ReasonUnfinished && c.Messages == maxMessages && !c.Discarded &&
		c.Finish == nil && c.Records == 0 && len(c.Tools) == 0
}

// remainder is what is left of a conversation's share and of its time.
type remainder struct {
	share guide.Share
	limit time.Duration
	// failed names the provider failure that requires omitting pictures.
	failed string
}

// remains is what a conversation the provider failed leaves to one without
// pictures: nil when it was shown none, when its share has a result for
// everything, or when no time is left. A rate limit has nothing to do with
// what a request holds.
func (a *attempt) remains(st *guide.Stage, before *guide.Result, book *guide.Book, share guide.Share, limit time.Duration, deadline time.Time, r talked) *remainder {
	if r.pictures == 0 || r.failed == "model_rate_limited" {
		return nil
	}
	out := &remainder{failed: r.failed, limit: limit - r.record.EndedAt.Sub(r.record.StartedAt) + r.spent}
	if out.limit < shortestMessage || time.Until(deadline) < shortestMessage {
		return nil
	}
	if share != nil {
		if out.share = a.guide.Rest(st, before, book.Lists(), share); out.share == nil {
			return nil
		}
	}
	return out
}

// finished counts the commands from one number on that ended by themselves
// or answered.
func (a *attempt) finished(from int) int {
	n := 0
	for _, c := range a.evidence.commands()[from:] {
		if c.Finished() || c.Ready {
			n++
		}
	}
	return n
}

// restore puts the project's own files in the working copy back and keeps
// what else the commands made.
func (a *attempt) restore(ctx context.Context, out *outcome) error {
	r, err := a.site.guard.RestoreListed(ctx)
	for _, p := range r.Restored {
		if !slices.Contains(out.changed, p) {
			out.changed = append(out.changed, p)
		}
		if !slices.Contains(a.restored, p) {
			a.restored = append(a.restored, p)
		}
	}
	return err
}

const (
	listProblems = "problems"
	listVerdicts = "verdicts"
)

// fill writes what the platform knows by itself: which tools ran, and that a
// problem nobody judged is unconfirmed. One of the last analysis keeps the
// verdict it has: it counts as left, and no verdict is recorded for it.
func (a *attempt) fill(st *guide.Stage, book *guide.Book, f facts, shares []guide.Share, over []guide.Entry, turns []guide.Turn, r *guide.Records) {
	lists := book.Lists()
	for _, name := range st.Lists {
		if f.checks != nil && name == "tools" {
			f.checks.record(book, lists[name], f.Entries[name], a.evidence)
			continue
		}
		if len(lists[name]) > 0 {
			continue
		}
		for _, e := range f.Entries[name] {
			_ = book.Put(name, e)
		}
	}
	if _, judges := st.Records[listVerdicts]; judges && st.Per == guide.PerProblem {
		judged := map[string]bool{}
		for _, e := range lists[listVerdicts] {
			judged[e.Str("problem_id")] = true
		}
		var kept []guide.Entry
		put := func(p guide.Entry, why string) {
			if judged[p.Str("id")] {
				return
			}
			if a.earlier.problem(p.Str("id")) != nil {
				kept = append(kept, guide.Entry{"problem_id": p.Str("id")})
				r.Filled++
				return
			}
			// How often it happens is what the stage that found it said.
			if book.Put(listVerdicts, guide.Entry{"problem_id": p.Str("id"), "verdict": guide.VerdictUnconfirmed, "occurs": p.Str("occurs"), "reason": why}) == nil {
				r.Filled++
			}
		}
		for i, s := range shares {
			why := "판정을 남기지 못하고 끝났다"
			if turns[i].Finish == nil && turns[i].Cut != "" {
				why = turns[i].Cut
			}
			for _, list := range sharedLists(s) {
				for _, p := range s[list] {
					put(p, why)
				}
			}
		}
		reached := r.Filled
		for _, p := range over {
			put(p, fmt.Sprintf("한 분석에서 다시 따지는 %d개를 넘었다", a.limits.Problems))
		}
		r.OverLimit = r.Filled - reached
		var left []string
		if n := r.Filled - len(kept); n > 0 {
			left = append(left, fmt.Sprintf("문제 %d개는 다시 따지지 못해 확인 못 함으로 남겼다", n))
		}
		if n := len(kept); n > 0 {
			left = append(left, fmt.Sprintf("지난 분석의 문제 %d개는 다시 따지지 못해 지난 판정을 그대로 두었다", n))
		}
		r.Fill = strings.Join(left, ". ")
		r.Lists = book.Lists()
		r.Lists[listVerdicts] = append(r.Lists[listVerdicts], kept...)
		return
	}
	r.Lists = book.Lists()
}

// write saves the stage's record with the outputs and pictures of its
// commands.
func (a *attempt) write(st *guide.Stage, order int, spec analysis.TaskSpec, f facts, out *outcome, started time.Time) ([]analysis.ArtifactFile, error) {
	dir := filepath.Join(a.dir(), strings.TrimPrefix(spec.Key, stagedoc.TaskPrefix))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	commands, files, err := a.evidence.save(filepath.Join(dir, "commands"), out.first, func(n int) int {
		turn := 1
		for i, first := range out.begun {
			if n >= first {
				turn = i + 1
			}
		}
		return turn
	})
	if err != nil {
		return nil, err
	}
	if a.initial != nil && executionStage(st.ID) {
		// File retention limits cannot turn an unsaved output into proof.
		// Preserve the experiment plan even when the observation was lost.
		if dropUnsaved(out.talks, commands) {
			out.incompleteTrial("관측 명령의 전체 출력을 보존하지 못했다")
			r := a.before.Stages[st.ID]
			r.Status, r.Reason = out.Status, out.Reason
		}
	}
	part, err := a.guide.EncodeStage(st.ID, a.before.Stages[st.ID])
	if err != nil {
		return nil, err
	}
	digest := a.guide.SHA256
	if a.job.Revision != nil {
		digest = a.job.Revision.GuideSHA256
	}
	d := stagedoc.Document{Reviews: out.reviews, Revision: a.job.Revision, Requirements: out.requirements, RunID: a.job.RunID, AttemptID: a.job.AttemptID, Snapshot: a.job.Snapshot.Digest, TaskKey: spec.Key, Stage: st.ID, Title: st.Title, Order: order + 1,
		GuideSHA256: digest, Project: stagedoc.Project(a.before.Project), Result: part, Why: out.Why, Condition: out.condition, Changes: out.Changes,
		StartedAt: started, EndedAt: time.Now().UTC(), Conversations: out.talks, Commands: commands, ChangedFiles: slices.Clone(out.changed), Findings: f.Findings, Limitations: out.limitations, Saved: a.kept.record(st.ID),
		Earlier: a.earlier.record(st.ID), Change: a.change.record(st.ID, a.before.Stages[st.ID])}
	if spec.Key == stagedoc.JudgmentTask {
		d.Title = spec.Title
	}
	if domain.Stage(st.ID) == domain.StageBuild {
		a.prepared = a.preparation(commands, out.lists["recipes"])
		d.Preparation = a.prepared
	} else if a.prepared != nil && usesPreparation(st.ID) && a.site != nil && a.site.code == "" {
		d.PreparationID = a.prepared.ID
	}
	if a.evidence.spaces != nil {
		all := a.evidence.spaces.Connections()
		for _, c := range all[min(a.asked, len(all)):] {
			d.Connections = append(d.Connections, stagedoc.Connection{Host: c.Host, Port: c.Port, Opened: c.Allowed, Reason: c.Reason, Requests: c.Count, SentBytes: c.SentBytes, ReceivedBytes: c.ReceivedBytes})
		}
		a.asked = len(all)
	}
	// The names a model gave its pictures and the addresses its commands
	// asked for are no records of a list: they are masked here.
	for i := range d.Commands {
		if s := d.Commands[i].Screen; s != nil {
			s.Name = a.mask(s.Name)
		}
	}
	for i := range d.Connections {
		d.Connections[i].Host = a.mask(d.Connections[i].Host)
	}
	for i := range d.ChangedFiles {
		d.ChangedFiles[i] = a.mask(d.ChangedFiles[i])
	}
	if p, err := stagedoc.ReadPart(part); err == nil {
		d.Symbols = a.symbols(p.Lists["problems"])
	}
	b, err := stagedoc.Encode(d)
	if err != nil {
		return nil, err
	}
	name := filepath.Join(dir, "stage.json")
	if err := os.WriteFile(name, b, 0o600); err != nil {
		return nil, err
	}
	return append([]analysis.ArtifactFile{{Path: name, Role: "other", MediaType: stagedoc.MediaType}}, files...), nil
}

// replaceFile writes v as JSON in one step.
func replaceFile(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.WriteFile(name+".new", b, 0o600); err != nil {
		return errors.Join(err, os.Remove(name+".new"))
	}
	return os.Rename(name+".new", name)
}
