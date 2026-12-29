// Package stagedoc defines the record of one analysis stage
// (application/vnd.codeye.analysis-stage+json, docs/EXECUTION.md
// #단계-기록): the stage's part of the analysis result as the platform
// settled it, with the commands, conversations and changed files behind it.
// The worker writes one for every stage.* task whatever its outcome, and the
// report builder reads it. The part itself keeps the shape of
// schemas/analysis-result.schema.json; a reader takes its lists as they are,
// so a record written with an earlier guide stays readable.
package stagedoc

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

const (
	MediaType     = "application/vnd.codeye.analysis-stage+json"
	SchemaVersion = "0.1"
	Kind          = "analysis_stage"
	// MaxBytes bounds a record.
	MaxBytes = 32 << 20

	// TaskPrefix starts the key of every stage's task: stage.<id>.
	TaskPrefix = "stage."
	// JudgmentTask records the decisions that directed QA. The recheck record
	// is their final projection, including only applicable updates from QA.
	JudgmentTask = domain.InitialJudgmentTask

	// MediaOutput is a command's saved output, MediaScreen a saved screen.
	MediaOutput = "text/plain"
	MediaScreen = "image/png"
)

// Why a command's file was not saved with the analysis.
const (
	NotSavedCount = "count_limit"
	NotSavedSize  = "size_limit"
	NotSavedRead  = "unreadable"
)

