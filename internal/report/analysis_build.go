package report

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// StageRecordDecoder reads the record of one analysis stage. The report
// takes a stage's lists by name and shows the ones it does not know as they
// are, so a guide may add a list without a change here.
type StageRecordDecoder struct{}

func (StageRecordDecoder) Key() DecoderKey {
	return DecoderKey{MediaType: stagedoc.MediaType, SchemaVersion: stagedoc.SchemaVersion, Kind: stagedoc.Kind}
}

// stageRecord is an accepted stage record with its part of the result.
type stageRecord struct {
	doc        stagedoc.Document
	part       stagedoc.Part
	artifactID string
	execution  string
}

func (StageRecordDecoder) Decode(ctx DecodeContext, art ArtifactRef, body []byte) (Contribution, error) {
	d, err := stagedoc.Decode(body, stagedoc.Expect{RunID: ctx.RunID, AttemptID: ctx.AttemptID, Snapshot: ctx.Snapshot.ManifestDigest, TaskKey: ctx.Task.Key})
	if err != nil {
		return Contribution{}, err
	}
	if ctx.AnalysisRevision == nil && d.Revision != nil || ctx.AnalysisRevision != nil && (d.Revision == nil || *d.Revision != *ctx.AnalysisRevision) {
		return Contribution{}, errors.New("stage record has a different analysis revision")
	}
	if art.Role != "other" || ctx.Task.Stage != d.Stage {
		return Contribution{}, errors.New("the stage record is not where the stage's task leaves it")
	}
	part, err := stagedoc.ReadPart(d.Result)
	if err != nil {
		return Contribution{}, err
	}
	rec := &stageRecord{doc: d, part: part, artifactID: art.ID, execution: ctx.TaskExecutionID}
	if err := rec.check(ctx.Source.Lookup); err != nil {
		return Contribution{}, err
	}
	return Contribution{Stage: rec, Limitations: d.Limitations}, nil
}

var (
	recordID     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	commandID    = regexp.MustCompile(`^C[1-9][0-9]*$`)
	recordPlace  = regexp.MustCompile(`^(.+?):([1-9][0-9]{0,8})(?:-([1-9][0-9]{0,8}))?$`)
	itemCategory = map[string]string{ItemError: "correctness", ItemVulnerability: "security", ItemDocGap: "api_contract", ItemImprovement: "maintainability"}
)

// entry is one record of a stage's list.
type entry map[string]any

func (e entry) str(field string) string { s, _ := e[field].(string); return s }

// reason and note are the stage's own words, never a code.
func (e entry) reason() string { return e.str("reason") }
func (e entry) note() string   { return e.str("note") }

