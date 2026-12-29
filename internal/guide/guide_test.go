package guide

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	guidetext "github.com/jihoon22-lee/CODEYE/prompts/guide"
	"github.com/jihoon22-lee/CODEYE/schemas"
)

func pack(t *testing.T) *Pack {
	t.Helper()
	p, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TC-1669: what the executable carries is the guide of the repository, byte
// for byte, and its digest names every file a prompt can hold.
func TestGuideIsTheRepositoryFiles(t *testing.T) {
	p := pack(t)
	files, err := filepath.Glob("../../prompts/guide/*")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	roles, err := filepath.Glob("../../prompts/guide/roles/*.md")
	if err != nil || len(roles) == 0 {
		t.Fatal(roles, err)
	}
	for _, name := range append(files, roles...) {
		base := filepath.ToSlash(strings.TrimPrefix(filepath.ToSlash(name), "../../prompts/guide/"))
		if base == "roles" {
			continue
		}
		if strings.HasSuffix(base, ".go") || strings.HasSuffix(base, ".py") || base == "__pycache__" {
			continue
		}
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := fs.ReadFile(guidetext.Files, base)
		if err != nil || digest(got) != digest(want) {
			t.Errorf("%s: carried %s, repository %s (%v)", base, digest(got), digest(want), err)
		}
	}
	form, err := os.ReadFile("../../schemas/analysis-result.schema.json")
	if err != nil || digest(form) != digest(schemas.AnalysisResult) {
		t.Errorf("result form differs (%v)", err)
	}
	if len(p.Stages) != 13 || len(p.SHA256) != 64 {
		t.Fatalf("%d stages, digest %q", len(p.Stages), p.SHA256)
	}
	changed := copyGuide(t)
	changed["roles/journey.md"].Data = append(changed["roles/journey.md"].Data, '\n')
	peer, err := Load(changed, schemas.AnalysisResult)
	if err != nil || peer.ReviewSHA256 == p.ReviewSHA256 || peer.SHA256 != p.SHA256 {
		t.Fatalf("role digests: %v", err)
	}
	changed["load.md"].Data = append(changed["load.md"].Data, '\n')
	q, err := Load(changed, schemas.AnalysisResult)
	if err != nil || q.SHA256 == p.SHA256 {
		t.Errorf("a changed text keeps the digest (%v)", err)
	}
}

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func copyGuide(t *testing.T) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	names, err := fs.Glob(guidetext.Files, "*")
	if err != nil {
		t.Fatal(err)
	}
	roles, err := fs.Glob(guidetext.Files, "roles/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range append(names, roles...) {
		if n == "roles" {
			continue
		}
		b, err := fs.ReadFile(guidetext.Files, n)
		if err != nil {
			t.Fatal(err)
		}
		out[n] = &fstest.MapFile{Data: b}
	}
	return out
}