// Document is the record of one stage.
type Document struct {
	SchemaVersion string                   `json:"schema_version"`
	Kind          string                   `json:"kind"`
	RunID         string                   `json:"run_id"`
	AttemptID     string                   `json:"attempt_id"`
	Snapshot      string                   `json:"snapshot_manifest_digest"`
	TaskKey       string                   `json:"task_key"`
	Stage         string                   `json:"stage"`
	Title         string                   `json:"title"`
	Order         int                      `json:"order"`
	GuideSHA256   string                   `json:"guide_sha256"`
	Revision      *domain.AnalysisRevision `json:"analysis_revision,omitempty"`
	Requirements  []RequirementSource      `json:"requirement_sources,omitempty"`
	Project       Project                  `json:"project"`

	Preparation *Preparation `json:"preparation,omitempty"`
	// PreparationID is the build workspace handed to this role.
	PreparationID string `json:"preparation_id,omitempty"`

	// Result is the stage's part of the result form: status, reason,
	// unblock and its lists.
	Result json.RawMessage `json:"result"`
	// Why says who decided the status and by what rule (guide.Why*, or
	// Condition's). Condition is the reason code of a stage no conversation
	// was held for, "" otherwise.
	Why       string `json:"why"`
	Condition string `json:"condition,omitempty"`
	// Changes say where the status is not what the model proposed.
	Changes []string `json:"changes"`

	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`

	Reviews       []Review       `json:"independent_reviews,omitempty"`
	Conversations []Conversation `json:"conversations"`
	Commands      []Command      `json:"commands"`
	Connections   []Connection   `json:"connections"`
	// ChangedFiles are the project's own files the stage's commands changed
	// or removed; each was put back.
	ChangedFiles []string `json:"changed_files"`
	// Findings are the tool results the stage was handed, by the id it saw.
	Findings map[string]Finding `json:"findings"`
	// Symbols name the declaration around a place of the stage's problems,
	// by the place as the problem writes it. A place without a name is left
	// out.
	Symbols map[string]string `json:"symbols,omitempty"`
	// Saved is the project's kept list the stage started from, nil when
	// there was none or the stage keeps no list.
	Saved *Saved `json:"saved,omitempty"`
	// Earlier is what the last analysis of the project left. The environment
	// stage's record has it for all the stages, which go on from the same one;
	// nil when there was none to go on from.
	Earlier *Earlier `json:"earlier,omitempty"`
	// Change is the pull request's change the stage was handed, nil for a run
	// of no pull request.
	Change      *Change  `json:"change,omitempty"`
	Limitations []string `json:"limitations"`
}

// Saved names the kept list a stage started from: its revision and the ids
// of the items in the scope of the run.
type Saved struct {
	Revision int64    `json:"revision"`
	Items    []string `json:"items"`
}

// Earlier is what the last analysis left, as this one's stages received it.
type Earlier struct {
	checklist.Earlier
	// Problems stand for the ones of checklist.Earlier, whose places are those
	// of the source the last analysis read.
	Problems []Problem `json:"problems"`
	// Compared: it is known of every file whether it changed since that
	// analysis.
	Compared bool `json:"compared"`
}

// Whether the code a problem of an earlier analysis is about changed since it
// was last seen to be there: the files it and its verdict name, or one that
// imports them or is imported by them. It counts as changed too when that is
// not known.
const (
	ProblemSame    = "same"
	ProblemChanged = "changed"
	// ProblemGone: none of the files it names is in the source any more.
	ProblemGone = "gone"
)

// Problem is a problem of an earlier analysis with its places as this source
// has them.
type Problem struct {
	checklist.Problem
	// State stands for Changed too, which the record does not name.
	State string `json:"state"`
	// Gone are the places in files that are no longer there. Entry and Verdict
	// do not name them.
	Gone []string `json:"gone"`
}

// Again reports a problem the recheck has to argue again: its code changed, or
// there is no verdict on it or none that says how often it happens. One a
// person put aside is left as it is. A problem it does not have to argue
// again keeps its verdict, and so does one it did not come to: only the
// verdicts of this analysis's recheck stage say which it argued.
func (p Problem) Again() bool {
	entry, verdict := guide.Entry(p.Entry), guide.Entry(p.Verdict)
	settled := verdict.Str("verdict") == guide.VerdictReproduced || verdict.Str("verdict") == guide.VerdictByCode
	return !p.Hidden && (p.State != ProblemSame || !settled || verdict.Str("occurs") == "" && entry.Str("occurs") == "")
}

var (
	digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	workName      = regexp.MustCompile(`^[a-z0-9_-]+$`)
	commandID     = regexp.MustCompile(`^C[1-9][0-9]*$`)
	// carriedVerdicts are the verdicts a problem still stands with.
	carriedVerdicts = []string{guide.VerdictReproduced, guide.VerdictByCode, guide.VerdictUnconfirmed}
)

// Check refuses a problem a reader of the record could not show, or one that
// says two things of itself.
func (p Problem) Check() error {
	entry, verdict := guide.Entry(p.Entry), guide.Entry(p.Verdict)
	var basis map[string]any
	places := len(entry.Strs("locations")) + len(verdict.Strs("locations"))
	switch {
	case !domain.Stage(p.Stage).Valid():
		return errors.New("it is of no stage")
	case slices.ContainsFunc([]string{"id", "result_item", "severity", "title", "condition", "impact", "fix"}, func(f string) bool { return entry.Str(f) == "" }):
		return errors.New("it does not have its parts")
	case p.Verdict != nil && (!slices.Contains(carriedVerdicts, verdict.Str("verdict")) || verdict.Str("reason") == ""):
		return errors.New("its verdict is none a problem stands with")
	case entry["evidence"] != nil || verdict["evidence"] != nil:
		return errors.New("it names commands of another analysis as its evidence")
	case slices.ContainsFunc(p.Commands, func(id string) bool { return !commandID.MatchString(id) }):
		return errors.New("it names something that is no command")
	case p.EvidenceRunID == "" || p.FoundRunID == "" || p.FoundAt == "":
		return errors.New("it does not say which analysis found it")
	case p.Fingerprint == "" || json.Unmarshal(p.FingerprintBasis, &basis) != nil || basis == nil:
		return errors.New("it has no identity")
	case p.Changed || !slices.Contains([]string{ProblemSame, ProblemChanged, ProblemGone}, p.State) || p.State == ProblemSame && len(p.Gone) > 0 ||
		(p.State == ProblemGone) != (places == 0 && len(p.Gone) > 0):
		return errors.New("its state is not what its places say")
	}
	return nil
}

// Change is what the platform told a stage of the pull request's change, and
// what of the stage's records belongs to it.
type Change struct {
	// MergeBase and DiffSHA256 name the diff the node computed; both are ""
	// when it could not (Unavailable), and the files are then the ones the
	// host listed.
	MergeBase   string `json:"merge_base,omitempty"`
	DiffSHA256  string `json:"diff_sha256,omitempty"`
	Unavailable string `json:"unavailable,omitempty"`
	// Files, Added and Removed are the totals, Told the files that were named.
	Files       int      `json:"files"`
	Added       int      `json:"added"`
	Removed     int      `json:"removed"`
	Told        int      `json:"told"`
	Limitations []string `json:"limitations"`
	// BaseScan is the secrets scan of the merge base's text.
	BaseScan *record.BaseScanRef `json:"base_scan,omitempty"`
	// Near are the places of the stage's problems that belong to the change,
	// as the problems write them.
	Near []string `json:"near"`
	// Promises are the ids of the promises the change concerns: the documents
	// stage's record has them.
	Promises []string `json:"promises,omitempty"`
}

// Project is what the stages were told about the project.
type Project struct {
	Name     string   `json:"name"`
	Revision string   `json:"revision"`
	Scope    []string `json:"scope"`
}

// Review preserves a reader's observation, including a dissent or an
// incomplete inspection. Only the final decision may set the verdict.
type Review struct {
	Subject   string   `json:"subject"`
	Role      string   `json:"role"`
	Result    string   `json:"result"`
	Note      string   `json:"note"`
	Problems  []string `json:"problem_ids,omitempty"`
	Files     []string `json:"files,omitempty"`
	Locations []string `json:"locations,omitempty"`
}

// RequirementSource connects an accepted claim to the exact passage
// inspected by one reader without copying source text into the report.
type RequirementSource struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	Location    string `json:"location"`
	QuoteSHA256 string `json:"quote_sha256"`
}

// Conversation is one session with the model.
type Conversation struct {
	Equivalence *Equivalence      `json:"equivalence,omitempty"`
	Editorial   *Editorial        `json:"editorial,omitempty"`
	TrialStages map[string]string `json:"trial_stages,omitempty"`
	NeedsTrial  []string          `json:"needs_trial,omitempty"`
	Trials      []Trial           `json:"trials,omitempty"`
	Causes      []Cause           `json:"causes,omitempty"`
	Role        string            `json:"role,omitempty"`
	WorkKey     string            `json:"work_key,omitempty"`
	Number      int               `json:"number"`
	// Share are the ids it was responsible for; empty for a stage of one
	// conversation.
	Share     []string  `json:"share"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Messages  int       `json:"messages"`
	Steps     int       `json:"steps"`
	// Programs belongs to this conversation's space. Earlier records and
	// stages without a command space have no measurement.
	Programs *space.ProgramCheck `json:"programs,omitempty"`
	// Tools counts the calls of each tool.
	Tools map[string]Calls `json:"tools"`
	// Records is how many entries it left.
	Records int `json:"records"`
	// Finish is how it said the stage ended, nil when it did not.
	Finish *Finish `json:"finish"`
	// Ended is why it ended without saying so (a reason code), "" when it
	// did. Discarded: what it recorded was taken back (A197).
	Ended     string `json:"ended,omitempty"`
	Discarded bool   `json:"discarded,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	Usage     *Usage `json:"usage"`
}

type Calls struct {
	Count   int `json:"count"`
	Refused int `json:"refused"`
}

type Finish struct {
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Unblock string `json:"unblock,omitempty"`
}

// Usage is the tokens a conversation spent as the provider reported them.
// Input leaves out the input tokens read from or written to the provider's
// prompt cache, which CacheRead and CacheWrite count.
type Usage struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
}

// Command is one numbered command.
type Command struct {
	ID           string     `json:"id"`
	Conversation int        `json:"conversation"`
	Kind         string     `json:"kind"`
	Purpose      string     `json:"purpose"`
	Command      string     `json:"command"`
	State        string     `json:"state"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at"`
	ExitCode     *int       `json:"exit_code"`
	Signal       string     `json:"signal,omitempty"`
	ReadyURL     string     `json:"ready_url,omitempty"`
	Ready        bool       `json:"ready,omitempty"`
	// Output is the command's output as it was saved, nil when it printed
	// nothing.
	Output *Output `json:"output"`
	// Screen is the picture it saved.
	Screen *Screen `json:"screen"`
}

