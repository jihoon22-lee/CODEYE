package stages

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// storePy is a file with two methods and a function, one declaration to a
// known range of lines.
const storePy = `class Store:
    def take(self, n):
        left = self.count
        left -= n
        self.count = left
        return left

    def put(self, n):
` + "        # pads the method\n        # pads the method\n        # pads the method\n        # pads the method\n        # pads the method\n" +
	`        self.count += n
        return self.count


def audit(rows):
` + "    # pads the function\n    # pads the function\n    # pads the function\n    # pads the function\n    # pads the function\n" +
	"    # pads the function\n    # pads the function\n    # pads the function\n    # pads the function\n    # pads the function\n" +
	`    return len(rows)
`

func changed(path, status string, hunks ...source.Hunk) source.ChangedFile {
	f := source.ChangedFile{Path: path, Status: status, HunksKnown: true, Hunks: hunks}
	for _, h := range hunks {
		f.Added, f.Removed = f.Added+h.NewLines, f.Removed+h.OldLines
	}
	return f
}

// changeRig is an attempt of a pull request that changes files, on a project
// with a store.
func changeRig(t *testing.T, turn func(c *chat) opencode.Reply, files ...source.ChangedFile) *rig {
	t.Helper()
	r := newRig(t, testBase(), Limits{}, turn)
	r.project(map[string]string{"app/main.py": "from app.store import Store\n" + strings.Repeat("line\n", 40), "app/store.py": storePy, "app/mail.py": strings.Repeat("line\n", 20),
		"tests/test_main.py": strings.Repeat("line\n", 10), "README.md": "# shop\n\n주문을 받는다.\n`app/store.py`가 재고를 지킨다.\n메일을 보낸다.\n"})
	c := &source.ChangeContext{SchemaVersion: source.ChangeContextVersion, BaseSHA: strings.Repeat("b", 40), HeadSHA: strings.Repeat("a", 40), MergeBase: strings.Repeat("c", 40),
		Files: files, FilesTotal: len(files), Limitations: []string{source.ChangeRemovedNotKept}}
	for _, f := range files {
		c.Added, c.Removed = c.Added+f.Added, c.Removed+f.Removed
	}
	if err := c.Seal(); err != nil {
		t.Fatal(err)
	}
	r.job.Snapshot.Change = c
	r.job.PullRequest = &domain.PullRequestJob{Number: 7, BaseSHA: c.BaseSHA, HeadSHA: c.HeadSHA, Changed: []string{"app/store.py"}, ChangeContext: true, RemovedScan: true}
	r.model.lenient = true
	return r
}

var storeChange = changed("app/store.py", source.ChangeModified, source.Hunk{OldStart: 4, OldLines: 1, NewStart: 4, NewLines: 1})

func (r *rig) handed(stage string) string {
	r.t.Helper()
	l := r.model.of(stage)
	if len(l) == 0 {
		r.t.Fatalf("no conversation of %s", stage)
	}
	return l[0].texts[0]
}

// TC-1760: every stage of a pull request is handed the changed files, gone
// ones too, with the lines that changed, and what of the project it looks at.
// Its record names the diff. A run of no pull request is told nothing of it.
func TestStagesAreHandedTheChange(t *testing.T) {
	r := changeRig(t, analyse, changed("README.md", source.ChangeModified, source.Hunk{OldStart: 1, NewStart: 2, NewLines: 1}), changed("app/export.py", source.ChangeDeleted, source.Hunk{OldStart: 1, OldLines: 9}),
		changed("app/store.py", source.ChangeModified, source.Hunk{OldStart: 4, OldLines: 1, NewStart: 4, NewLines: 1}, source.Hunk{OldStart: 9, OldLines: 3, NewStart: 8}, source.Hunk{OldStart: 20, NewStart: 14, NewLines: 2}))
	r.all()
	seen := map[string]bool{}
	for _, c := range r.model.chats {
		seen[c.stage] = true
		text := c.texts[0]
		for _, want := range []string{"pull request #7의 변경을 보는 분석이다", "바뀐 파일 3개", `{"path":"app/export.py","status":"deleted"}`, `{"lines":["4","14-15"],"path":"app/store.py","removed_at":[8],"status":"modified"}`} {
			if !strings.Contains(text, want) {
				t.Errorf("%s is not told %q", c.stage, want)
			}
		}
		for _, rule := range changeRules[domain.Stage(c.stage)] {
			if !strings.Contains(text, rule) {
				t.Errorf("%s is not told %q", c.stage, rule)
			}
		}
	}
	for _, s := range r.h.cfg.Guide.Stages {
		if len(changeRules[domain.Stage(s.ID)]) == 0 || !seen[s.ID] {
			t.Errorf("%s: %d rules, held %v", s.ID, len(changeRules[domain.Stage(s.ID)]), seen[s.ID])
		}
		x := r.docs[s.ID].Change
		if x == nil || x.MergeBase != strings.Repeat("c", 40) || x.DiffSHA256 != r.job.Snapshot.Change.Digest || x.Files != 3 || x.Told != 3 || x.Added != 4 || x.Removed != 13 || len(x.Limitations) != 0 {
			t.Errorf("%s records %+v", s.ID, x)
		}
	}

	plain := newRig(t, testBase(), Limits{}, analyse)
	plain.model.lenient = true
	plain.all()
	for _, c := range plain.model.chats {
		if strings.Contains(c.texts[0], "pull request") {
			t.Errorf("%s of a plain run is told of a pull request", c.stage)
		}
	}
	if plain.docs["documents"].Change != nil {
		t.Error("a plain run records a change")
	}
}

