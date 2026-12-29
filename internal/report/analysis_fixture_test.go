package report

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

// fixtureStages are the stages in their order, with the names the guide gives
// them.
var fixtureStages = []struct{ id, title string }{
	{"environment", "환경 파악"}, {"documents", "문서 읽기"}, {"build", "빌드·실행 준비"}, {"static_analysis", "정적 분석"}, {"structure", "구조 분석"},
	{"checklist", "점검 목록 작성"}, {"test", "테스트"}, {"code_review", "코드 검토"}, {"conformance", "구현 확인"}, {"app", "앱 실행·QA"}, {"load", "부하 테스트"},
	{"recheck", "문제 재확인"}, {"summary", "종합"},
}

type fixtureCommand struct {
	ID       string `json:"id"`
	Stage    string `json:"stage"`
	Kind     string `json:"kind"`
	Purpose  string `json:"purpose"`
	Command  string `json:"command"`
	State    string `json:"state"`
	ExitCode *int   `json:"exit_code"`
	Signal   string `json:"signal"`
	ReadyURL string `json:"ready_url"`
	Ready    bool   `json:"ready"`
	Output   int    `json:"output"`
	Screen   string `json:"screen"`
}

type fixtureRow struct {
	id, rule, message, severity, category, path string
	line                                        int
}

// stagesRun is a run of the stages profile over a small invented library
// app: testdata/stages/analysis.json holds what every stage recorded, in the
// guide's result form, and commands.json the commands behind it. A test
// changes either before it builds.
type stagesRun struct {
	parts    map[string]map[string]any
	commands []fixtureCommand
	// noRecord are stages whose task left no artifact, status the task status
	// where it is not succeeded.
	noRecord  map[string]bool
	status    map[string]string
	condition map[string]string
	// why is who decided a stage's status where the stage did not.
	why map[string]string
	// limits are the limitations a stage's record carries.
	limits   map[string][]string
	rows     map[string][]fixtureRow
	findings map[string]stagedoc.Finding
	// symbols are the declarations around the problems' places.
	symbols map[string]string
	// saved are the items of the saved checklist the run started from, earlier
	// what the last analysis left, nth how many analyses came before this one,
	// each with ids and times of its own, and reviews what people judged.
	saved   []string
	earlier *stagedoc.Earlier
	nth     int
	reviews []ReviewFact
	// pull is the pull request the run is of, change what its stages were
	// handed of the change.
	pull   *domain.PullRequest
	change *stagedoc.Change
	// lines are the source lines the run kept.
	lines []sourceexcerpt.Item
	// tests is what the platform's own run of the project's tests wrote
	// before the test stage; nil when it ran none.
	tests *resultdoc.Document
	// exclude is what the repository's settings file leaves out: the module
	// in legacy, which has a pyproject.toml and one source file.
	exclude       []string
	profile       string
	peer          bool
	judgment      bool
	causes        []stagedoc.Cause
	amend         func(*stagedoc.Document)
	amendJudgment func(*stagedoc.Document)

	in Input
}

const (
	rowFee       = "obs_00000000000000000f01"
	rowBroadCLI  = "obs_00000000000000000f02"
	rowBroadDB   = "obs_00000000000000000f03"
	rowPassword  = "obs_00000000000000000f04"
	rowBookSort  = "obs_00000000000000000f05"
	rowLoanQuery = "obs_00000000000000000f06"
)