// Output is a saved output: the artifact with this content hash.
type Output struct {
	SHA256 string `json:"sha256,omitempty"`
	// Bytes is what the command printed, SavedBytes the artifact's size.
	Bytes      int64 `json:"bytes"`
	SavedBytes int64 `json:"saved_bytes"`
	// Cut: the middle or the end was left out.
	Cut bool `json:"cut,omitempty"`
	// NotSaved is why there is no artifact.
	NotSaved string `json:"not_saved,omitempty"`
}

// Screen is a saved picture of the app.
type Screen struct {
	Name     string `json:"name"`
	SHA256   string `json:"sha256,omitempty"`
	Bytes    int64  `json:"bytes"`
	NotSaved string `json:"not_saved,omitempty"`
}

// Connection is an address the package gateway was asked for.
type Connection struct {
	Host   string `json:"host"`
	Port   string `json:"port"`
	Opened bool   `json:"opened"`
	// Reason is why it was not opened.
	Reason   string `json:"reason,omitempty"`
	Requests int    `json:"requests"`
	// SentBytes left the space for the address and ReceivedBytes came from
	// it. A record written before they were counted has neither.
	SentBytes     int64 `json:"sent_bytes"`
	ReceivedBytes int64 `json:"received_bytes"`
}

// Finding is the tool result behind an id a stage saw.
type Finding struct {
	TaskKey       string `json:"task_key"`
	ObservationID string `json:"observation_id"`
}