func (e entry) strs(field string) []string {
	l, _ := e[field].([]any)
	out := make([]string, 0, len(l))
	for _, v := range l {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (e entry) places(field string) []AnalysisPlace {
	out := []AnalysisPlace{}
	for _, s := range e.strs(field) {
		if p, ok := placeOf(s); ok {
			out = append(out, p)
		}
	}
	return out
}

func placeOf(s string) (AnalysisPlace, bool) {
	m := recordPlace.FindStringSubmatch(s)
	if m == nil {
		return AnalysisPlace{}, false
	}
	p := AnalysisPlace{Path: m[1]}
	fmt.Sscan(m[2], &p.StartLine)
	p.EndLine = p.StartLine
	if m[3] != "" {
		fmt.Sscan(m[3], &p.EndLine)
	}
	return p, p.EndLine >= p.StartLine
}

func (s *stageRecord) list(name string) []entry {
	if s == nil {
		return nil
	}
	l := s.part.Lists[name]
	out := make([]entry, len(l))
	for i := range l {
		out[i] = l[i]
	}
	return out
}

// check refuses a record the report could not show: a problem, a checklist
// item or a promise without what every reader of the report relies on. The
// recorder refuses such an entry already.
func (s *stageRecord) check(lookup func(string) (string, bool)) error {
	place := func(text string) error {
		p, ok := placeOf(text)
		if ok {
			_, ok = lookup(p.Path)
		}
		if !ok {
			return fmt.Errorf("%q is no place in the snapshot", text)
		}
		return nil
	}
	for _, opinion := range s.doc.Reviews {
		for _, file := range opinion.Files {
			if _, ok := lookup(file); !ok {
				return errors.New("peer observation outside snapshot")
			}
		}
		for _, at := range opinion.Locations {
			if err := place(at); err != nil {
				return err
			}
		}
	}
	for _, src := range s.doc.Requirements {
		if err := place(src.Location); err != nil {
			return err
		}
	}
	if p := s.doc.Preparation; p != nil {
		for _, u := range p.Units {
			for name, want := range u.Manifests {
				if got, ok := lookup(name); !ok || got != want {
					return errors.New("invalid preparation digest")
				}
			}
		}
	}
	for name, l := range s.part.Lists {
		for _, raw := range l {
			e := entry(raw)
			for _, text := range append(e.strs("locations"), e.str("location")) {
				if text == "" {
					continue
				}
				if err := place(text); err != nil {
					return err
				}
			}
			for _, field := range []string{"id", "checklist_id", "promise_id", "problem_id"} {
				if v := e.str(field); v != "" && !recordID.MatchString(v) {
					return fmt.Errorf("%q is no id", v)
				}
			}
			if v := e.str("occurs"); v != "" && !slices.Contains(problemOccurs, v) {
				return fmt.Errorf("%q does not say how often a problem happens", v)
			}
			if name != "problems" {
				continue
			}
			if e.str("id") == "" || itemCategory[e.str("result_item")] == "" || !severities[e.str("severity")] || e.str("title") == "" || e.str("condition") == "" ||
				e.str("impact") == "" || e.str("fix") == "" {
				return errors.New("a problem without its parts")
			}
		}
	}
	for _, c := range s.doc.Commands {
		if !commandID.MatchString(c.ID) {
			return fmt.Errorf("%q is no command number", c.ID)
		}
	}
	return nil
}

// stagesRead are the records of one run's stages while its analysis is
// composed.
type stagesRead struct {
	r        *Report
	states   map[string]*taskState
	index    map[string]string
	records  map[string]*stageRecord
	artifact map[string]map[string]string
	commands map[string]placedCommand
	verdicts map[string]entry
	items    map[string]entry
	// kept are the ids of the saved checklist the analysis started from.
	kept     map[string]bool
	promises map[string]entry
	problems []*foundProblem
	byID     map[string]*foundProblem
	// leftOut counts the problems the last analysis left that this one did not
	// go on with.
	leftOut int
}

type placedCommand struct {
	stage string
	index int
	c     stagedoc.Command
}

// foundProblem is a recorded problem with the finding made of it.
type foundProblem struct {
	stage   string
	e       entry
	verdict entry
	f       Finding
	// links are the checks that name it, in stage order.
	links []stageLink
	// outside: it has places, and none belongs to the pull request's change.
	outside bool
	// left is a problem the last analysis left, index its place among them and
	// basis its identity; nil for one a stage of this analysis found.
	left  *stagedoc.Problem
	index int
	basis FingerprintBasis
}

// stageLink is a check of a stage that names a problem.
type stageLink struct {
	stage string
	e     entry
}

func readStages(r *Report, states map[string]*taskState, index map[string]string) *stagesRead {
	s := &stagesRead{r: r, states: states, index: index, records: map[string]*stageRecord{}, artifact: map[string]map[string]string{},
		commands: map[string]placedCommand{}, verdicts: map[string]entry{}, items: map[string]entry{}, kept: map[string]bool{}, promises: map[string]entry{}, byID: map[string]*foundProblem{}}
	for _, id := range domain.TaskStages {
		if st := states[stagedoc.TaskPrefix+string(id)]; st != nil && st.stage != nil && !st.rejected {
			s.records[string(id)] = st.stage
			for i, c := range st.stage.doc.Commands {
				s.commands[c.ID] = placedCommand{string(id), i, c}
			}
		}
	}
	// Preliminary decisions run before QA under their own lease. Keep their
	// sessions and causes without copying old verdicts over a new judgment.
	s.readJudgments()
	// A saved output or screen is an artifact of its stage's task, found by
	// its content.
	for _, a := range r.Artifacts {
		if stage, ok := strings.CutPrefix(deref(a.TaskKey), stagedoc.TaskPrefix); ok && a.Role == "other" {
			if s.artifact[stage] == nil {
				s.artifact[stage] = map[string]string{}
			}
			if key := a.MediaType + "\x00" + a.SHA256; s.artifact[stage][key] == "" {
				s.artifact[stage][key] = a.ID
			}
		}
	}
	for _, e := range s.records["recheck"].list("verdicts") {
		s.verdicts[e.str("problem_id")] = e
	}
	for _, e := range s.records["checklist"].list("items") {
		s.items[e.str("id")] = e
	}
	if rec := s.records["checklist"]; rec != nil && rec.doc.Saved != nil {
		for _, id := range rec.doc.Saved.Items {
			s.kept[id] = true
		}
	}
	for _, e := range s.records["documents"].list("promises") {
		s.promises[e.str("id")] = e
	}
	for _, id := range domain.TaskStages {
		for _, e := range s.records[string(id)].list("problems") {
			if s.byID[e.str("id")] != nil {
				continue // the recorder refuses an id another stage took
			}
			p := &foundProblem{stage: string(id), e: e, verdict: s.verdicts[e.str("id")]}
			if c, places := s.records[string(id)].doc.Change, e.strs("locations"); c != nil && len(places) > 0 {
				p.outside = !slices.ContainsFunc(places, func(place string) bool { return slices.Contains(c.Near, place) })
			}
			s.byID[e.str("id")] = p
			s.problems = append(s.problems, p)
		}
	}
	s.carry()
	for _, id := range domain.TaskStages {
		s.each(string(id), func(_ string, e entry) {
			for _, pid := range e.strs("problem_ids") {
				if p := s.byID[pid]; p != nil {
					p.links = append(p.links, stageLink{string(id), e})
				}
			}
		})
	}
	for _, p := range s.problems {
		p.f = s.finding(p)
	}
	s.combineProblems()
	return s
}

// each goes through a stage's lists in the order it recorded them.
func (s *stagesRead) each(stage string, f func(list string, e entry)) {
	rec := s.records[stage]
	if rec == nil {
		return
	}
	for _, name := range rec.part.Names {
		for _, e := range rec.list(name) {
			f(name, e)
		}
	}
}

// Fixed sentences of a problem's finding.
const (
	textStageSeverity         = "단계가 매긴 심각도입니다."
	textStageSeverityAgain    = "재확인에서 다시 정한 심각도입니다."
	textStagePlace            = "단계가 적은 위치입니다."
	textPriorityOrder         = "종합에서 고른 문제가 없어 확인 여부, 심각도와 발생 빈도에 따라 골랐습니다."
	textStageRecord           = "단계가 남긴 기록입니다."
	textEarlierRecord         = "지난 분석에서 이어받은 기록입니다."
	textStageProblemVerify    = "문제에 적힌 조건을 다시 만들어 같은 일이 일어나지 않는지 봅니다."
	textStageUnverified       = "인용한 명령의 실행 결과를 확인하지 못했습니다."
	textStageRecordMissing    = "실행이 이 단계의 기록을 남기지 않고 끝났습니다."
	textStageRecordUnreadable = "이 단계의 기록을 읽을 수 없습니다."
)

func init() {
	for _, s := range []string{textStageSeverity, textStageSeverityAgain, textStagePlace, textPriorityOrder, textStageRecord, textEarlierRecord, textStageProblemVerify, textStageRecordMissing, textStageRecordUnreadable} {
		safeTemplates[s] = true
	}
}

// finding is the finding of a problem (docs/REPORT.md#분석-결과): its text
// and places are the stage's, its validation and severity follow the recheck. A
// problem an earlier analysis found keeps its verdict and its identity: its
// commands are that analysis's, and what this one recorded of it stands for
// them.
func (s *stagesRead) finding(p *foundProblem) Finding {
	e, v := p.e, p.verdict
	switch {
	case p.left != nil && v == nil:
		v = p.left.Verdict
	case v.str("verdict") == VerdictReproduced && !s.reproduction(e, v):
		v = maps.Clone(v)
		v["verdict"], v["reason"] = VerdictUnconfirmed, textStageUnverified
	}
	at := guide.Stand(guide.Entry(e), guide.Entry(v))
	e = p.moved(at.Verdict)
	x := &FindingProblem{ID: e.str("id"), Stage: p.stage, ResultItem: at.Item, Occurs: at.Occurs, Verdict: at.Verdict, VerdictReason: v.str("reason"),
		BrokenPromise: v.str("broken_promise"), UserHarm: v.str("user_harm"), ChecklistID: e.str("checklist_id"), PromiseID: e.str("promise_id"), Commands: []string{}}
	if item := e.str("result_item"); item != at.Item {
		x.RecordedItem = item
	}
	reason := textStageSeverity
	if severity := e.str("severity"); severity != at.Severity {
		x.RecordedSeverity, reason = severity, textStageSeverityAgain
	}
	validation := verdictValidation[x.Verdict]
	f := Finding{SchemaVersion: "0.1", ID: "problem_" + x.ID, Title: titleOf(e), Category: itemCategory[x.ResultItem], Severity: at.Severity, SeverityReason: reason,
		Validation: validation, Disposition: "open", Impact: e.str("impact"), Locations: []Location{}, Evidence: []Evidence{}, CounterevidenceIDs: []string{}, ObservationIDs: []string{},
		Recommendation: Recommendation{Summary: e.str("fix"), Tradeoffs: []string{}}, Limitations: []string{}, Problem: x}
	if x.ResultItem == ItemImprovement {
		switch p.stage {
		case string(domain.StageLoad):
			f.Category = "performance"
		case string(domain.StageTest):
			f.Category = "test_gap"
		}
	}
	for _, l := range e.places("locations") {
		f.Locations = append(f.Locations, s.location(l))
	}
	first := s.evidence(&f, e)
	var again []string
	if v != nil {
		again = s.evidence(&f, v)
	}
	if len(first) == 0 || p.left != nil {
		first = append(first, s.recordEvidence(&f, p))
	}
	kind := "inferred"
	if validation == ValidationReproduced {
		kind = "observed"
	}
	f.Claims = []Claim{{Assertion: f.Title, Kind: kind, EvidenceIDs: first}}
	condition := Condition{Statement: e.str("condition"), Status: "assumed", EvidenceIDs: []string{}}
	if validation != ValidationRefuted {
		condition.EvidenceIDs = first
		if len(again) > 0 {
			condition.EvidenceIDs = again
		}
	} else {
		f.CounterevidenceIDs = append(f.CounterevidenceIDs, again...)
	}
	if validation == ValidationReproduced || validation == ValidationSupported {
		condition.Status = "verified"
	}
	f.Conditions = []Condition{condition}
	f.Verification = []string{textStageProblemVerify}
	if item := s.items[x.ChecklistID]; item.str("how_to_check") != "" {
		f.Verification = []string{item.str("how_to_check")}
	}
	if p.left != nil {
		x.Earlier = p.carried(x.Verdict)
		f.Fingerprint, f.FingerprintBasis = p.left.Fingerprint, &p.basis
		return f
	}
	setProblemFingerprint(&f, p, s.records[p.stage].doc.Symbols, s.kept[x.ChecklistID])
	return f
}

// titleOf is the title of a problem; a very short one is read with its
// condition.
func titleOf(e entry) string {
	title := e.str("title")
	if utf8.RuneCountInString(title) < 5 {
		title += ": " + e.str("condition")
	}
	for utf8.RuneCountInString(title) < 5 {
		title += "."
	}
	return title
}

func (s *stagesRead) known(command string) bool { _, ok := s.commands[command]; return ok }

// A command number is assigned before a command starts. A signal can be
// the observed failure, and a completed browser step has no exit code.
// Stopping a service can preserve a readiness check that already succeeded.
func commandObserved(kind, state string, exit *int, signal string, ready bool) bool {
	answered := ready && (kind == "app" || kind == "database")
	switch state {
	case "exited":
		return exit != nil || signal != "" || kind == "browser" || answered
	case "stopped", "space_ended", "running":
		return answered
	default:
		return false
	}
}

func (p placedCommand) observed() bool {
	c := &p.c
	return commandObserved(c.Kind, c.State, c.ExitCode, c.Signal, c.Ready && c.ReadyURL != "")
}

func (s *stagesRead) observed(id string) bool { return s.commands[id].observed() }

func (s *stagesRead) location(p AnalysisPlace) Location {
	return Location{SnapshotID: s.r.Inputs.SnapshotID, Path: p.Path, StartLine: p.StartLine, EndLine: p.EndLine}
}

// evidence adds the places and commands a record cites to the finding's
// evidence, once each, and returns their ids.
func (s *stagesRead) evidence(f *Finding, e entry) []string {
	var ids []string
	add := func(key string, x Evidence) {
		x.ID = "ev_" + domain.Digest([]byte(f.ID + "\x00" + key))[:24]
		if !slices.ContainsFunc(f.Evidence, func(o Evidence) bool { return o.ID == x.ID }) {
			f.Evidence = append(f.Evidence, x)
		}
		if !slices.Contains(ids, x.ID) {
			ids = append(ids, x.ID)
		}
	}
	for _, p := range e.places("locations") {
		sha, ok := s.index[p.Path]
		if !ok {
			continue
		}
		kind := "code"
		if stagedoc.DocumentPath(p.Path) {
			kind = "document"
		}
		l := s.location(p)
		add(p.Path+"\x00"+itoa(p.StartLine)+"\x00"+itoa(p.EndLine), Evidence{Kind: kind, Description: textStagePlace, Location: &l, BlobSHA256: sha})
	}
	for _, id := range e.strs("evidence") {
		at := s.commands[id]
		if !at.observed() {
			continue
		}
		if !slices.Contains(f.Problem.Commands, id) {
			f.Problem.Commands = append(f.Problem.Commands, id)
		}
		rec, pointer, exit := s.records[at.stage], "/commands/"+itoa(at.index), "succeeded"
		if commandFailed(at.c) {
			exit = "failed"
		}
		add(id, Evidence{Kind: "execution", Description: cmp.Or(at.c.Purpose, at.c.Command), ArtifactID: rec.artifactID, TaskExecutionID: rec.execution, ExitStatus: exit, JSONPointer: &pointer, CommandID: id})
	}
	return ids
}

// recordEvidence is where a problem that cites nothing itself, or one an
// earlier analysis found, is recorded.
func (s *stagesRead) recordEvidence(f *Finding, p *foundProblem) string {
	rec, text, pointer := s.records[p.stage], textStageRecord, ""
	if p.left != nil {
		rec, text, pointer = s.records[string(domain.StageEnvironment)], textEarlierRecord, "/earlier/problems/"+itoa(p.index)
	} else {
		pointer = "/result/problems/" + itoa(slices.IndexFunc(rec.list("problems"), func(e entry) bool { return e.str("id") == p.e.str("id") }))
	}
	key := f.ID + "\x00record"
	if p.e.str("id") != f.Problem.ID {
		key += "\x00" + p.e.str("id")
	}
	x := Evidence{ID: "ev_" + domain.Digest([]byte(key))[:24], Kind: "tool", Description: text, ArtifactID: rec.artifactID, TaskExecutionID: rec.execution, JSONPointer: &pointer}
	f.Evidence = append(f.Evidence, x)
	return x.ID
}

// commandFailed reports a command that did not start or ended by itself
// with a signal or anything but 0. One the stage stopped did what it was
// for, and what the browser did has no exit code.
func commandFailed(c stagedoc.Command) bool {
	return c.State == "not_started" || c.State == "exited" && (c.Signal != "" || c.ExitCode != nil && *c.ExitCode != 0)
}

// AnalyzerStages is the analyzer of a stage's problem in its identity.
const AnalyzerStages = "stages"

// causeCheck prefixes the rule of a problem that has no place in the code.
const causeCheck = "check"

// setProblemFingerprint is a problem's identity (A207): the class of the
// problem, its files and the declarations its places stand in, or without a
// place in the code the checklist item and the kind of check that failed.
// Without a declaration nothing tells two problems of one file apart, and the
// id of an item says which item it is only when the item was in the project's
// saved checklist (kept, A224), so the others are weak identities.
func setProblemFingerprint(f *Finding, p *foundProblem, symbols map[string]string, kept bool) {
	b := FingerprintBasis{Producer: ProducerModel, Analyzer: AnalyzerStages, Rule: CauseCandidate + ":" + f.Category}
	for _, l := range f.Locations {
		b.Paths = append(b.Paths, l.Path)
	}
	for _, place := range p.e.strs("locations") {
		b.Symbols = append(b.Symbols, symbols[place])
	}
	if len(b.Paths) == 0 {
		b.Rule = causeCheck + ":" + p.stage + ".problem"
		if len(p.links) > 0 {
			b.Rule = causeCheck + ":" + p.links[0].stage + "." + cmp.Or(p.links[0].e.str("result"), "problem")
		}
		b.Symbols = []string{cmp.Or(f.Problem.ChecklistID, f.Problem.ID)}
	}
	f.Fingerprint = fingerprint(&b, "")
	if len(b.Paths) == 0 && !kept {
		b.MoveKey = ""
	}
	f.FingerprintBasis = &b
}

// composeStages adds the problems of the stages to the findings and the
// static analysis stage's judgements to the observations.
func composeStages(r *Report, states map[string]*taskState, index map[string]string) *stagesRead {
	s := readStages(r, states, index)
	for _, p := range s.problems {
		r.Findings = append(r.Findings, p.f)
	}
	static := s.records[string(domain.StageStaticAnalysis)]
	if static == nil {
		return s
	}
	judged := map[string]*ObservationJudgement{}
	for _, e := range static.list("judgements") {
		j := &ObservationJudgement{Verdict: e.str("verdict"), Reason: e.reason()}
		if p := s.byID[e.str("problem_id")]; p != nil {
			j.FindingID = p.f.ID
		}
		if j.Verdict != JudgedFix && j.Verdict != JudgedSkip || j.Reason == "" {
			continue
		}
		for _, id := range e.strs("finding_ids") {
			if f, ok := static.doc.Findings[id]; ok {
				judged[f.TaskKey+"\x00"+f.ObservationID] = j
			}
		}
	}
	for i := range r.Observations {
		o := &r.Observations[i]
		if j := judged[o.TaskKey+"\x00"+o.ID]; j != nil && o.Metric == nil && !o.Suppressed {
			copy := *j
			o.Judgement = &copy
		}
	}
	return s
}

// analysis composes the analysis part from the records and the findings as
// the report shows them (dispositions applied).
func (s *stagesRead) analysis(revision *domain.AnalysisRevision) *Analysis {
	a := &Analysis{Stages: []AnalysisStage{}, Priorities: []AnalysisPriority{}, Checklist: []AnalysisChecked{}, Promises: []AnalysisPromise{}, Recipes: []AnalysisRecipe{}, Commands: []AnalysisCommand{}}
	for i, id := range domain.TaskStages {
		a.Stages = append(a.Stages, s.stage(i, string(id)))
	}
	a.Commands = s.commandList()
	a.Checklist = s.checklist()
	var outside int
	a.Promises, outside = s.promiseList()
	a.Recipes = s.recipes()
	a.Results = s.results(a)
	a.Earlier = s.earlierOf(a)
	a.Results.DocGap.Promises.OutsideChange = outside
	texts := map[string]string{}
	for _, e := range s.records["summary"].list("texts") {
		texts[e.str("item")] = e.str("text")
	}
	a.Overview = texts["overview"]
	for _, item := range ProblemItems {
		a.Results.Of(item).Text = texts[item]
	}
	a.Results.Implementation.Text, a.Results.NotDone.Text = texts["implementation"], texts["not_done"]
	if revision != nil {
		a.Assessment = &Assessment{Revision: *revision}
	}
	a.Priorities = s.priorities(a)
	if a.Assessment != nil {
		s.composeAssessment(a)
	}
	return a
}

func number(v any) float64 { n, _ := v.(float64); return n }

// placedLists are the lists that have a place of their own in the report.
var placedLists = []string{"problems", "recipes", "promises", "items", "verdicts", "texts", "priorities"}

func (s *stagesRead) stage(i int, id string) AnalysisStage {
	key := stagedoc.TaskPrefix + id
	out := AnalysisStage{ID: id, Title: Korean.Label("analysis.stage." + id), Order: i + 1, TaskKey: key, Status: StageNotDone, DecidedBy: StageRecordMissing}
	rec := s.records[id]
	if rec == nil {
		out.Reason = textStageRecordMissing
		if st := s.states[key]; st != nil && st.rejected {
			out.Reason = textStageRecordUnreadable
		}
		return out
	}
	d := rec.doc
	out.Recorded, out.Title, out.Status, out.Reason, out.Unblock = true, d.Title, rec.part.Status, rec.part.Reason, rec.part.Unblock
	out.DecidedBy, out.Condition, out.StartedAt, out.EndedAt = d.Why, d.Condition, formatTime(d.StartedAt), formatTime(d.EndedAt)
	out.GuideSHA256 = d.GuideSHA256
	for _, c := range d.Conversations {
		if m := (AnalysisModel{Model: c.Model, Effort: c.Effort}); c.Model != "" && !slices.Contains(out.Models, m) {
			out.Models = append(out.Models, m)
		}
	}
	out.Counts.Conversations, out.Counts.Commands = len(d.Conversations), len(d.Commands)
	for _, c := range d.Commands {
		if commandFailed(c) {
			out.Counts.CommandsFailed++
		}
		if c.Screen != nil && s.saved(id, stagedoc.MediaScreen, c.Screen.SHA256) != "" {
			out.Counts.Screens++
		}
	}
	for _, name := range rec.part.Names {
		l := rec.part.Lists[name]
		if name == "problems" {
			out.Counts.Problems = len(l)
			continue
		}
		out.Counts.Records += len(l)
		if slices.Contains(placedLists, name) {
			continue
		}
		rest := []map[string]any{}
		for _, e := range l {
			if name == "cleared" {
				e = s.cleared(e)
			}
			if name != "checks" || !s.placed(id, e) {
				rest = append(rest, s.relatedProblems(e))
			}
		}
		if name == "checks" && len(rest) == 0 {
			continue
		}
		if out.Records == nil {
			out.Records = map[string][]map[string]any{}
		}
		out.Records[name] = rest
	}
	return out
}

// cleared is an entry of the build stage's cleared list with the title the
// last analysis gave what was in the way: the stage names it by its id alone.
func (s *stagesRead) cleared(e entry) entry {
	e = maps.Clone(e)
	e["title"] = e.str("id")
	if left := s.earlier(); left != nil {
		for _, b := range left.Blockers {
			if b.ID == e.str("id") {
				e["title"] = cmp.Or(b.Title, b.ID)
			}
		}
	}
	return e
}

// placed reports a check the checklist or the promises show.
func (s *stagesRead) placed(stage string, e entry) bool {
	if stage == string(domain.StageConformance) {
		return s.promises[e.str("promise_id")] != nil
	}
	return s.items[e.str("checklist_id")] != nil
}

func (s *stagesRead) saved(stage, media, sha string) string {
	return s.artifact[stage][media+"\x00"+sha]
}

func (s *stagesRead) commandList() []AnalysisCommand {
	out := []AnalysisCommand{}
	for _, at := range s.commands {
		c := at.c
		x := AnalysisCommand{ID: c.ID, Stage: at.stage, Kind: c.Kind, Purpose: c.Purpose, Command: c.Command, State: c.State, ExitCode: c.ExitCode, Signal: c.Signal, StartedAt: formatTime(c.StartedAt)}
		if c.EndedAt != nil {
			x.EndedAt = formatTime(*c.EndedAt)
		}
		if c.ReadyURL != "" {
			x.Ready = &c.Ready
		}
		file := func(media, name, sha string, bytes int64, cut bool, why string) *AnalysisSavedFile {
			f := &AnalysisSavedFile{Name: name, Bytes: bytes, Cut: cut, NotSaved: why}
			if why == "" {
				if f.ArtifactID = s.saved(at.stage, media, sha); f.ArtifactID == "" {
					f.NotSaved = stagedoc.NotSavedRead
				}
			}
			return f
		}
		if o := c.Output; o != nil {
			x.Output = file(stagedoc.MediaOutput, "", o.SHA256, o.Bytes, o.Cut, o.NotSaved)
		}
		if o := c.Screen; o != nil {
			x.Screen = file(stagedoc.MediaScreen, o.Name, o.SHA256, o.Bytes, false, o.NotSaved)
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b AnalysisCommand) int { return commandOrder(a.ID, b.ID) })
	return out
}

// commandOrder orders command numbers as numbers.
func commandOrder(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) }

// knownCommands are the cited commands the report has.
func (s *stagesRead) knownCommands(ids []string) []string {
	var out []string
	for _, id := range ids {
		if s.known(id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// linkedTo are the findings of the problems that name an item or promise
// themselves or are named by a check of it.
func (s *stagesRead) linkedTo(field, id string) []string {
	out := []string{}
	for _, p := range s.problems {
		if p.e.str(field) == id {
			out = append(out, p.f.ID)
		}
	}
	for _, p := range s.problems {
		if !slices.Contains(out, p.f.ID) && slices.ContainsFunc(p.links, func(l stageLink) bool { return l.e.str(field) == id }) {
			out = append(out, p.f.ID)
		}
	}
	return out
}

// checksOf are the checks of a stage about one item.
func (s *stagesRead) checksOf(stage domain.Stage, field, id string) []entry {
	return slices.DeleteFunc(s.records[string(stage)].list("checks"), func(e entry) bool { return e.str(field) != id })
}

// standing reports a failed check that still says something is broken: not
// every problem it showed was argued again and found wrong or fixed.
func (s *stagesRead) standing(e entry) bool {
	ids := e.strs("problem_ids")
	return len(ids) == 0 || slices.ContainsFunc(ids, func(id string) bool { p := s.byID[id]; return p == nil || !refutedVerdict(p.f.Problem.Verdict) })
}

// brokenUnderLoad reports that the load stage saw the item give a wrong value
// after changes made together, or lose data over a restart, and that its
// problem still stands. A record that names no item is about the items its
// standing problems name.
func (s *stagesRead) brokenUnderLoad(id string) bool {
	about := func(e entry) bool {
		if own := e.str("checklist_id"); own != "" {
			return own == id && s.standing(e)
		}
		return slices.ContainsFunc(e.strs("problem_ids"), func(problem string) bool {
			p := s.byID[problem]
			return p != nil && p.e.str("checklist_id") == id && !refutedVerdict(p.f.Problem.Verdict)
		})
	}
	load := s.records[string(domain.StageLoad)]
	for list, result := range map[string]string{"concurrent_checks": "broken", "restart_checks": "data_lost"} {
		if slices.ContainsFunc(load.list(list), func(e entry) bool { return e.str("result") == result && about(e) }) {
			return true
		}
	}
	return false
}

func (s *stagesRead) checklist() []AnalysisChecked {
	out := []AnalysisChecked{}
	for _, item := range s.records[string(domain.StageChecklist)].list("items") {
		id := item.str("id")
		at, _ := placeOf(item.str("location"))
		x := AnalysisChecked{ID: id, Kind: item.str("kind"), Name: item.str("name"), HowToCheck: item.str("how_to_check"), Location: at, Level: LevelUnchecked,
			Test: AnalysisTestCheck{Result: ResultNotTried}, CodeReview: AnalysisReviewPair{Errors: AnalysisReviewCheck{Result: ResultNotTried}, Security: AnalysisReviewCheck{Result: ResultNotTried}},
			App: AnalysisAppCheck{Result: ResultNotTried, Checks: []AnalysisAppTry{}}, FindingIDs: s.linkedTo("checklist_id", id), Saved: s.kept[id]}
		works, broken := false, s.brokenUnderLoad(id)
		count := func(e entry) {
			switch e.str("result") {
			case "pass":
				works = true
			case "fail":
				works, broken = works || !s.standing(e), broken || s.standing(e)
			}
		}
		if l := s.checksOf(domain.StageTest, "checklist_id", id); len(l) > 0 {
			e := l[0]
			x.Test = AnalysisTestCheck{Result: e.str("result"), Origin: e.str("origin"), TestPath: e.str("test_path"), Note: e.str("note"), Commands: s.knownCommands(e.strs("evidence"))}
			count(e)
		}
		for _, e := range s.checksOf(domain.StageCodeReview, "checklist_id", id) {
			c := AnalysisReviewCheck{Result: e.str("result"), Files: e.strs("files"), Note: e.str("note")}
			if e.str("focus") == "security" {
				x.CodeReview.Security = c
			} else {
				x.CodeReview.Errors = c
			}
		}
		for _, e := range s.checksOf(domain.StageApp, "checklist_id", id) {
			t := AnalysisAppTry{ID: e.str("id"), Result: e.str("result"), Action: e.str("action"), Expected: e.str("expected"), Actual: e.str("actual"), Note: e.str("note"),
				Commands: s.knownCommands(e.strs("evidence")), Screen: s.screenOf(e.str("screenshot"))}
			x.App.Checks = append(x.App.Checks, t)
			switch {
			case t.Result == "fail":
				x.App.Result = "fail"
			case t.Result == "pass" && x.App.Result == ResultNotTried:
				x.App.Result = "pass"
			}
			count(e)
		}
		switch {
		case broken:
			x.Level = LevelBroken
		case works:
			x.Level = LevelWorks
		}
		out = append(out, x)
	}
	return out
}

// screenOf is the command that saved the screen of that name.
func (s *stagesRead) screenOf(name string) string {
	if name == "" {
		return ""
	}
	var found []string
	for id, at := range s.commands {
		if at.c.Screen != nil && at.c.Screen.Name == name {
			found = append(found, id)
		}
	}
	if len(found) == 0 {
		return ""
	}
	return slices.MaxFunc(found, commandOrder) // a name used again shows the later screen
}

// change is what the stages of a pull request's analysis were handed of its
// change; nil when no stage recorded one.
func (s *stagesRead) change() *stagedoc.Change {
	for _, id := range domain.TaskStages {
		if rec := s.records[string(id)]; rec != nil && rec.doc.Change != nil {
			return rec.doc.Change
		}
	}
	return nil
}

// promiseList are the promises the analysis is about, and how many a pull
// request's analysis left out.
func (s *stagesRead) promiseList() ([]AnalysisPromise, int) {
	out, left := []AnalysisPromise{}, 0
	var change *stagedoc.Change
	if rec := s.records[string(domain.StageDocuments)]; rec != nil {
		change = rec.doc.Change
	}
	for _, e := range s.records[string(domain.StageDocuments)].list("promises") {
		at, _ := placeOf(e.str("location"))
		x := AnalysisPromise{ID: e.str("id"), Kind: e.str("kind"), Text: e.str("text"), Location: at, Result: ResultNotTried, Locations: []AnalysisPlace{}, FindingIDs: s.linkedTo("promise_id", e.str("id"))}
		if l := s.checksOf(domain.StageConformance, "promise_id", x.ID); len(l) > 0 {
			c := l[0]
			x.Result, x.Locations, x.Searched, x.Note, x.Commands = c.str("result"), c.places("locations"), c.str("searched"), c.str("note"), s.knownCommands(c.strs("evidence"))
		} else if change != nil && !slices.Contains(change.Promises, x.ID) && len(x.FindingIDs) == 0 {
			left++
			continue
		}
		out = append(out, x)
	}
	return out, left
}

func (s *stagesRead) recipes() []AnalysisRecipe {
	out := []AnalysisRecipe{}
	for _, e := range s.records[string(domain.StageBuild)].list("recipes") {
		x := AnalysisRecipe{ComponentID: e.str("component_id"), Install: e.str("install"), Build: e.str("build"), Test: e.str("test"), Start: e.str("start"), ReadyCheck: e.str("ready_check"), Stop: e.str("stop"),
			Settings: e.strs("settings"), Services: e.strs("services"), Commands: []string{}}
		x.Commands = append(x.Commands, s.knownCommands(e.strs("evidence"))...)
		out = append(out, x)
	}
	return out
}

func (s *stagesRead) results(a *Analysis) AnalysisResults {
	tried := func(l []entry) int {
		return len(slices.DeleteFunc(slices.Clone(l), func(e entry) bool { return e.str("result") == ResultNotTried }))
	}
	look := func(stage domain.Stage, unit string, done, total int) AnalysisLookedAt {
		return AnalysisLookedAt{Stage: string(stage), Unit: unit, Done: done, Total: total}
	}
	rec := func(stage domain.Stage) *stageRecord { return s.records[string(stage)] }

	// The results the stage had to judge are counted whether it judged them or
	// not, so that nobody reads "none was read" as "there was none".
	judged, handed := map[string]bool{}, 0
	if static := rec(domain.StageStaticAnalysis); static == nil {
		handed = handedResults(s.r)
	} else {
		handed = len(static.doc.Findings)
		for _, e := range static.list("judgements") {
			for _, id := range e.strs("finding_ids") {
				if _, ok := static.doc.Findings[id]; ok {
					judged[id] = true
				}
			}
		}
	}
	tools := look(domain.StageStaticAnalysis, lookedToolResults, len(judged), handed)
	compared := len(rec(domain.StageStructure).list("comparisons"))
	comparisons := look(domain.StageStructure, "comparisons", compared, compared)
	var tests, errorsRead, securityRead, used, usable int
	for _, c := range a.Checklist {
		tests += count(c.Test.Result != ResultNotTried && c.Test.Result != "no_test")
		errorsRead += count(c.CodeReview.Errors.Result != ResultNotTried)
		securityRead += count(c.CodeReview.Security.Result != ResultNotTried)
		used += count(c.App.Result != ResultNotTried)
		// Risky code is read, not used.
		usable += count(c.Kind != "risky_code" || c.App.Result != ResultNotTried)
	}
	items := len(a.Checklist)
	test, app := look(domain.StageTest, "checklist", tests, items), look(domain.StageApp, "checklist", used, usable)
	together := rec(domain.StageLoad).list("concurrent_checks")
	concurrent := look(domain.StageLoad, "concurrent_checks", tried(together), len(together))
	targets := map[string]bool{}
	for _, e := range rec(domain.StageLoad).list("measurements") {
		targets[e.str("checklist_id")] = true
	}
	files := rec(domain.StageDocuments).list("files")
	read := len(slices.DeleteFunc(slices.Clone(files), func(e entry) bool { return e.str("result") != "read" }))
	promises := &AnalysisPromiseCounts{}
	for _, p := range a.Promises {
		switch p.Result {
		case "met":
			promises.Met++
		case "partial":
			promises.Partial++
		case "different":
			promises.Different++
		case "missing":
			promises.Missing++
		default:
			promises.NotTried++
		}
	}

	var out AnalysisResults
	out.Error = s.problemsOf(ItemError, tools, comparisons, test, look(domain.StageCodeReview, "checklist", errorsRead, items), app, concurrent)
	out.Vulnerability = s.problemsOf(ItemVulnerability, tools, comparisons, look(domain.StageCodeReview, "checklist", securityRead, items))
	out.DocGap = s.problemsOf(ItemDocGap, look(domain.StageDocuments, "documents", read, len(files)), look(domain.StageConformance, "promises", len(a.Promises)-promises.NotTried, len(a.Promises)))
	out.DocGap.Promises = promises
	out.Improvement = s.problemsOf(ItemImprovement, tools, comparisons, test, look(domain.StageLoad, "targets", len(targets), len(targets)))
	out.Implementation = AnalysisImplementation{Count: items, LookedAt: []AnalysisLookedAt{test, app}}
	for _, c := range a.Checklist {
		out.Implementation.Works += count(c.Level == LevelWorks)
		out.Implementation.Broken += count(c.Level == LevelBroken)
		out.Implementation.Unchecked += count(c.Level == LevelUnchecked)
	}
	out.NotDone = s.notDone(a)
	return out
}

func count(b bool) int {
	if b {
		return 1
	}
	return 0
}

// problemsOf places the problems of one result item (docs/REPORT.md#분석-결과).
func (s *stagesRead) problemsOf(item string, looked ...AnalysisLookedAt) AnalysisProblems {
	out := AnalysisProblems{FindingIDs: []string{}, WrongFindingIDs: []string{}, LookedAt: looked}
	var listed, outside []Finding
	for _, p := range s.problems {
		f := p.f
		switch {
		case f.Problem.ResultItem != item:
		case f.Problem.Verdict == VerdictWrong:
			out.WrongFindingIDs = append(out.WrongFindingIDs, f.ID)
		case f.Problem.Verdict == VerdictFixed:
			out.FixedFindingIDs = append(out.FixedFindingIDs, f.ID)
		case hiddenDisposition[f.Disposition]:
			out.HiddenFindingIDs = append(out.HiddenFindingIDs, f.ID)
		case p.outside:
			outside = append(outside, f)
		default:
			listed = append(listed, f)
		}
	}
	for _, l := range [][]Finding{listed, outside} {
		slices.SortStableFunc(l, func(a, b Finding) int {
			return cmp.Or(standingOf(a).Compare(standingOf(b)), cmp.Compare(a.ID, b.ID))
		})
	}
	for _, f := range outside {
		out.OutsideFindingIDs = append(out.OutsideFindingIDs, f.ID)
	}
	for _, f := range listed {
		out.FindingIDs = append(out.FindingIDs, f.ID)
		switch at := standingOf(f); {
		case at.Folded():
			out.Folded++
		case !at.Confirmed():
			out.Unconfirmed++
		}
	}
	out.Count = len(listed)
	return out
}

// standingOf is where the finding of a problem stands, by the rule the
// summary stage was given the problems to choose from with.
func standingOf(f Finding) guide.Standing {
	x := f.Problem
	return guide.Standing{Item: x.ResultItem, Severity: f.Severity, Occurs: x.Occurs, Verdict: x.Verdict, Promise: x.BrokenPromise != ""}
}

// improvement reports a problem that stands with the improvements: nothing
// is broken and nobody is harmed, so it is no item to check first.
func improvement(f Finding) bool { return f.Problem != nil && f.Problem.ResultItem == ItemImprovement }

func unconfirmedProblem(f Finding) bool {
	return f.Problem != nil && f.Problem.Verdict == VerdictUnconfirmed
}

// notDone lists what was not done, stage by stage: the stage itself, what
// kept the project from running, the checks nobody made.
func (s *stagesRead) notDone(a *Analysis) AnalysisNotDone {
	out := AnalysisNotDone{Parts: []AnalysisUndone{}, NotApplicable: []string{}}
	// The tests the test stage was left with are those its status counts.
	var suites []guide.Entry
	for _, e := range s.records[string(domain.StageTest)].list("suites") {
		suites = append(suites, guide.Entry(e))
	}
	left := map[string]bool{}
	for _, e := range guide.NotRun(suites) {
		left[e.Str("command_id")] = true
	}
	for _, st := range a.Stages {
		switch st.Status {
		case StageNotApplicable:
			out.NotApplicable = append(out.NotApplicable, st.ID)
		case StagePartial, StageNotDone:
			out.Parts = append(out.Parts, AnalysisUndone{Stage: st.ID, Kind: UndoneStage, Reason: st.Reason, Unblock: st.Unblock})
		}
		s.each(st.ID, func(list string, e entry) {
			switch result := e.str("result"); {
			case list == "blockers":
				out.Parts = append(out.Parts, AnalysisUndone{Stage: st.ID, Kind: UndoneBlocker, ID: e.str("id"), Title: e.str("title"), Reason: e.reason(), Unblock: e.str("unblock")})
			case result == ResultNotTried || result == "could_not_run" && left[e.str("command_id")]:
				x := AnalysisUndone{Stage: st.ID, Kind: UndoneCheck, ID: cmp.Or(e.str("id"), e.str("checklist_id"), e.str("promise_id")), Reason: e.note()}
				x.Title = cmp.Or(s.items[e.str("checklist_id")].str("name"), s.promises[e.str("promise_id")].str("text"), e.str("name"), e.str("stored"), x.ID)
				out.Parts = append(out.Parts, x)
			}
		})
	}
	out.Count = len(out.Parts)
	return out
}

// stageProblems are the findings of the stages' problems by ID.
func stageProblems(r Report) map[string]Finding {
	out := map[string]Finding{}
	for _, f := range r.Findings {
		if f.Problem != nil {
			out[f.ID] = f
		}
	}
	return out
}

// judged is where a tool result stands once the static analysis stage read
// it (docs/REPORT.md#기본-목록과-참고): code is where the grading put it.
//   - A result whose problem was confirmed is on the default list, one of a
//     rule on the noise list too: what the rule cannot tell, the recheck did.
//     One the stage only saw an improvement in stays where the grading put it:
//     nothing it says is broken.
//   - A result behind a problem the recheck found wrong or fixed is folded
//     with it.
//   - A result it judged not worth fixing is no problem.
//
// A result folded for a reason other than the noise list keeps that reason,
// and a secrets result is never folded by a model's word.
func (c gradeContext) judged(o Observation, code string) string {
	j := o.Judgement
	if j == nil || obsdoc.IsSecretTask(o.TaskKey) {
		return code
	}
	verdict, improves := "", false
	if x := c.problems[j.FindingID].Problem; x != nil {
		verdict, improves = x.Verdict, x.ResultItem == ItemImprovement && x.RecordedItem == ""
	}
	switch {
	case code != "" && code != RefNoisyRule:
		return code
	case (verdict == VerdictReproduced || verdict == VerdictByCode) && !improves:
		return ""
	case refutedVerdict(verdict):
		return problemReference(verdict)
	case j.Verdict == JudgedSkip:
		return RefNotAProblem
	}
	return code
}

// judgementSettles reports a tool result the static analysis stage answered
// for good: not worth fixing, or become a problem the analysis counts. A
// secrets result always waits for a person.
func judgementSettles(o Observation) bool {
	j := o.Judgement
	return j != nil && !obsdoc.IsSecretTask(o.TaskKey) && (j.Verdict == JudgedSkip || j.FindingID != "")
}

// settle takes the findings as the report shows them after a person's
// judgements were applied.
func (s *stagesRead) settle(findings []Finding) {
	by := make(map[string]Finding, len(findings))
	for _, f := range findings {
		by[f.ID] = f
	}
	for _, p := range s.problems {
		p.f = by[p.f.ID]
	}
}

// status is the run's model work as the AI review status of older readers:
// whole when every stage that applies is done.
func (a *Analysis) status() (string, *string) {
	done, open := 0, 0
	for _, s := range a.Stages {
		done += count(s.Status == StageDone || s.Status == StagePartial)
		open += count(s.Status == StagePartial || s.Status == StageNotDone)
	}
	reason := func(s string) *string { return &s }
	switch {
	case open == 0:
		return AIReviewPerformed, nil
	case done > 0:
		return AIReviewPartial, reason("required_review_incomplete")
	}
	return AIReviewNotPerformed, reason("review_results_not_accepted")
}