// TC-1853: a stage is told neither of a document nor of a changed file the
// repository's settings exclude, and its record still names the whole diff.
func TestExcludedFilesAreNotHandedToTheStages(t *testing.T) {
	set := reposettings.Settings{Exclude: []string{"app/legacy/", "docs/old/**"}}
	r := changeRig(t, analyse, storeChange, changed("app/legacy/store.py", source.ChangeAdded, source.Hunk{NewStart: 1, NewLines: 5}), changed("docs/old/plan.md", source.ChangeDeleted, source.Hunk{OldStart: 1, OldLines: 2}))
	r.job.RepositorySettings = reposettings.Build(set, r.job.Scope)
	r.all()
	text := r.handed("documents")
	if !strings.Contains(text, "바뀐 파일 1개") || !strings.Contains(text, "app/store.py") || strings.Contains(text, "legacy") || strings.Contains(text, "docs/old") {
		t.Error("the stage is told of another set of files")
	}
	if x := r.docs["documents"].Change; x.Files != 3 || x.Told != 1 {
		t.Errorf("%+v", x)
	}
	// What is found in an excluded file is still of this pull request.
	if c := newChange(r.job, newPlaces(r.job.Snapshot)); !c.nearText("app/legacy/store.py:2") || !c.touches("app/legacy/store.py") {
		t.Error("an excluded file is no part of the change")
	}
	// Without a diff the same files leave the list GitHub gave.
	r.job.Snapshot.Change, r.job.PullRequest.Changed = nil, []string{"app/store.py", "app/legacy/store.py"}
	var f facts
	c := newChange(r.job, newPlaces(r.job.Snapshot))
	c.tell("documents", &f, nil)
	if text := f.text(); !strings.Contains(text, "바뀐 파일 1개") || strings.Contains(text, "legacy") {
		t.Errorf("without a diff: %s", text)
	}
	if x := c.record("documents", nil); x.Files != 2 || x.Told != 1 {
		t.Errorf("without a diff: %+v", x)
	}
	r.job.PullRequest.Changed = []string{"app/legacy/store.py"}
	f = facts{}
	newChange(r.job, newPlaces(r.job.Snapshot)).tell("documents", &f, nil)
	if text := f.text(); !strings.Contains(text, "바뀐 파일 0개") || !strings.Contains(text, textNoFileInScope) || strings.Contains(text, "legacy") {
		t.Errorf("only excluded files: %s", text)
	}

	w := &toolWork{job: analysis.Job{Snapshot: r.job.Snapshot, RepositorySettings: r.job.RepositorySettings}, results: map[string]analysis.TaskResult{}}
	putTask(t, w, "docs.discover", domain.StageDocuments, domain.TaskSucceeded, "", envdoc.MediaType, envdoc.Document{Documents: &envdoc.Documents{Items: []envdoc.Doc{
		{Path: "README.md", Class: "readme", LineCount: ptr(5)}, {Path: "docs/old/plan.md", Class: "design", LineCount: ptr(9)}}}})
	if got := w.of("documents").text(); !strings.Contains(got, "찾은 문서 1개") || strings.Contains(got, "docs/old") {
		t.Errorf("documents: %s", got)
	}
}