// Encode writes d with every list present.
func Encode(d Document) ([]byte, error) {
	d.SchemaVersion, d.Kind = SchemaVersion, Kind
	list(&d.Changes)
	list(&d.ChangedFiles)
	list(&d.Limitations)
	list(&d.Project.Scope)
	list(&d.Conversations)
	list(&d.Commands)
	list(&d.Connections)
	if d.Findings == nil {
		d.Findings = map[string]Finding{}
	}
	if d.Saved != nil {
		s := *d.Saved
		list(&s.Items)
		d.Saved = &s
	}
	if d.Earlier != nil {
		e := *d.Earlier
		list(&e.Blockers)
		list(&e.NotTried)
		list(&e.Problems)
		e.Problems = slices.Clone(e.Problems)
		for i := range e.Problems {
			list(&e.Problems[i].Commands)
			list(&e.Problems[i].Gone)
		}
		d.Earlier = &e
	}
	if d.Change != nil {
		c := *d.Change
		list(&c.Limitations)
		list(&c.Near)
		d.Change = &c
	}
	for i := range d.Conversations {
		list(&d.Conversations[i].Share)
		if d.Conversations[i].Tools == nil {
			d.Conversations[i].Tools = map[string]Calls{}
		}
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(d)
	if err == nil && len(b) > MaxBytes {
		return nil, errors.New("the stage record is too large")
	}
	return b, err
}

func list[T any](l *[]T) {
	if *l == nil {
		*l = []T{}
	}
}

// Expect is what a reader knows of the record it reads.
type Expect struct{ RunID, AttemptID, Snapshot, TaskKey string }

// Decode reads a record strictly and checks what it claims against want.
func Decode(b []byte, want Expect) (Document, error) {
	var d Document
	if len(b) > MaxBytes {
		return d, errors.New("the stage record is too large")
	}
	if err := domain.DecodeStrict(b, &d); err != nil {
		return d, err
	}
	switch {
	case d.SchemaVersion != SchemaVersion || d.Kind != Kind:
		return d, errors.New("not a stage record of this version")
	case d.RunID != want.RunID || d.AttemptID != want.AttemptID || d.Snapshot != want.Snapshot || d.TaskKey != want.TaskKey:
		return d, errors.New("the stage record belongs to another task")
	}
	return d, d.check()
}

func (d Document) check() error {
	initial := d.TaskKey == JudgmentTask && d.Stage == "recheck" && d.Revision != nil
	if d.Stage == "" || d.Stage == "judgment" || d.TaskKey != TaskPrefix+d.Stage && !initial {
		return errors.New("the stage and its task key differ")
	}
	if d.Revision != nil && (*d.Revision != domain.NewAnalysisRevision(d.GuideSHA256) || !digestPattern.MatchString(d.GuideSHA256)) {
		return errors.New("inconsistent analysis revision")
	}
	part, err := ReadPart(d.Result)
	if err != nil {
		return err
	}
	roles := map[string]bool{}
	work := map[string]bool{}
	for i, c := range d.Conversations {
		if d.Revision != nil {
			key, ok := strings.CutPrefix(c.WorkKey, d.Stage+"."+c.Role+".")
			if !workName.MatchString(c.Role) || !ok || key == "" || work[c.WorkKey] {
				return errors.New("invalid role assignment")
			}
			work[c.WorkKey], roles[c.Role] = true, true
		} else if c.Role != "" || c.WorkKey != "" {
			return errors.New("unversioned assignment")
		}
		if c.Equivalence != nil && (d.Stage != "recheck" || d.Revision == nil || c.Role != ByEffect && c.Role != ByRemedy || c.Finish == nil || c.Finish.Status != guide.StatusDone || c.Discarded || !c.Equivalence.Valid(c.Share)) {
			return errors.New("invalid cross-batch comparison")
		}
		for id, stage := range c.TrialStages {
			if !slices.Contains(c.NeedsTrial, id) || !slices.Contains([]string{"test", "app", "load"}, stage) {
				return errors.New("invalid trial assignment")
			}
		}
		for _, id := range c.NeedsTrial {
			if d.TaskKey != JudgmentTask || c.Role != "verdict" || !slices.Contains(c.Share, id) {
				return errors.New("unassigned trial request")
			}
		}
		for _, cause := range c.Causes {
			if d.Revision == nil || d.Stage != "recheck" || c.Role != "verdict" || !slices.Contains(c.Share, cause.ProblemID) || !digestPattern.MatchString(cause.Signature) || !cause.Within([]string{cause.Location}) {
				return errors.New("unbound judgment evidence")
			}
		}
		if c.Programs != nil && !c.Programs.Valid() {
			return errors.New("invalid space programs")
		}
		if c.Number != i+1 {
			return errors.New("the conversations are not numbered in order")
		}
	}
	if err := d.checkEditorial(); err != nil {
		return err
	}
	if err := d.checkTrials(); err != nil {
		return err
	}
	if len(d.Reviews) > 0 {
		if d.Revision == nil || d.Stage != "code_review" && d.Stage != "conformance" {
			return errors.New("unexpected peer review")
		}
		field := "checklist_id"
		results := []string{"problem", "clear", "not_tried"}
		if d.Stage == "conformance" {
			field = "promise_id"
			results = []string{"met", "different", "partial", "missing", "not_tried"}
		}
		known := map[string]bool{}
		for _, e := range part.Lists["checks"] {
			known[guide.Entry(e).Str(field)] = true
		}
		seen := map[[2]string]bool{}
		for _, review := range d.Reviews {
			key := [2]string{review.Role, review.Subject}
			if !known[review.Subject] || !roles[review.Role] || seen[key] || !slices.Contains(results, review.Result) || strings.TrimSpace(review.Note) == "" {
				return errors.New("unbound peer observation")
			}
			seen[key] = true
		}
	}
	if len(d.Requirements) > 0 {
		known := map[string]bool{}
		for _, entry := range part.Lists["promises"] {
			known[guide.Entry(entry).Str("id")] = true
		}
		for _, src := range d.Requirements {
			at, ok := guide.ParsePlace(src.Location)
			if d.Stage != "documents" || !roles[src.Role] || !known[src.ID] || !digestPattern.MatchString(src.QuoteSHA256) || !ok || at.Start < 1 || at.End < at.Start {
				return errors.New("invalid requirement reference")
			}
		}
	}
	if d.Earlier != nil {
		if domain.Stage(d.Stage) != domain.StageEnvironment || d.Earlier.RunID == "" {
			return errors.New("the last analysis is not where the environment stage leaves it")
		}
		seen := map[any]bool{}
		for _, p := range d.Earlier.Problems {
			err := p.Check()
			if err == nil && seen[p.Entry["id"]] {
				err = errors.New("it is there twice")
			}
			if err != nil {
				return fmt.Errorf("problem %v of an earlier analysis: %w", p.Entry["id"], err)
			}
			seen[p.Entry["id"]] = true
		}
	}
	if c := d.Change; c != nil && ((c.MergeBase == "") != (c.DiffSHA256 == "") || (c.MergeBase == "") == (c.Unavailable == "") || c.Told > c.Files || c.Told < 0 ||
		c.BaseScan != nil && (c.MergeBase == "" || !c.BaseScan.Valid())) {
		return errors.New("the change of the pull request is not whole")
	}
	seen := map[string]bool{}
	for _, c := range d.Commands {
		if !strings.HasPrefix(c.ID, "C") || seen[c.ID] || c.Conversation < 1 || c.Conversation > len(d.Conversations) {
			return fmt.Errorf("command %q is not one of this stage", c.ID)
		}
		seen[c.ID] = true
	}
	if d.PreparationID != "" && (d.Revision == nil || !digestPattern.MatchString(d.PreparationID)) {
		return errors.New("invalid build link")
	}
	return d.checkPreparation()
}

// DocumentPath reports a file a problem's place is read in as prose, not as
// code: the report and the excerpts of its code show the two apart.
func DocumentPath(p string) bool {
	return slices.Contains([]string{".md", ".markdown", ".mdx", ".rst", ".adoc", ".asciidoc", ".txt"}, strings.ToLower(path.Ext(p)))
}

// Part is a stage's part of the result as a reader takes it.
type Part struct {
	Status  string
	Reason  string
	Unblock string
	// Lists are its lists, and Names their order in the record.
	Lists map[string][]map[string]any
	Names []string
}

var statuses = []string{"done", "partial", "not_done", "not_applicable"}

// ReadPart reads a stage's part without a form: status, reason and unblock
// are text, everything else is a list of objects.
func ReadPart(raw json.RawMessage) (Part, error) {
	p := Part{Lists: map[string][]map[string]any{}}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return p, errors.New("the stage's part is not an object")
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return p, err
		}
		name, _ := t.(string)
		text := map[string]*string{"status": &p.Status, "reason": &p.Reason, "unblock": &p.Unblock}[name]
		if text != nil {
			if err := dec.Decode(text); err != nil {
				return p, err
			}
			continue
		}
		var l []map[string]any
		if err := dec.Decode(&l); err != nil {
			return p, fmt.Errorf("%s: %w", name, err)
		}
		if _, twice := p.Lists[name]; twice || slices.ContainsFunc(l, func(e map[string]any) bool { return e == nil }) {
			return p, fmt.Errorf("%s is not a list of entries", name)
		}
		p.Lists[name] = l
		p.Names = append(p.Names, name)
	}
	if !slices.Contains(statuses, p.Status) {
		return p, fmt.Errorf("unknown status %q", p.Status)
	}
	return p, nil
}