func newStagesRun(t *testing.T) *stagesRun {
	t.Helper()
	read := func(name string, into any) {
		b, err := os.ReadFile("testdata/stages/" + name)
		if err == nil {
			err = json.Unmarshal(b, into)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var form struct {
		Stages map[string]map[string]any `json:"stages"`
	}
	s := &stagesRun{noRecord: map[string]bool{}, status: map[string]string{}, condition: map[string]string{}, why: map[string]string{"structure": "stage_cut_short"}, profile: "stages"}
	read("analysis.json", &form)
	read("commands.json", &s.commands)
	read("lines.json", &s.lines)
	s.parts = form.Stages
	s.rows = map[string][]fixtureRow{
		"ruff": {
			{rowFee, "F821", "Undefined name `fee_table`", "error", "correctness", "app/loans.py", 88},
			{rowBroadCLI, "BLE001", "Do not catch blind exception: `Exception`", "error", "correctness", "app/cli.py", 61},
			{rowBroadDB, "BLE001", "Do not catch blind exception: `Exception`", "error", "correctness", "app/db.py", 44},
		},
		"gitleaks": {{rowPassword, "generic-api-key", "secret detected by gitleaks rule generic-api-key (value withheld)", "", "security", "tests/test_auth.py", 14}},
		"opengrep": {
			{rowBookSort, "codeye.python.sql-injection", "HTTP request input is built into the text of an SQL statement", "error", "security", "app/books.py", 33},
			{rowLoanQuery, "codeye.python.sql-injection", "HTTP request input is built into the text of an SQL statement", "error", "security", "app/loans.py", 97},
		},
	}
	s.symbols = map[string]string{"app/loans.py:88": "return_loan", "app/loans.py:39": "create_loan", "app/loans.py:31-46": "create_loan", "app/books.py:18": "list_books",
		"app/books.py:20-28": "list_books", "app/books.py:33": "sort_clause", "app/books.py:57-66": "delete_book", "app/cli.py:21": "import_books", "app/cli.py:29": "import_books", "app/cli.py:34-52": "import_books"}
	s.findings = map[string]stagedoc.Finding{"F1": {TaskKey: "ruff", ObservationID: rowFee}, "F2": {TaskKey: "ruff", ObservationID: rowBroadCLI}, "F3": {TaskKey: "ruff", ObservationID: rowBroadDB},
		"F4": {TaskKey: "gitleaks", ObservationID: rowPassword}, "F5": {TaskKey: "opengrep", ObservationID: rowBookSort}, "F6": {TaskKey: "opengrep", ObservationID: rowLoanQuery}}
	// Without the variable the README leaves out, the test of the database file fails.
	s.tests = &resultdoc.Document{Runner: "pytest", Counts: resultdoc.Counts{Passed: 13, Failed: 1, Skipped: 1}, Cases: []resultdoc.Case{
		{Name: "tests/test_auth.py::test_login", Status: resultdoc.Passed, Path: "tests/test_auth.py", Line: 9},
		{Name: "tests/test_books.py::test_books_survive_a_restart", Status: resultdoc.Failed, Path: "tests/test_books.py", Line: 41},
		{Name: "tests/test_loans.py::test_reminder_mail", Status: resultdoc.Skipped, Path: "tests/test_loans.py", Line: 58},
	}}
	s.exclude = []string{"legacy/"}
	return s
}

// list is a stage's list; set replaces it.
func (s *stagesRun) list(stage, name string) []any {
	l, _ := s.parts[stage][name].([]any)
	return l
}

func (s *stagesRun) set(stage, name string, v any) { s.parts[stage][name] = v }

// entry is the first entry of a list whose field has the value.
func (s *stagesRun) entry(t *testing.T, stage, name, field, value string) map[string]any {
	t.Helper()
	for _, e := range s.list(stage, name) {
		if m := e.(map[string]any); m[field] == value {
			return m
		}
	}
	t.Fatalf("no %s.%s with %s %q", stage, name, field, value)
	return nil
}

var fixturePath = regexp.MustCompile(`^([A-Za-z0-9_./-]+\.[a-z]+)(:[0-9]+(-[0-9]+)?)?$`)

func fixtureBlob(path string) string { return domain.Digest([]byte("blob of " + path)) }

// manifest is a source manifest of every file the records and rows name.
func (s *stagesRun) manifest(t *testing.T) []byte {
	paths := map[string]bool{"app/__init__.py": true, "pyproject.toml": true}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				if slices.Contains([]string{"location", "locations", "path", "files", "test_path"}, k) {
					var texts []any
					if l, ok := x[k].([]any); ok {
						texts = l
					} else {
						texts = []any{x[k]}
					}
					for _, e := range texts {
						if str, ok := e.(string); ok && !strings.Contains(str, "test_guide") {
							if m := fixturePath.FindStringSubmatch(str); m != nil {
								paths[m[1]] = true
							}
						}
					}
				}
				walk(x[k])
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, p := range s.parts {
		walk(p)
	}
	if s.earlier != nil {
		for _, p := range s.earlier.Problems {
			walk(p.Entry)
			walk(p.Verdict)
		}
	}
	if s.tests != nil {
		for _, c := range s.tests.Cases {
			paths[c.Path] = true
		}
	}
	if len(s.exclude) > 0 {
		paths[reposettings.FileName], paths["legacy/pyproject.toml"], paths["legacy/convert.py"] = true, true, true
	}
	for _, rows := range s.rows {
		for _, r := range rows {
			paths[r.path] = true
		}
	}
	entries := []any{}
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		entries = append(entries, map[string]any{"path": p, "kind": "file", "size_bytes": 10, "mode": 420, "sha256": fixtureBlob(p), "encoding": "utf-8"})
	}
	return canonical(t, map[string]any{"schema_version": "0.1", "kind": "local", "consistency": "stable_copy_best_effort", "source_fixed_at": "2026-12-22T00:00:00Z", "entries": entries, "limitations": []any{"local_copy_is_not_atomic"}})
}

// envelope is a real document of the analyzer with the fixture's rows in it.
func (s *stagesRun) envelope(t *testing.T, tool string) map[string]any {
	d := readExample(t, tool)
	shape := d["observations"].([]any)[0].(map[string]any)
	obs, files := []any{}, []any{}
	for i, r := range s.rows[tool] {
		o := map[string]any{}
		for k, v := range shape {
			o[k] = v
		}
		loc := map[string]any{}
		for k, v := range shape["location"].(map[string]any) {
			loc[k] = v
		}
		loc["path"], loc["blob_sha256"], loc["start_line"], loc["end_line"], loc["start_col"], loc["end_col"] = r.path, fixtureBlob(r.path), r.line, r.line, 0, 0
		ref := map[string]any{}
		for k, v := range shape["raw_ref"].(map[string]any) {
			ref[k] = v
		}
		ref["record_index"] = i
		o["id"], o["rule_id"], o["raw_message"], o["category"], o["path"], o["unit"], o["location"], o["raw_ref"], o["related"] = r.id, r.rule, r.message, r.category, r.path, r.path, loc, ref, []any{}
		o["raw_severity"] = nil
		if r.severity != "" {
			o["raw_severity"] = r.severity
		}
		obs = append(obs, o)
		if !slices.Contains(files, any(r.path)) {
			files = append(files, r.path)
		}
	}
	slices.SortFunc(files, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	d["observations"] = obs
	cov := d["coverage"].(map[string]any)
	cov["processed_paths"], cov["files_in_scope"], cov["files_skipped"] = files, len(files), 0
	p := d["parse"].(map[string]any)
	p["observations"], p["records"] = len(obs), len(obs)
	if rp, ok := d["rule_pack"].(map[string]any); ok {
		rp["config_files"] = []any{}
	}
	return d
}

// build makes the input, with ids fixed in call order so a stored example
// does not change between runs, and builds the report.
func (s *stagesRun) build(t *testing.T) Report {
	t.Helper()
	s.input(t)
	return build(t, s.in, mustRegistry(t))
}

func (s *stagesRun) input(t *testing.T) {
	t.Helper()
	n := 0
	ids := func() string {
		n++
		return fmt.Sprintf("0195f3a0-0000-7000-8000-%012x", 0x9000+0x1000*s.nth+n)
	}
	run, attempt, snap := ids(), ids(), ids()
	src := s.manifest(t)
	digest := domain.Digest(src)
	start := time.Date(2026, 12, 22+s.nth, 1, 0, 0, 0, time.UTC)
	s.in = Input{ReportID: ids(), Revision: 1, Now: start.Add(2 * time.Hour), Project: &ProjectInfo{Name: "reading-room"},
		Run:            RunFacts{ID: run, ProjectID: ids(), Profile: s.profile, ScopeKind: "full"},
		Snapshot:       SnapshotFacts{ID: snap, ManifestDigest: digest, Consistency: "stable_copy_best_effort"},
		Attempt:        AttemptFacts{ID: attempt, Number: 1, Epoch: 1, CompletionStatus: "finalizing", Cleanup: "confirmed"},
		SourceManifest: src, Bodies: map[string][]byte{}, PullRequest: s.pull, Reviews: s.reviews}
	if s.pull != nil {
		s.in.Snapshot.SourceSHA, s.in.Snapshot.Consistency = &s.pull.HeadSHA, "git_commit"
	}
	art := func(role, media, sha string, size int64, body []byte) ArtifactRef {
		a := ArtifactRef{ID: ids(), RunID: run, AttemptID: attempt, Role: role, MediaType: media, SHA256: sha, SizeBytes: size}
		if body != nil {
			a.SHA256, a.SizeBytes = domain.Digest(body), int64(len(body))
			s.in.Bodies[a.ID] = body
		}
		s.in.Artifacts = append(s.in.Artifacts, a)
		return a
	}
	art("source_manifest", "application/vnd.codeye.snapshot-manifest+json", digest, int64(len(src)), nil)
	rm := analysis.ResultManifest{SchemaVersion: "0.1", RunID: run, AttemptID: attempt, LeaseEpoch: 1, Snapshot: analysis.ManifestSnapshot{ID: snap, ManifestDigest: digest},
		Handlers: []analysis.ManifestHandler{{Name: "stages", Version: "1", Capability: "analysis:stages"}}, CleanupState: "confirmed", Limitations: []string{}}
	add := func(key, stage, status string) *analysis.ManifestTask {
		id := ids()
		s.in.Tasks = append(s.in.Tasks, TaskFacts{ID: id, Key: key, Stage: stage, Status: status, Required: true, ExecutionOrdinal: 1})
		rm.Tasks = append(rm.Tasks, analysis.ManifestTask{TaskID: id, Key: key, Required: true, Status: domain.TaskStatus(status), Executions: []analysis.ManifestExecution{}, Artifacts: []analysis.ManifestArtifact{}, Limitations: []string{}})
		return &rm.Tasks[len(rm.Tasks)-1]
	}
	attach := func(mt *analysis.ManifestTask, a ArtifactRef) {
		mt.Artifacts = append(mt.Artifacts, analysis.ManifestArtifact{ArtifactID: a.ID, Role: a.Role, MediaType: a.MediaType, SHA256: a.SHA256, SizeBytes: a.SizeBytes})
	}
	for _, tool := range []string{"ruff", "gitleaks", "opengrep"} {
		if len(s.rows[tool]) == 0 {
			continue
		}
		mt := add(tool, string(domain.StageStaticAnalysis), "succeeded")
		d := s.envelope(t, tool)
		required := d["analyzer"].(map[string]any)["required"].(bool)
		mt.Required, s.in.Tasks[len(s.in.Tasks)-1].Required = required, required
		d["task_key"], d["snapshot_manifest_digest"] = tool, digest
		for _, e := range d["executions"].([]any) {
			ex := e.(map[string]any)
			so, se := ex["stdout"].(map[string]any), ex["stderr"].(map[string]any)
			sout := art("stdout", "text/plain", so["sha256"].(string), int64(so["captured_bytes"].(float64)), nil)
			serr := art("stderr", "text/plain", se["sha256"].(string), int64(se["captured_bytes"].(float64)), nil)
			code := int(ex["exit_code"].(float64))
			argv := []string{}
			for _, a := range ex["command"].(map[string]any)["argv"].([]any) {
				argv = append(argv, a.(string))
			}
			mt.Executions = append(mt.Executions, analysis.ManifestExecution{Name: ex["name"].(string), Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed,
				Command: analysis.ManifestCommand{Argv: argv, Dir: ".", EnvKeys: []string{}}, StdoutArtifactID: &sout.ID, StderrArtifactID: &serr.ID,
				StartedAt: formatTime(start), EndedAt: formatTime(start.Add(time.Second))})
		}
		attach(mt, art("observations", analysis.MediaObservations, "", 0, canonical(t, d)))
	}
	// The run of the project's own tests: how its commands left is the report's to read.
	runTests := func(at time.Time) {
		status, code := domain.TaskSucceeded, 0
		if s.tests.Counts.Failed > 0 {
			status, code = domain.TaskFailed, 1
		}
		mt := add("test.python", string(domain.StageTest), string(status))
		if status == domain.TaskFailed {
			reason := "test_command_failed"
			mt.Reason, s.in.Tasks[len(s.in.Tasks)-1].Reason = &reason, &reason
		}
		doc := *s.tests
		doc.SchemaVersion, doc.RunID, doc.AttemptID, doc.Snapshot, doc.TaskKey = resultdoc.Version, run, attempt, digest, mt.Key
		sout, serr := art("stdout", "text/plain", domain.Digest([]byte("output of the tests")), 1874, nil), art("stderr", "text/plain", domain.Digest(nil), 0, nil)
		doc.StdoutSHA256, doc.StderrSHA256 = sout.SHA256, serr.SHA256
		mt.Executions = append(mt.Executions, analysis.ManifestExecution{Name: "test.run", Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed,
			Command: analysis.ManifestCommand{Argv: []string{"python", "-B", "-m", "pytest"}, Dir: ".", EnvKeys: []string{}}, StdoutArtifactID: &sout.ID, StderrArtifactID: &serr.ID,
			StartedAt: formatTime(at), EndedAt: formatTime(at.Add(6 * time.Second))})
		attach(mt, art("other", resultdoc.MediaType, "", 0, canonical(t, doc)))
	}
	at := start.Add(time.Minute)
	var last *analysis.ManifestTask
	for i, st := range fixtureStages {
		if s.judgment && st.id == "test" {
			mt := add(stagedoc.JudgmentTask, "recheck", "succeeded")
			rev := domain.NewAnalysisRevision(strings.Repeat("9", 64))
			doc := stagedoc.Document{
				RunID: run, AttemptID: attempt, Snapshot: digest, Stage: "recheck", Title: "근거 판정", TaskKey: mt.Key, Order: 12, Revision: &rev,
				GuideSHA256: rev.GuideSHA256, Project: stagedoc.Project{Name: "reading-room", Revision: "unknown"}, Why: "stage_reported", StartedAt: at, EndedAt: at.Add(time.Minute),
				Result:        json.RawMessage(`{"status":"done","verdicts":[]}`),
				Conversations: []stagedoc.Conversation{{Number: 1, Role: "verdict", WorkKey: "recheck.verdict.0", StartedAt: at, EndedAt: at.Add(time.Minute), Records: 1, Model: "example/model", Finish: &stagedoc.Finish{Status: "done"}}},
			}
			if s.amendJudgment != nil {
				s.amendJudgment(&doc)
			}
			body, err := stagedoc.Encode(doc)
			if err != nil {
				t.Fatal(err)
			}
			attach(mt, art("other", stagedoc.MediaType, "", 0, body))
			at = at.Add(2 * time.Minute)
		}
		if st.id == string(domain.StageTest) && s.tests != nil {
			runTests(at.Add(-10 * time.Second))
		}
		status := s.status[st.id]
		if status == "" {
			status = "succeeded"
		}
		mt := add(stagedoc.TaskPrefix+st.id, st.id, status)
		if s.noRecord[st.id] {
			continue
		}
		raw, err := json.Marshal(s.parts[st.id])
		if err != nil {
			t.Fatal(err)
		}
		d := stagedoc.Document{RunID: run, AttemptID: attempt, Snapshot: digest, TaskKey: mt.Key, Stage: st.id, Title: st.title, Order: i + 1, GuideSHA256: strings.Repeat("9", 64),
			Project: stagedoc.Project{Name: "reading-room", Revision: "unknown"}, Result: raw, Why: "stage_reported", Condition: s.condition[st.id], StartedAt: at,
			Conversations: []stagedoc.Conversation{{Number: 1, StartedAt: at, EndedAt: at.Add(3 * time.Minute), Messages: 1, Steps: 8, Records: 4, Model: "example/model", Effort: "high"}}}
		if s.peer {
			rev := domain.NewAnalysisRevision(d.GuideSHA256)
			d.Revision = &rev
			s.in.Run.AnalysisRevision = &rev
			c := &d.Conversations[0]
			c.Role, c.WorkKey = "author", st.id+".author.1"
			if st.id == "recheck" {
				c.Role, c.WorkKey = "verdict", "recheck.verdict.1"
				c.Causes = s.causes
				c.Finish = &stagedoc.Finish{Status: "done"}
				for _, key := range s.causes {
					c.Share = append(c.Share, key.ProblemID)
				}
			}
			if s.amend != nil {
				s.amend(&d)
			}
		}
		if why := s.why[st.id]; why != "" {
			d.Why = why
		}
		d.Limitations = s.limits[st.id]
		if st.id == "static_analysis" {
			d.Findings = s.findings
		}
		if s.change != nil {
			c := *s.change
			c.Near, c.Promises = nil, nil
			if p, err := stagedoc.ReadPart(raw); err == nil {
				for _, e := range p.Lists["problems"] {
					for _, place := range entry(e).strs("locations") {
						if slices.Contains(s.change.Near, place) {
							c.Near = append(c.Near, place)
						}
					}
				}
			}
			if st.id == "documents" {
				c.Promises = s.change.Promises
			}
			d.Change = &c
		}
		if st.id == "environment" {
			d.Earlier = s.earlier
		}
		if st.id == "checklist" && s.saved != nil {
			d.Saved = &stagedoc.Saved{Revision: 2, Items: s.saved}
		}
		if p, err := stagedoc.ReadPart(raw); err == nil && len(s.symbols) > 0 {
			d.Symbols = map[string]string{}
			for _, e := range p.Lists["problems"] {
				for _, place := range entry(e).strs("locations") {
					if name := s.symbols[place]; name != "" {
						d.Symbols[place] = name
					}
				}
			}
		}
		for j, c := range s.commands {
			if c.Stage != st.id {
				continue
			}
			began := at.Add(time.Duration(j) * time.Second)
			ended := began.Add(700 * time.Millisecond)
			x := stagedoc.Command{ID: c.ID, Conversation: 1, Kind: c.Kind, Purpose: c.Purpose, Command: c.Command, State: c.State, StartedAt: began, EndedAt: &ended,
				ExitCode: c.ExitCode, Signal: c.Signal, ReadyURL: c.ReadyURL, Ready: c.Ready}
			if c.Output > 0 {
				a := art("other", stagedoc.MediaOutput, domain.Digest([]byte("output of "+c.ID)), int64(c.Output), nil)
				attach(mt, a)
				x.Output = &stagedoc.Output{SHA256: a.SHA256, Bytes: a.SizeBytes, SavedBytes: a.SizeBytes}
			}
			if c.Screen != "" {
				a := art("other", stagedoc.MediaScreen, domain.Digest([]byte("screen of "+c.ID)), 48213, nil)
				attach(mt, a)
				x.Screen = &stagedoc.Screen{Name: c.Screen, SHA256: a.SHA256, Bytes: a.SizeBytes}
			}
			d.Commands = append(d.Commands, x)
		}
		at = at.Add(4 * time.Minute)
		d.EndedAt = at.Add(-time.Minute)
		body, err := stagedoc.Encode(d)
		if err != nil {
			t.Fatal(err)
		}
		attach(mt, art("other", stagedoc.MediaType, "", 0, body))
		last = mt
	}
	if last != nil && len(s.lines) > 0 {
		var entries struct {
			Entries []source.Entry `json:"entries"`
		}
		if err := json.Unmarshal(src, &entries); err != nil {
			t.Fatal(err)
		}
		doc := sourceexcerpt.Document{SchemaVersion: sourceexcerpt.OmittedVersion, RunID: run, AttemptID: attempt, Snapshot: digest, Items: []sourceexcerpt.Item{}}
		for _, x := range s.lines {
			x.EndLine = x.StartLine + strings.Count(x.Text, "\n")
			for _, e := range entries.Entries {
				if e.Path == x.Path {
					x.SHA256 = e.SHA256
				}
			}
			doc.Items = append(doc.Items, x)
		}
		body, err := sourceexcerpt.Encode(doc)
		if err != nil {
			t.Fatal(err)
		}
		attach(last, art("other", sourceexcerpt.MediaType, "", 0, body))
	}
	if len(s.exclude) > 0 {
		rm.RepositorySettings = &reposettings.Record{State: reposettings.StateApplied, Source: reposettings.SourceHead, SHA256: fixtureBlob(reposettings.FileName),
			Exclude: s.exclude, Include: []string{}, DisableRules: []reposettings.Rule{}, Rejected: []reposettings.Rejection{}, IgnoredFiles: []string{}, ExcludedFiles: 2,
			ExcludedModules: []reposettings.ExcludedModule{{Ecosystem: "python", Path: "legacy"}}}
		if s.pull != nil { // the settings of the base commit hold
			x := rm.RepositorySettings
			x.Source, x.BaseSHA, x.HeadSHA256, x.PullRequestChange = reposettings.SourceBase, s.pull.BaseSHA, x.SHA256, reposettings.ChangeUnchanged
		}
	}
	body, err := rm.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	m := art("result_manifest", analysis.MediaResultManifest, "", 0, body)
	s.in.ResultManifest = &m
}