// TC-1853: a renamed file leaves the list when both its names are excluded.
// One that moved into an excluded folder is told as gone from where it was.
func TestRenamesAcrossTheExcludedFolders(t *testing.T) {
	for name, x := range map[string]struct {
		status, from, to string
		want             string
	}{
		"moved out of the scope": {source.ChangeRenamed, "app/cart.py", "gen/cart.py", `{"path":"app/cart.py","status":"deleted"}`},
		"moved into the scope":   {source.ChangeRenamed, "gen/cart.py", "app/cart.py", `{"path":"app/cart.py","previous_path":"gen/cart.py","status":"renamed"}`},
		"inside the folder":      {source.ChangeRenamed, "gen/cart.py", "gen/basket.py", ""},
		"copied into the folder": {source.ChangeCopied, "app/cart.py", "gen/cart.py", ""},
	} {
		t.Run(name, func(t *testing.T) {
			moved := changed(x.to, x.status)
			moved.PreviousPath = x.from
			r := changeRig(t, analyse, storeChange, moved)
			r.job.RepositorySettings = reposettings.Build(reposettings.Settings{Exclude: []string{"gen/"}}, r.job.Scope)
			var f facts
			c := newChange(r.job, newPlaces(r.job.Snapshot))
			c.tell("code_review", &f, nil)
			text, told := f.text(), 2
			if x.want == "" {
				told = 1
			}
			if !strings.Contains(text, fmt.Sprintf("바뀐 파일 %d개", told)) || !strings.Contains(text, x.want) || x.want == "" && strings.Contains(text, "cart.py") {
				t.Errorf("%s", text)
			}
			if d := c.record("code_review", nil); d.Files != 2 || d.Told != told {
				t.Errorf("%+v", d)
			}
		})
	}
}

// TC-1760: without a diff the files GitHub listed count as changed whole, and
// the record says why there is no diff.
func TestChangeWithoutADiff(t *testing.T) {
	r := changeRig(t, analyse)
	r.job.Snapshot.Change = &source.ChangeContext{Unavailable: source.ChangeMergeBaseNotFound}
	r.all()
	if x := r.docs["code_review"].Change; x.Unavailable != source.ChangeMergeBaseNotFound || x.MergeBase != "" || x.Files != 1 {
		t.Errorf("%+v", x)
	}
	if text := r.handed("documents"); !strings.Contains(text, `{"path":"app/store.py","status":"modified","whole_file":true}`) {
		t.Errorf("not told that the whole file counts: %s", text)
	}
	c := r.h.attempt(r.job).change
	if !c.near(guide.Place{Path: "app/store.py", Start: 28, End: 28}) || c.near(guide.Place{Path: "app/main.py", Start: 4, End: 4}) {
		t.Error("the whole file is the change, and no other")
	}
	r.job.Snapshot.Change = nil
	if c := newChange(r.job, newPlaces(r.job.Snapshot)); c.unavailable != source.ChangeNotRecorded || !c.touches("app/store.py") {
		t.Errorf("%+v", c)
	}
}