// TC-1693: a guide the platform could not follow is refused when it is
// loaded, not in the middle of an analysis.
func TestLoadRefusesAGuideItCannotFollow(t *testing.T) {
	form := string(schemas.AnalysisResult)
	stages := string(copyGuide(t)["stages.json"].Data)
	for name, c := range map[string]struct{ stages, form, want string }{
		"an unknown word in the form":   {stages, strings.Replace(form, `"minimum": 0`, `"maximum": 0`, 1), "maximum"},
		"a way to split it cannot do":   {strings.Replace(stages, `"per": "problem"`, `"per": "pair"`, 1), form, `per "pair"`},
		"a batch of one conversation":   {strings.Replace(stages, `"id": "load",`, `"id": "load", "batch": 5,`, 1), form, "batch 5"},
		"a batch below nothing":         {strings.Replace(stages, `"batch": 10`, `"batch": -1`, 1), form, "batch -1"},
		"a list no earlier stage has":   {strings.Replace(stages, `"receives": ["environment.components", "environment.entry_points"],`, `"receives": ["app.checks"],`, 1), form, "app.checks"},
		"a key that may be missing":     {strings.Replace(stages, `"steps": ["command_id"]`, `"steps": ["note"]`, 1), form, "note"},
		"lists that are not the form's": {strings.Replace(stages, `"removed": ["id"]`, `"dropped": ["id"]`, 1), form, "checklist"},
		"a text that is not there":      {strings.Replace(stages, `"file": "app.md"`, `"file": "missing.md"`, 1), form, "missing.md"},
	} {
		files := copyGuide(t)
		files["stages.json"].Data = []byte(c.stages)
		if _, err := Load(files, []byte(c.form)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func example(t *testing.T) *Result {
	t.Helper()
	raw, err := os.ReadFile("../../examples/analysis-result.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Project Project
		Stages  map[string]json.RawMessage
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	r := &Result{Project: doc.Project, Stages: map[string]*StageResult{}}
	for id, part := range doc.Stages {
		s, err := pack(t).DecodeStage(id, part)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		r.Stages[id] = s
	}
	return r
}

// anyFile is a snapshot that has every file the example names.
type anyFile map[string]int

func (f anyFile) Lines(p string) (int, bool) { n, ok := f[p]; return n, ok }
func (f anyFile) Dir(p string) bool {
	return p == "." || slices.ContainsFunc(sortedKeys(f), func(k string) bool { return strings.HasPrefix(k, p+"/") })
}

// exampleWorld is a world in which the example is true: its files are there
// and its commands ended as its records say.
func exampleWorld(t *testing.T, r *Result) World {
	files := anyFile{}
	commands := map[string]Command{}
	outputs := map[string]string{}
	screens := map[string]string{}
	for id, s := range r.Stages {
		for _, list := range s.Lists {
			for _, e := range list {
				visit(e, "", func(_, field, value string) {
					switch field {
					case "location", "locations":
						p, _ := ParsePlace(value)
						files[p.Path] = max(files[p.Path], p.End)
					case "path", "files", "test_path":
						files[value] = max(files[value], 1)
					case "screenshot":
						screens[value] = value
					case "command_id", "evidence":
						if _, ok := commands[value]; !ok {
							zero := 0
							commands[value] = Command{ID: value, Stage: id, Kind: "shell", Finished: true, ExitCode: &zero}
						}
					}
				})
				if c, ok := commands[e.Str("command_id")]; ok {
					if r := e.Str("result"); r == "fail" || r == "could_not_run" {
						one := 1
						c.ExitCode = &one
						commands[c.ID] = c
					}
					for _, name := range sortedKeys(e) {
						if n, ok := e.Num(name); ok {
							outputs[c.ID] += " " + strings.TrimSpace(shown(n))
						}
					}
				}
			}
		}
	}
	findings := map[string]bool{}
	for _, e := range r.List("static_analysis.judgements") {
		for _, f := range e.Strs("finding_ids") {
			findings[f] = true
		}
	}
	return World{Files: files, Command: func(id string) (Command, bool) { c, ok := commands[id]; return c, ok },
		Output: func(id string) string { return outputs[id] }, Screen: func(n string) string { return screens[n] }, Findings: findings}
}

func raw(t *testing.T, e Entry) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// replay records r stage by stage as conversations would: problems before
// what points at them. change may alter an entry on its way in.
func replay(t *testing.T, r *Result, w World) *Result {
	t.Helper()
	p := pack(t)
	out := &Result{Project: r.Project, Stages: map[string]*StageResult{}}
	for i := range p.Stages {
		s := &p.Stages[i]
		book := p.NewBook(s, out, w)
		if s.ID == "checklist" {
			for _, e := range r.List("checklist.removed") {
				book.Preset("items", []Entry{{"id": e.Str("id"), "kind": "feature", "name": "x", "how_to_check": "x", "location": "README.md:1"}})
			}
		}
		h := book.Hand(nil)
		order := slices.Clone(s.Lists)
		slices.SortStableFunc(order, func(a, b string) int {
			rank := func(n string) int { return map[string]int{listProblems: -1}[n] }
			return rank(a) - rank(b)
		})
		for _, list := range order {
			for _, e := range r.Stages[s.ID].Lists[list] {
				if _, faults, err := h.Record(list, raw(t, e)); len(faults) > 0 || err != nil {
					t.Errorf("%s.%s %s: %v %v", s.ID, list, raw(t, e), faults, err)
				}
			}
		}
		part := r.Stages[s.ID]
		out.Stages[s.ID] = &StageResult{Status: part.Status, Reason: part.Reason, Unblock: part.Unblock, Lists: book.Lists()}
	}
	return out
}

// TC-1669, TC-1694: everything the example records is accepted one by one,
// and the result put together from the records passes the guide's own checker.
func TestExampleIsRecordedAndPassesTheChecker(t *testing.T) {
	r := example(t)
	w := exampleWorld(t, r)
	got := replay(t, r, w)
	checkResult(t, got)
}

func checkResult(t *testing.T, r *Result, commands ...string) {
	t.Helper()
	b, err := pack(t).Encode(r)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "analysis-result.json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	args := []string{"-B", "../../prompts/guide/check_result.py", file}
	if commands != nil {
		ids := filepath.Join(filepath.Dir(file), "commands.jsonl")
		if err := os.WriteFile(ids, []byte(strings.Join(commands, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--commands", ids)
	}
	if out, err := exec.Command(python, args...).CombinedOutput(); err != nil {
		t.Errorf("the checker refuses the result: %v\n%s", err, out)
	}
}

func TestFormOfAStageHoldsOnlyWhatItUses(t *testing.T) {
	var got struct {
		Lists map[string]json.RawMessage `json:"lists"`
		Defs  map[string]json.RawMessage `json:"$defs"`
	}
	if err := json.Unmarshal(pack(t).Form("summary"), &got); err != nil {
		t.Fatal(err)
	}
	if want := []string{"priorities", "texts"}; !slices.Equal(sortedKeys(got.Lists), want) {
		t.Errorf("lists %v", sortedKeys(got.Lists))
	}
	if want := []string{"id", "text"}; !slices.Equal(sortedKeys(got.Defs), want) {
		t.Errorf("definitions %v", sortedKeys(got.Defs))
	}
}