// TC-1761: the checklist of a pull request is the saved items in a changed
// file or in one that uses it, chosen without a conversation, and the later
// stages look at those only. What the pull request adds without an item is
// said.
func TestChecklistOfAPullRequestIsChosenFromTheSavedList(t *testing.T) {
	saved := savedList(func(s *checklist.Saved) {
		s.Compared, s.Changes = true, []checklist.FileChange{{Path: "app/store.py", Kind: checklist.FileChanged}}
		s.Items = []checklist.Item{savedItem("take", "app/store.py:2-6"), savedItem("order", "app/main.py:4"), savedItem("mail", "app/mail.py:2"), savedItem("bill", "app/bill.py:3"), savedItem("late", "app/store.py:300")}
		s.Items[4].Missing = "코드가 없다"
	})
	files := map[string]string{"app/main.py": "from app.store import Store\nline\nline\nline\n", "app/store.py": storePy, "app/mail.py": "line\nline\n", "app/billing.py": "line\nline\n", "README.md": "# shop\n"}
	run := func(more ...source.ChangedFile) *rig {
		r := changeRig(t, analyse, append(more, storeChange)...)
		r.project(files)
		r.job.Checklist = saved
		r.all()
		return r
	}
	renamed := changed("app/billing.py", source.ChangeRenamed)
	renamed.PreviousPath = "app/bill.py"
	r := run(renamed)
	d, p := r.docs["checklist"], r.parts["checklist"]
	if len(r.model.of("checklist")) != 0 || d.Condition != ReasonListForChange || p.Status != guide.StatusDone || len(r.result["checklist"].Limitations) != 0 {
		t.Fatalf("%q %+v %+v", d.Condition, p, r.result["checklist"])
	}
	if got := entryIDs(p.Lists["items"]); !slices.Equal(got, []string{"take", "order", "bill"}) || !slices.Equal(d.Saved.Items, got) || d.Saved.Revision != 3 {
		t.Errorf("chose %v, recorded %+v", got, d.Saved)
	}
	if p.Lists["items"][2]["location"] != "app/billing.py:2" {
		t.Errorf("an item of a renamed file stands at %v", p.Lists["items"][2]["location"])
	}
	for _, stage := range []string{"test", "code_review", "app"} {
		if got := r.model.of(stage); len(got) != 1 || !slices.Equal(got[0].share(), []string{"take", "order", "bill"}) {
			t.Errorf("%s looks at %v", stage, got[0].share())
		}
	}
	if text := r.handed("app"); strings.Contains(text, `"id":"mail"`) || !strings.Contains(text, `"id":"take"`) {
		t.Error("the app stage is handed items the change does not concern")
	}

	files["app/refund.py"] = "line\n"
	if r := run(changed("app/refund.py", source.ChangeAdded, source.Hunk{NewStart: 1, NewLines: 1})); !slices.Contains(r.result["checklist"].Limitations, LimNewFilesUnlisted) {
		t.Errorf("an added file no item stands in is not told: %+v", r.result["checklist"].Limitations)
	}
}

// TC-1761: with no saved item about the change, or none at all, the model
// makes a list of at most twenty items. An item a person took out stays out.
func TestChecklistOfAPullRequestWithoutSavedItems(t *testing.T) {
	var refused []string
	turn := func(c *chat) opencode.Reply {
		if c.stage != "checklist" {
			return analyse(c)
		}
		for i := range 21 {
			id := fmt.Sprintf("new-%d", i)
			if i == 0 {
				id = "gone"
			}
			if text, no := c.try("record", object{"list": "items", "entry": object{"id": id, "kind": "feature", "name": "재고", "how_to_check": "뺀다", "location": "app/store.py:4"}}); no {
				refused = append(refused, text)
			}
		}
		return c.finish("done", "", "")
	}
	r := changeRig(t, turn, storeChange)
	r.all()
	if got := len(r.parts["checklist"].Lists["items"]); got != 20 || len(refused) != 1 || !strings.Contains(refused[0], "20개까지") {
		t.Errorf("%d items, refused %v", got, refused)
	}
	if d := r.docs["checklist"]; d.Saved != nil || r.parts["checklist"].Status != guide.StatusDone {
		t.Errorf("%+v %s", d.Saved, r.parts["checklist"].Status)
	}

	refused = nil
	r = changeRig(t, turn, storeChange)
	r.job.Checklist = savedList(func(s *checklist.Saved) {
		s.Items = []checklist.Item{savedItem("mail", "app/mail.py:2")}
		s.Removed = []checklist.Removed{{ID: "gone", Name: "없앤 기능", Reason: "쓰지 않는다", RemovedBy: checklist.ByUser}}
	})
	r.all()
	text := r.handed("checklist")
	if !strings.Contains(text, textNoSavedItem) || !strings.Contains(text, "gone: 없앤 기능") || strings.Contains(text, "저장된 점검 목록 0개") {
		t.Error("the stage is not told why it makes a list")
	}
	if got := entryIDs(r.parts["checklist"].Lists["items"]); len(got) != 20 || slices.Contains(got, "mail") || slices.Contains(got, "gone") || len(refused) != 1 || !strings.Contains(refused[0], "뺀 항목") {
		t.Errorf("%v, refused %v", got, refused)
	}
	if d := r.docs["checklist"]; d.Saved == nil || len(d.Saved.Items) != 0 {
		t.Errorf("%+v", d.Saved)
	}
}

// TC-1762: the conformance stage of a pull request goes through the promises
// that name a changed file and those whose lines changed; the rest are no
// open work of it. The documents stage reads every promise and records which
// those are.
func TestPromisesOfAPullRequest(t *testing.T) {
	turn := func(c *chat) opencode.Reply {
		if c.stage == "documents" {
			c.record("files", object{"path": "README.md", "result": "read", "note": "소개"})
			for i, text := range []string{"주문을 받는다", "재고를 지킨다", "메일을 보낸다"} {
				c.record("promises", object{"id": fmt.Sprintf("promise-%d", i+1), "kind": "feature", "text": text, "location": fmt.Sprintf("README.md:%d", i+3)})
			}
			return c.finish("done", "", "")
		}
		return analyse(c)
	}
	r := changeRig(t, turn, changed("README.md", source.ChangeModified, source.Hunk{OldStart: 3, OldLines: 1, NewStart: 3, NewLines: 1}), storeChange)
	r.all()
	if got := r.docs["documents"].Change.Promises; !slices.Equal(got, []string{"promise-1", "promise-2"}) || len(r.parts["documents"].Lists["promises"]) != 3 {
		t.Errorf("recorded %v of %d", got, len(r.parts["documents"].Lists["promises"]))
	}
	if l := r.model.of("conformance"); len(l) != 1 || !slices.Equal(l[0].share(), []string{"promise-1", "promise-2"}) {
		t.Errorf("compared %v", l[0].share())
	}
	if p := r.parts["conformance"]; p.Status != guide.StatusDone || r.docs["conformance"].Change.Promises != nil {
		t.Errorf("%s: %s", p.Status, p.Reason)
	}

	r = changeRig(t, turn, changed("app/mail.py", source.ChangeModified, source.Hunk{OldStart: 2, OldLines: 1, NewStart: 2, NewLines: 1}))
	r.all()
	if p := r.parts["conformance"]; p.Status != guide.StatusNotApplicable || p.Reason != textNothingPromises || len(r.model.of("conformance")) != 0 {
		t.Errorf("%s: %s", p.Status, p.Reason)
	}
}

// TC-1762: which words of a promise name a changed file.
func TestPromiseThatNamesAFile(t *testing.T) {
	for _, c := range []struct {
		word, file string
		want       bool
	}{
		{"app/store.py", "app/store.py", true}, {"store.py", "app/store.py", true}, {"./app/store.py", "app/store.py", true}, {"app/store.py.", "app/store.py", true},
		{"examples/", "examples/config.yaml", true}, {"internal/order", "internal/order/store.go", true}, {"app.store", "app/store.py", true},
		{"tore.py", "app/store.py", false}, {"store", "app/store.py", false}, {"app", "app/store.py", false}, {"3.12", "app/store.py", false}, {"internal/ord", "internal/order/store.go", false},
		{"README.md", "notes/README.md", true}, {"config.yaml", "examples/config.yaml.bak", false}, {".", "app/store.py", false}, {"..", "app/store.py", false},
	} {
		if got := namesFile(c.word, c.file); got != c.want {
			t.Errorf("%q names %q: %v", c.word, c.file, got)
		}
	}
}

// TC-1763: a pull request that changes nothing a stage looks at leaves the
// stage not applicable with the reason, before anything that would keep it
// from running is asked.
func TestPullRequestThatConcernsNoItem(t *testing.T) {
	r := changeRig(t, func(c *chat) opencode.Reply {
		if c.stage == "checklist" || c.stage == "structure" {
			return c.finish("not_applicable", "바뀐 코드가 없다", "")
		}
		return analyse(c)
	}, changed("LICENSE", source.ChangeAdded, source.Hunk{NewStart: 1, NewLines: 1}))
	r.job.AllowRepositoryCode, r.job.RepositoryCodeFromFork = false, true
	r.all()
	for stage, reason := range map[string]string{"structure": "바뀐 코드가 없다", "checklist": "바뀐 코드가 없다", "test": textNothingItems, "code_review": textNothingItems, "app": textNothingItems, "load": textNothingItems,
		"conformance": textNothingPromises, "recheck": "맡길 것이 없다"} {
		if p := r.parts[stage]; p.Status != guide.StatusNotApplicable || p.Reason != reason || p.Unblock != "" {
			t.Errorf("%s ended %s: %s", stage, p.Status, p.Reason)
		}
	}
	if d := r.docs["test"]; d.Condition != ReasonOutsideChange || r.result["test"].Status != domain.TaskSucceeded {
		t.Errorf("%q %s", d.Condition, r.result["test"].Status)
	}
	// A checklist stage that could not work says nothing about the change.
	r = changeRig(t, func(c *chat) opencode.Reply {
		if c.stage == "checklist" {
			return c.finish("not_done", "읽지 못했다", "다시 한다")
		}
		return analyse(c)
	}, storeChange)
	r.all()
	if p := r.parts["test"]; p.Status != guide.StatusNotDone || !strings.Contains(p.Reason, "읽지 못했다") {
		t.Errorf("test ended %s: %s", p.Status, p.Reason)
	}
}

// TC-1764: the static analysis stage judges the results of the changed files,
// which alone have an id; those of other files follow without one.
func TestToolResultsOfChangedFilesComeFirst(t *testing.T) {
	r := changeRig(t, analyse, storeChange)
	p := newPlaces(r.job.Snapshot)
	row := func(id, rule, severity, path string, line int) obsdoc.Observation {
		sha, _ := p.sha(path)
		return obsdoc.Observation{ID: id, RuleID: rule, Category: "security", RawSeverity: ptr(severity), RawConfidence: ptr("HIGH"), RawMessage: "shell=True", Location: &obsdoc.Location{Path: path, StartLine: line, StartCol: 1, EndLine: line, EndCol: 2, ColumnUnit: "byte", BlobSHA256: sha}}
	}
	doc := obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: "python.bandit"}, Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded}, Coverage: obsdoc.Coverage{ProcessedPaths: []string{"app/main.py", "app/store.py"}},
		Observations: []obsdoc.Observation{row("o1", "B602", "HIGH", "app/main.py", 3), row("o2", "B602", "HIGH", "app/mail.py", 2), row("o3", "B602", "HIGH", "app/store.py", 3)}}
	of := func(c *change) (facts, string) {
		w := &toolWork{job: r.job, change: c, results: map[string]analysis.TaskResult{}}
		putTask(t, w, "bandit", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, doc)
		f := w.of("static_analysis")
		return f, f.text()
	}
	f, text := of(newChange(r.job, p))
	if !slices.Equal(f.Order, []string{"F1"}) || f.Findings["F1"].ObservationID != "o3" || !strings.Contains(text, "F1 python.bandit B602 app/store.py:3") {
		t.Errorf("%v %v", f.Order, f.Findings)
	}
	if first, rest := strings.Index(text, "app/store.py:3"), strings.Index(text, "바뀌지 않은 파일의 도구 결과 2건"); first < 0 || rest < first || !strings.Contains(text[rest:], "\npython.bandit B602 app/main.py:3") {
		t.Errorf("%s", text)
	}
	if f, text := of(nil); len(f.Order) != 3 || strings.Contains(text, "바뀌지 않은") {
		t.Errorf("a plain run: %v", f.Order)
	}
}

// TC-1853: the secrets scan sees the excluded paths too, so a secret in an
// excluded file the pull request changes is one of the change to judge.
func TestSecretInAnExcludedChangedFileIsOfTheChange(t *testing.T) {
	r := changeRig(t, analyse, storeChange, changed("app/mail.py", source.ChangeModified, source.Hunk{OldStart: 2, OldLines: 1, NewStart: 2, NewLines: 1}))
	r.job.RepositorySettings = reposettings.Build(reposettings.Settings{Exclude: []string{"app/mail.py"}}, r.job.Scope)
	p := newPlaces(r.job.Snapshot)
	found := func(id, path string) obsdoc.Observation {
		sha, _ := p.sha(path)
		return obsdoc.Observation{ID: id, RuleID: "generic", Path: &path, Location: &obsdoc.Location{Path: path, StartLine: 2, EndLine: 2, ColumnUnit: "byte", BlobSHA256: sha}}
	}
	w := &toolWork{job: r.job, change: newChange(r.job, p), results: map[string]analysis.TaskResult{}}
	putTask(t, w, "gitleaks", domain.StageStaticAnalysis, domain.TaskSucceeded, "", analysis.MediaObservations, obsdoc.Document{Analyzer: obsdoc.Analyzer{ID: "secrets.gitleaks", Purpose: obsdoc.PurposeSecrets},
		Outcome: obsdoc.Outcome{TaskStatus: domain.TaskSucceeded}, Observations: []obsdoc.Observation{found("o1", "app/main.py"), found("o2", "app/mail.py")}})
	f := w.of("static_analysis")
	if text := f.text(); !slices.Equal(f.Order, []string{"F1"}) || f.Findings["F1"].ObservationID != "o2" || !strings.Contains(text, "F1 secrets.gitleaks generic app/mail.py:2") || !strings.Contains(text, "바뀌지 않은 파일의 도구 결과 1건") {
		t.Errorf("%v %s", f.Findings, text)
	}
}

// TC-1764: tools that found nothing in the changed files leave nothing to
// judge: the stage that ends without a record of its own is done, by the
// tools the platform ran. Where no tool ran, or in an analysis of the whole
// project, a stage without a record is still not done.
func TestToolsThatFoundNothingInTheChange(t *testing.T) {
	silent := func(c *chat) opencode.Reply {
		if c.stage == "static_analysis" {
			return c.finish("done", "", "")
		}
		return analyse(c)
	}
	r := changeRig(t, silent, storeChange)
	r.all()
	if p := r.parts["static_analysis"]; p.Status != guide.StatusDone || p.Reason != "" || len(p.Lists["tools"]) == 0 {
		t.Errorf("tools that found nothing: %s %q %v", p.Status, p.Reason, p.Lists["tools"])
	}
	for name, change := range map[string]func(r *rig){
		"no tool ran": func(r *rig) {
			r.h.cfg.Base.(*fakeBase).run = func(string) analysis.TaskResult {
				return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: "tool_not_configured"}
			}
		},
		"no pull request": func(r *rig) { r.job.PullRequest, r.job.Snapshot.Change = nil, nil },
	} {
		r := changeRig(t, silent, storeChange)
		change(r)
		r.all()
		if p := r.parts["static_analysis"]; p.Status != guide.StatusNotDone || r.docs["static_analysis"].Why != guide.WhyNoRecords {
			t.Errorf("%s: %s %q", name, p.Status, p.Reason)
		}
	}
}

// TC-1765: the code of a pull request from a fork is not run: the stages
// that have to run it are not done, with the reason and what to do, the ones
// that may run commands go on without them.
func TestPullRequestFromAFork(t *testing.T) {
	offered := map[string][]string{}
	r := changeRig(t, func(c *chat) opencode.Reply {
		offered[c.stage] = c.tools()
		return analyse(c)
	}, storeChange, changed("README.md", source.ChangeModified, source.Hunk{OldStart: 1, NewStart: 2, NewLines: 1}))
	r.job.AllowRepositoryCode, r.job.RepositoryCodeFromFork, r.job.PullRequest.HeadFork = false, true, true
	r.all()
	want := conditions[pack.ReasonRepositoryCodeFromFork]
	for _, stage := range []string{"build", "test", "app", "load"} {
		if p := r.parts[stage]; p.Status != guide.StatusNotDone || p.Reason != want.Reason || p.Unblock != want.Unblock || r.docs[stage].Condition != pack.ReasonRepositoryCodeFromFork || len(r.model.of(stage)) != 0 {
			t.Errorf("%s ended %s: %s / %s", stage, p.Status, p.Reason, p.Unblock)
		}
	}
	for _, stage := range []string{"static_analysis", "structure", "code_review", "conformance"} {
		if l := r.model.of(stage); len(l) == 0 || len(offered[stage]) == 0 || slices.Contains(offered[stage], "run") || !strings.Contains(l[0].texts[0], want.Reason) {
			t.Errorf("%s has commands or does not know why not", stage)
		}
	}
	if len(r.spaces.opened) != 0 {
		t.Errorf("%d spaces were opened", len(r.spaces.opened))
	}
}

// TC-1766: a problem belongs to the change by its places: on a changed line,
// a few lines from one, where lines were only removed, or in the declaration
// a changed line stands in. The summary is told which do not, and chooses the
// ones to see first from the others.
func TestProblemsNearTheChange(t *testing.T) {
	turn := func(c *chat) opencode.Reply {
		if c.stage == "code_review" {
			c.record("problems", problem("in-take", "error", "high", object{"locations": []string{"app/store.py:5"}, "checklist_id": "item-a"}),
				problem("in-audit", "error", "high", object{"locations": []string{"app/store.py:27-28"}}), problem("in-mail", "error", "high", object{"locations": []string{"app/mail.py:4"}}),
				problem("both", "doc_gap", "high", object{"locations": []string{"README.md:3", "app/store.py:3"}}))
		}
		return analyse(c)
	}
	r := changeRig(t, turn, storeChange)
	r.all()
	if got := r.docs["code_review"].Change.Near; !slices.Equal(got, []string{"app/store.py:5", "app/store.py:3"}) {
		t.Errorf("near the change: %v", got)
	}
	if text := r.handed("summary"); !strings.Contains(text, "바뀐 줄 근처가 아닌 문제") || !strings.Contains(text, "in-audit, in-mail") {
		t.Error("the summary is not told what lies outside the change")
	}
	if got := r.toSeeFirst(); !slices.Equal(got, []string{"both", "in-take", "test-order-total"}) {
		t.Errorf("the summary chooses from %v", got)
	}

	near := func(f source.ChangedFile, place string) bool {
		c := newChange(changeRig(t, analyse, f).job, newPlaces(r.job.Snapshot))
		return c.nearText(place)
	}
	last := source.Hunk{OldStart: 28, OldLines: 1, NewStart: 28, NewLines: 1}
	for _, c := range []struct {
		f     source.ChangedFile
		place string
		want  bool
	}{
		{changed("app/store.py", source.ChangeModified, last), "app/store.py:17", true},                                                  // 11 lines away, in the same function
		{changed("app/store.py", source.ChangeModified, last), "app/store.py:14", false},                                                 // another method
		{changed("app/store.py", source.ChangeModified, last), "app/store.py:18", true},                                                  // ten lines away
		{changed("app/store.py", source.ChangeModified, source.Hunk{OldStart: 14, OldLines: 3, NewStart: 13}), "app/store.py:14", true},  // lines were removed here
		{changed("app/store.py", source.ChangeModified, source.Hunk{OldStart: 14, OldLines: 3, NewStart: 13}), "app/store.py:28", false}, // and not there
		{changed("app/store.py", source.ChangeRenamed), "app/store.py:4", false},                                                         // renamed as it was
		{changed("app/store.py", source.ChangeDeleted, source.Hunk{OldStart: 1, OldLines: 4}), "app/store.py:4", false},
	} {
		if got := near(c.f, c.place); got != c.want {
			t.Errorf("%s with %+v: %v", c.place, c.f.Hunks, got)
		}
	}
}

// TC-1759: a pull request's stages record the secrets scan of its merge base,
// when the controller reads one.
func TestStagesRecordTheScanOfTheMergeBase(t *testing.T) {
	r := changeRig(t, analyse, changed("app/store.py", source.ChangeModified, source.Hunk{OldStart: 4, OldLines: 1, NewStart: 4, NewLines: 1, RemovedKept: true}))
	r.job.Snapshot.BaseScan = &source.BaseScan{SchemaVersion: source.BaseScanVersion, ChangeDigest: r.job.Snapshot.Change.Digest, Analyzer: "gitleaks",
		Files: []source.BaseScanEntry{{Path: "app/store.py", State: source.BaseFlagged, Findings: []source.BaseFinding{{Rule: "generic-api-key", StartLine: 4, EndLine: 4}}}}}
	r.run(stageTask("environment"))
	if b := r.docs["environment"].Change.BaseScan; b == nil || b.Files != 1 || b.Flagged != 1 || b.FlaggedFiles[0].Rules[0] != "generic-api-key" {
		t.Errorf("%+v", b)
	}
	r = changeRig(t, analyse, storeChange)
	r.job.PullRequest.RemovedScan = false
	r.run(stageTask("environment"))
	if b := r.docs["environment"].Change; b.BaseScan != nil {
		t.Errorf("%+v", b.BaseScan)
	}
	if _, err := stagedoc.Encode(stagedoc.Document{TaskKey: "stage.app", Stage: "app", Result: []byte(`{"status":"done"}`), Change: &stagedoc.Change{Files: 1}}); err == nil {
		t.Error("a change with neither a diff nor the reason was accepted")
	}
}
