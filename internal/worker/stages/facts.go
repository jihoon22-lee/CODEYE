package stages

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gograph"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jscpd"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/opengrep"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/severity"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

// Bounds of the tool results a stage is handed. What is past one is counted
// in the section's head.
const (
	maxDeferredRules = 60
	maxMeasured      = 150
	maxEdges         = 200
	maxListed        = 400
	maxMessageShown  = 300
)

// section is one part of the tool results: its lines may be cut from the
// end when a prompt is too long.
type section struct {
	Title string
	Lines []string
}

// facts are what the platform's own tools found for one stage.
type facts struct {
	Sections []section
	// Findings are the tool results with an id a record may name, and Order
	// those ids as they were listed.
	Findings map[string]stagedoc.Finding
	Order    []string
	// Entries are records that need no model: which tools ran.
	Entries     map[string][]guide.Entry
	checks      *basicChecks
	reviewRoots int
}

// known are a stage's lists with what the platform records by itself in the
// ones left empty.
func (f facts) known(lists map[string][]guide.Entry) map[string][]guide.Entry {
	out := maps.Clone(lists)
	for name, l := range f.Entries {
		if len(out[name]) == 0 {
			out[name] = l
		}
	}
	return out
}

func (f *facts) add(title string, lines ...string) {
	if len(lines) > 0 {
		f.Sections = append(f.Sections, section{title, lines})
	}
}

// toolWork is what the tool tasks of an attempt left. Read-only analyzers
// report from several goroutines.
type toolWork struct {
	job analysis.Job
	// change puts the results of its files first; nil for a run of no pull
	// request.
	change *change

	mu      sync.Mutex
	specs   []analysis.TaskSpec
	results map[string]analysis.TaskResult
}

func (w *toolWork) put(spec analysis.TaskSpec, r analysis.TaskResult) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, twice := w.results[spec.Key]; !twice {
		w.specs = append(w.specs, spec)
	}
	w.results[spec.Key] = r
}

// work is one tool task with its result.
type work struct {
	spec   analysis.TaskSpec
	result analysis.TaskResult
}

func (w *toolWork) all(keep func(analysis.TaskSpec) bool) []work {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []work
	for _, s := range w.specs {
		if keep(s) {
			out = append(out, work{s, w.results[s.Key]})
		}
	}
	slices.SortStableFunc(out, func(a, b work) int { return cmp.Compare(a.spec.Key, b.spec.Key) })
	return out
}

// artifact reads the first artifact of a media type into v. Its writer runs
// in this process and validated it.
func (w work) artifact(media string, v any) bool {
	for _, a := range w.result.Artifacts {
		if a.MediaType != media {
			continue
		}
		b, err := os.ReadFile(a.Path)
		return err == nil && json.Unmarshal(b, v) == nil
	}
	return false
}

// observations is a task's analyzer document in the common envelope; ok is
// false for a go vet document, which has its own (vet).
func (w work) observations() (doc obsdoc.Document, vet *govet.Document, ok bool) {
	if w.artifact(analysis.MediaObservations, &doc) && doc.Analyzer.ID != "" {
		return doc, nil, true
	}
	var v govet.Document
	if w.artifact(analysis.MediaObservations, &v) && v.AnalyzerID != "" {
		return obsdoc.Document{}, &v, true
	}
	return obsdoc.Document{}, nil, false
}

func jsonLine(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var out any
	_ = json.Unmarshal(b, &out)
	var text strings.Builder
	e := json.NewEncoder(&text)
	e.SetEscapeHTML(false)
	_ = e.Encode(out)
	return strings.TrimSpace(text.String())
}

// whyText words a task's status and reason code.
func whyText(status domain.TaskStatus, reason string) string {
	if reason == "" {
		return string(status)
	}
	text, known := report.Korean.CodeLabel(reason)
	if !known {
		return string(status) + ", " + reason
	}
	return text
}

func at(path string, start, end int) string {
	if start < 1 {
		start = 1
	}
	if end > start {
		return fmt.Sprintf("%s:%d-%d", path, start, end)
	}
	return fmt.Sprintf("%s:%d", path, start)
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-3]) + "..."
	}
	return s
}

// of gathers the tool results of one stage.
func (w *toolWork) of(stage string) facts {
	f := facts{Findings: map[string]stagedoc.Finding{}, Entries: map[string][]guide.Entry{}}
	switch domain.Stage(stage) {
	case domain.StageEnvironment:
		w.environment(&f)
	case domain.StageDocuments:
		w.documents(&f)
	case domain.StageBuild:
		w.build(&f)
	case domain.StageStaticAnalysis:
		if w.job.Revision != nil {
			f.checks = &basicChecks{}
		}
		w.static(&f)
		if w.job.Revision != nil {
			f.add("자동 검사 사본의 의존성 준비 결과", w.dependencies()...)
			w.tests(&f)
		}
	case domain.StageStructure:
		w.structure(&f)
	case domain.StageTest:
		w.tests(&f)
	case domain.StageCodeReview, domain.StageConformance:
		if w.job.Revision != nil {
			w.tests(&f)
		}
	case domain.StageApp:
		w.appPreparation(&f)
	}
	return f
}

func (w *toolWork) environment(f *facts) {
	for _, t := range w.all(func(s analysis.TaskSpec) bool { return s.Key == envdoc.TaskEnvironment }) {
		var d envdoc.Document
		if !t.artifact(envdoc.MediaType, &d) {
			f.add("환경 읽기", "돌지 못했다: "+whyText(t.result.Status, t.result.Reason))
			continue
		}
		var lines []string
		for _, m := range d.Modules {
			lines = append(lines, jsonLine(map[string]any{"path": m.Path, "ecosystem": m.Ecosystem, "manifests": m.Manifests, "in_scope": m.InScope}))
		}
		f.add(fmt.Sprintf("모듈 %d개", len(lines)), lines...)
		if d.Environment == nil {
			continue
		}
		if w.job.Revision != nil && t.result.Status == domain.TaskSucceeded && len(d.Modules) > 1 {
			f.reviewRoots = w.implementationRoots(d.Modules)
		}
		lines = nil
		for _, r := range d.Environment.Requirements {
			lines = append(lines, fmt.Sprintf("%s %s %s", r.Tool, r.Constraint, at(r.Source.Path, r.Source.StartLine, r.Source.EndLine)))
		}
		f.add("적힌 버전 요구", lines...)
		versions := map[string]string{}
		for _, o := range d.Environment.Observations {
			versions[o.Tool] = o.Status
			if o.Version != nil {
				versions[o.Tool] = *o.Version
			}
		}
		for _, o := range d.Environment.AnalyzerTools {
			if o.Version != nil {
				versions[o.Tool] = *o.Version
			}
		}
		if len(versions) > 0 {
			f.add("이 컴퓨터의 도구와 버전", jsonLine(versions))
		}
	}
}

func (w *toolWork) documents(f *facts) {
	for _, t := range w.all(func(s analysis.TaskSpec) bool { return s.Key == envdoc.TaskDocuments }) {
		var d envdoc.Document
		if !t.artifact(envdoc.MediaType, &d) || d.Documents == nil {
			f.add("문서 찾기", "돌지 못했다: "+whyText(t.result.Status, t.result.Reason))
			continue
		}
		var lines []string
		for _, i := range d.Documents.Items {
			if w.job.RepositorySettings.Excludes(i.Path) {
				continue
			}
			line := i.Path + " " + i.Class
			if i.LineCount != nil {
				line += fmt.Sprintf(" %d줄", *i.LineCount)
			}
			lines = append(lines, line)
		}
		f.add(fmt.Sprintf("찾은 문서 %d개(경로, 종류, 줄 수)", len(lines)), lines...)
	}
}

// Dependency tasks and automatic tests share the worker's own workspace.
// The app runs in a different copy. Keep the actual command outcomes
// separate from preparation and from what this space can execute.
func (w *toolWork) dependencies() []string {
	var lines []string
	for _, t := range w.all(func(s analysis.TaskSpec) bool { return strings.HasPrefix(s.Key, depdoc.TaskPrefix) }) {
		var d depdoc.Record
		if !t.artifact(depdoc.MediaType, &d) {
			lines = append(lines, t.spec.Key+": "+whyText(t.result.Status, t.result.Reason))
			continue
		}
		line := fmt.Sprintf("%s(%s): %s, 받음 %d", d.Module.Path, d.Manager.Name, d.State, d.Counts.Prepared)
		if w.job.Revision != nil && d.Manager.Version != nil && d.Module.Ecosystem == "javascript" {
			line += ", 확인한 패키지 관리자 버전 " + *d.Manager.Version
		}
		if d.Counts.Declared != nil {
			line += fmt.Sprintf(", 적힌 수 %d", *d.Counts.Declared)
		}
		if d.Counts.Failed > 0 {
			line += fmt.Sprintf(", 못 받음 %d", d.Counts.Failed)
		}
		if d.Reason != nil {
			line += ". " + whyText(t.result.Status, *d.Reason)
		}
		switch {
		case d.TreeUsable():
			line += " · 자동 검사 사본에 설치"
		case d.Usable():
			line += " · 자동 검사용 공유 캐시"
		}
		for _, x := range d.FailedItems[:min(len(d.FailedItems), 10)] {
			line += "; " + x.Name + " " + x.Reason
		}
		lines = append(lines, line)
	}
	return lines
}

func (w *toolWork) build(f *facts) {
	f.add("자동 검사의 의존성 준비 결과(이 대화의 작업 사본은 별도)", w.dependencies()...)
	var lines []string
	for _, t := range w.all(func(s analysis.TaskSpec) bool {
		return s.Stage == domain.StageBuild && !strings.HasPrefix(s.Key, depdoc.TaskPrefix)
	}) {
		lines = append(lines, t.spec.Key+": "+whyText(t.result.Status, t.result.Reason))
	}
	f.add("그 밖의 준비 작업", lines...)
}

// analyzers are the analyzer tasks, whichever stage they are shown under.
func (w *toolWork) analyzers() []work {
	return w.all(func(s analysis.TaskSpec) bool {
		return (s.Stage == domain.StageStaticAnalysis && !existingSuite(s)) || s.Stage == domain.StageStructure
	})
}

// toolName is the analyzer's name in a task key: ruff.m01 is ruff.
func toolName(key string) string { name, _, _ := strings.Cut(key, "."); return name }

// tools are the analyzers that were planned, each with how it went: records
// the platform can make by itself.
func (w *toolWork) tools(checks *basicChecks) []guide.Entry {
	type tally struct {
		ran, all, files  int
		parsed, findings int
		missing          bool
		why              string
	}
	by := map[string]*tally{}
	var names []string
	for _, t := range w.analyzers() {
		name := toolName(t.spec.Key)
		c := by[name]
		if c == nil {
			c = &tally{}
			by[name] = c
			names = append(names, name)
		}
		c.all++
		switch t.result.Status {
		case domain.TaskSucceeded:
			c.ran++
			if d, vet, ok := t.observations(); ok {
				// Zero needs a complete, successful parse and a matching
				// exit class. Missing and truncated output carry no count.
				status, class, partial, parsed, n := d.Outcome.TaskStatus, d.Outcome.ExitClass, d.Outcome.PartialParse, d.Parse.OK, len(d.Observations)
				if vet == nil {
					c.files += len(d.Coverage.ProcessedPaths)
				} else {
					status, class, partial, parsed, n = vet.Outcome.TaskStatus, vet.Outcome.ExitClass, vet.Outcome.PartialParse, vet.Parse.OK, len(vet.Observations)
				}
				if status == domain.TaskSucceeded && !partial && parsed && ((n == 0 && class == obsdoc.ExitSuccessWithoutFindings) || (n > 0 && class == obsdoc.ExitSuccessWithFindings)) {
					c.parsed++
					c.findings += n
				}
			}
		case domain.TaskUnsupported, domain.TaskSkippedPolicy:
			c.missing = true
		}
		if t.result.Status != domain.TaskSucceeded && c.why == "" {
			c.why = whyText(t.result.Status, t.result.Reason)
		}
	}
	var out []guide.Entry
	for _, name := range names {
		c := by[name]
		if checks != nil {
			checks.analyzer(name, c.all, c.ran, c.parsed)
		}
		e := guide.Entry{"name": name, "result": "ran", "note": "플랫폼이 돌렸다"}
		switch {
		case c.ran == 0 && c.missing:
			e["result"], e["note"] = "missing", c.why
		case c.ran == 0:
			e["result"], e["note"] = "failed", c.why
		default:
			if c.files > 0 {
				e["note"] = fmt.Sprintf("플랫폼이 돌렸다. 파일 %d개를 보았다", c.files)
			}
			if w.job.Revision != nil {
				if c.parsed == c.ran {
					e["note"] = fmt.Sprintf("%s. 정상 해석한 작업 %d개에서 진단 %d건", e["note"], c.parsed, c.findings)
				} else {
					e["note"] = fmt.Sprintf("%s. 작업 %d개의 결과를 전부 읽지 못해 전체 진단 수 미확인", e["note"], c.ran-c.parsed)
				}
			}
			if c.ran < c.all {
				e["note"] = fmt.Sprintf("%s. 작업 %d개 가운데 %d개만 돌았다. %s", e["note"], c.all, c.ran, c.why)
			}
		}
		out = append(out, e)
	}
	return out
}

func (w *toolWork) lookup() func(string) (string, bool) {
	shas := map[string]string{}
	for _, e := range w.job.Snapshot.Manifest.Entries {
		if e.Kind == "file" && e.ExcludedReason == "" {
			shas[e.Path] = e.SHA256
		}
	}
	return func(p string) (string, bool) { s, ok := shas[p]; return s, ok }
}

// static lists what the report shows first of the static analysis, each
// under an id a judgement names; the rest is told by counts.
func (w *toolWork) static(f *facts) {
	tools := w.tools(f.checks)
	f.Entries["tools"] = tools
	var lines []string
	for _, e := range tools {
		lines = append(lines, fmt.Sprintf("%s: %s. %s", e["name"], e["result"], e["note"]))
	}
	f.add("플랫폼이 돌린 도구", lines...)

	in := report.StaticRecheckInput{Lookup: w.lookup(), Settings: w.job.RepositorySettings}
	if w.job.RawConfidence {
		in.Tools = report.ReadStaticToolConfig(w.job.Snapshot, w.job.ToolOptions)
	}
	type row struct {
		report.StaticRecheckRow
		task string
	}
	// patterns are the rows of the pattern scan: the report sets all of them
	// aside because no rule of it is right often enough (A192), and only
	// reading the code tells which one is real. They are handed over so
	// that the stage can.
	var shown, patterns []row
	type rest struct {
		tool, rule string
		n          int
		examples   []string
	}
	deferred := map[string]*rest{}
	var secrets []row
	for _, t := range w.analyzers() {
		doc, vet, ok := t.observations()
		if !ok {
			continue
		}
		in.TaskKey = t.spec.Key
		first := map[string]bool{}
		var rows []report.StaticRecheckRow
		later := func(tool, rule, path string, line int, message string) {
			if first[fmt.Sprint(rule, "\x00", path, "\x00", line, "\x00", message)] {
				return
			}
			r := deferred[tool+" "+rule]
			if r == nil {
				r = &rest{tool: tool, rule: rule}
				deferred[tool+" "+rule] = r
			}
			if r.n++; len(r.examples) < 3 {
				r.examples = append(r.examples, at(path, line, 0))
			}
		}
		mark := func() {
			for _, r := range rows {
				first[fmt.Sprint(r.RuleID, "\x00", r.Path, "\x00", r.StartLine, "\x00", r.Message)] = true
				shown = append(shown, row{r, t.spec.Key})
			}
		}
		if vet != nil {
			in.Succeeded = vet.Outcome.TaskStatus == domain.TaskSucceeded
			rows = report.GoVetRowsShownFirst(*vet, in)
			mark()
			for _, o := range vet.Observations {
				if o.Location != nil {
					later(o.Tool, o.RuleID, o.Location.Path, o.Location.StartLine, o.RawMessage)
				}
			}
			continue
		}
		in.Succeeded = doc.Outcome.TaskStatus == domain.TaskSucceeded
		rows = report.StaticRowsShownFirst(doc, in)
		mark()
		if doc.Analyzer.ID == opengrep.AnalyzerID {
			aside := in
			aside.Reference = report.RefNoisyRule
			for _, r := range report.StaticRowsShownFirst(doc, aside) {
				first[fmt.Sprint(r.RuleID, "\x00", r.Path, "\x00", r.StartLine, "\x00", r.Message)] = true
				patterns = append(patterns, row{r, t.spec.Key})
			}
		}
		for _, o := range doc.Observations {
			if o.Location == nil || o.Suppressed || o.Metric != nil {
				continue
			}
			switch report.ObservationArea(report.Observation{TaskKey: t.spec.Key, Tool: doc.Analyzer.ID, RuleID: o.RuleID}) {
			case report.AreaSecrets:
				secrets = append(secrets, row{report.StaticRecheckRow{ObservationID: o.ID, Tool: doc.Analyzer.ID, RuleID: o.RuleID, Path: o.Location.Path, StartLine: o.Location.StartLine,
					Message: "비밀 값으로 보이는 글자"}, t.spec.Key})
			case report.AreaStatic:
				later(doc.Analyzer.ID, o.RuleID, o.Location.Path, o.Location.StartLine, o.RawMessage)
			}
		}
	}
	bySeverity := func(a, b row) int { return severity.Rank(b.Severity) - severity.Rank(a.Severity) }
	slices.SortStableFunc(shown, bySeverity)
	slices.SortStableFunc(patterns, bySeverity)
	var others []row
	if w.change != nil {
		for _, l := range []*[]row{&shown, &patterns, &secrets} {
			others = append(others, slices.DeleteFunc(slices.Clone(*l), func(r row) bool { return w.change.touches(r.Path) })...)
			*l = slices.DeleteFunc(*l, func(r row) bool { return !w.change.touches(r.Path) })
		}
	}
	list := func(title string, rows []row, limit int) {
		lines := []string{}
		for _, r := range rows[:min(len(rows), limit)] {
			id := fmt.Sprintf("F%d", len(f.Order)+1)
			f.Order = append(f.Order, id)
			f.Findings[id] = stagedoc.Finding{TaskKey: r.task, ObservationID: r.ObservationID}
			lines = append(lines, strings.TrimSpace(fmt.Sprintf("%s %s %s %s %s %s", id, r.Tool, r.RuleID, at(r.Path, r.StartLine, r.EndLine), r.Severity, short(r.Message, maxMessageShown))))
		}
		head := fmt.Sprintf("%s %d건", title, len(rows))
		if len(rows) > limit {
			head += fmt.Sprintf(" 가운데 앞 %d건", limit)
		}
		f.add(head+"(id, 도구, 규칙, 위치, 심각도, 설명)", lines...)
	}
	list("먼저 볼 도구 결과", shown, report.HandedFindings)
	if len(patterns) > 0 {
		list("코드를 읽고 맞는지 정할 패턴 검사 결과", patterns, report.HandedPatterns)
	}
	list("비밀 값 검사 결과", secrets, report.HandedSecrets)
	if len(others) > 0 {
		lines = nil
		for _, r := range others[:min(len(others), maxOtherResults)] {
			lines = append(lines, strings.TrimSpace(fmt.Sprintf("%s %s %s %s %s", r.Tool, r.RuleID, at(r.Path, r.StartLine, r.EndLine), r.Severity, short(r.Message, maxMessageShown))))
		}
		if more := len(others) - maxOtherResults; more > 0 {
			lines = append(lines, fmt.Sprintf(textMoreFiles, more))
		}
		f.add(fmt.Sprintf(textOtherResults, len(others)), lines...)
	}

	var rests []*rest
	n := 0
	for _, r := range deferred {
		rests = append(rests, r)
		n += r.n
	}
	slices.SortFunc(rests, func(a, b *rest) int {
		return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.tool+a.rule, b.tool+b.rule))
	})
	lines = nil
	for _, r := range rests[:min(len(rests), maxDeferredRules)] {
		lines = append(lines, fmt.Sprintf("%s %s: %d건, 예 %s", r.tool, r.rule, r.n, strings.Join(r.examples, ", ")))
	}
	f.add(fmt.Sprintf("참고로 미뤄 둔 결과 %d건(판단하지 않아도 된다. 도구, 규칙, 수, 예)", n), lines...)
}

func (w *toolWork) structure(f *facts) {
	type measured struct {
		value int
		path  string
		line  string
	}
	var complexity, duplicates []measured
	var rules []string
	for _, t := range w.analyzers() {
		doc, vet, ok := t.observations()
		if !ok || vet != nil {
			continue
		}
		for _, o := range doc.Observations {
			if o.Location == nil || o.Suppressed {
				continue
			}
			place := at(o.Location.Path, o.Location.StartLine, o.Location.EndLine)
			switch {
			case o.Metric != nil && o.Metric.Name == jscpd.MetricDuplicate:
				other := ""
				if len(o.Related) > 0 && o.Related[0].Location != nil {
					other = " = " + at(o.Related[0].Location.Path, o.Related[0].Location.StartLine, o.Related[0].Location.EndLine)
				}
				duplicates = append(duplicates, measured{o.Metric.Value, o.Location.Path, fmt.Sprintf("%s%s (%d줄)", place, other, o.Metric.Value)})
			case o.Metric != nil:
				complexity = append(complexity, measured{o.Metric.Value, o.Location.Path, fmt.Sprintf("%s %s %d (기준 %d) %s", place, o.Metric.Name, o.Metric.Value, o.Metric.Threshold, short(o.RawMessage, 80))})
			case report.ObservationArea(report.Observation{TaskKey: t.spec.Key, Tool: doc.Analyzer.ID, RuleID: o.RuleID}) == report.AreaStructure:
				rules = append(rules, fmt.Sprintf("%s %s %s", place, o.RuleID, short(o.RawMessage, 160)))
			}
		}
	}
	list := func(title string, l []measured) {
		changed := func(m measured) int {
			if w.change.touches(m.path) {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(l, func(a, b measured) int { return cmp.Or(changed(a)-changed(b), b.value-a.value) })
		var lines []string
		for _, m := range l[:min(len(l), maxMeasured)] {
			lines = append(lines, m.line)
		}
		head := fmt.Sprintf("%s %d곳", title, len(l))
		if len(l) > maxMeasured {
			head += fmt.Sprintf(" 가운데 큰 것부터 %d곳", maxMeasured)
		}
		f.add(head, lines...)
	}
	list("복잡한 함수", complexity)
	list("중복된 코드", duplicates)
	f.add(fmt.Sprintf("의존 규칙을 어긴 곳 %d곳", len(rules)), rules[:min(len(rules), maxMeasured)]...)
	for _, t := range w.all(func(analysis.TaskSpec) bool { return true }) {
		var g gograph.Document
		if !t.artifact(gograph.MediaType, &g) {
			continue
		}
		var edges []string
		for _, e := range g.Edges {
			if e.Kind == "production" {
				edges = append(edges, e.From+" -> "+e.To)
			}
		}
		head := fmt.Sprintf("Go 패키지의 의존 %d개(%s)", len(edges), g.Module)
		if len(edges) > maxEdges {
			head += fmt.Sprintf(" 가운데 앞 %d개", maxEdges)
		}
		f.add(head, edges[:min(len(edges), maxEdges)]...)
	}
}

// goImports are the folders the Go package of each folder imports, from the
// package graphs of the attempt.
func (w *toolWork) goImports() map[string][]string {
	out := map[string][]string{}
	for _, t := range w.all(func(analysis.TaskSpec) bool { return true }) {
		var g gograph.Document
		if !t.artifact(gograph.MediaType, &g) {
			continue
		}
		dirs := map[string]string{}
		for _, n := range g.Nodes {
			dirs[n.Import] = n.Dir
		}
		for _, e := range g.Edges {
			if from, to := dirs[e.From], dirs[e.To]; e.Kind == gograph.Production && from != "" && to != "" {
				out[from] = append(out[from], to)
			}
		}
	}
	return out
}

func existingSuite(s analysis.TaskSpec) bool {
	return s.Stage == domain.StageTest || s.Stage == domain.StageStaticAnalysis && strings.HasPrefix(s.Key, "test.")
}

func testOutcome(t work) string {
	if t.result.Reason == resultdoc.ReasonSuiteFailed && t.result.UncollectedSuites > 0 {
		return fmt.Sprintf("개별 시험 결과 없이 실패한 파일 %d개", t.result.UncollectedSuites)
	}
	return whyText(t.result.Status, t.result.Reason)
}

// The breakdown describes failure rows, not additional tests or a diagnosis
// of the underlying cause. Never carry it without the matching totals.
func pytestFailurePhases(t work, d resultdoc.Document) string {
	n := t.result.PytestErrors
	if t.result.Status != domain.TaskFailed || d.Runner != "pytest" ||
		n.Setup < 0 || n.Teardown < 0 || n.Setup > d.Counts.Failed || n.Teardown > d.Counts.Failed-n.Setup {
		return ""
	}
	var parts []string
	if n.Setup > 0 {
		parts = append(parts, fmt.Sprintf("시험 준비 오류 %d건", n.Setup))
	}
	if n.Teardown > 0 {
		parts = append(parts, fmt.Sprintf("시험 정리 오류 %d건", n.Teardown))
	}
	if len(parts) == 0 {
		return ""
	}
	return "실패 기록 중 " + strings.Join(parts, ", ")
}

func testTarget(t work, phaseErrors string) string {
	line := t.spec.Key + ": " + testOutcome(t)
	if phaseErrors != "" {
		line += " · " + phaseErrors
	}
	for _, e := range t.result.Executions {
		if e.Name != "test.run" {
			continue
		}
		if dir := analysis.RelativeDir(e.Result.Command.Dir); dir != analysis.RedactedMarker {
			line += fmt.Sprintf(" · 실행 폴더 %q", dir)
		}
		break
	}
	return line
}

func (w *toolWork) appPreparation(f *facts) {
	f.add("자동 검사의 의존성 준비 결과(앱 실행 공간에서는 별도로 확인)", w.dependencies()...)
	var lines []string
	for _, t := range w.all(existingSuite) {
		var phases string
		if w.job.Revision != nil && t.result.PytestErrors != (analysis.PytestErrors{}) {
			var d resultdoc.Document
			if t.artifact(resultdoc.MediaType, &d) {
				phases = pytestFailurePhases(t, d)
			}
		}
		lines = append(lines, testTarget(t, phases))
	}
	f.add("자동 테스트 실행 결과(앱 기동은 별도로 확인)", lines...)
}

func (w *toolWork) tests(f *facts) {
	var lines []string
	var parts report.GoTestParts
	for _, t := range w.all(existingSuite) {
		var d resultdoc.Document
		hasCases := t.artifact(resultdoc.MediaType, &d)
		var counts *resultdoc.Counts
		if hasCases && (t.result.Status == domain.TaskSucceeded || t.result.Status == domain.TaskFailed ||
			report.SkippedGoTests(t.result.Status, t.result.Reason, d.Counts)) {
			counts = &d.Counts
		}
		var phases string
		if w.job.Revision != nil && counts != nil {
			phases = pytestFailurePhases(t, d)
		}
		line := testTarget(t, phases)
		if f.checks != nil {
			f.Entries["tools"] = append(f.Entries["tools"], f.checks.suite(t, counts, d.Runner, phases))
		}
		part := parts.Add(t.spec.Key, counts)
		if part > 0 {
			line += fmt.Sprintf(" (%q)", t.spec.Title)
		}
		if hasCases && (part == 0 || counts != nil) {
			line += fmt.Sprintf(". %s 통과 %d, 실패 %d, 건너뜀 %d", d.Runner, d.Counts.Passed, d.Counts.Failed, d.Counts.Skipped)
			failed := 0
			for _, c := range d.Cases {
				if c.Status != "failed" {
					continue
				}
				if failed++; failed > 20 {
					break
				}
				line += "; 실패 " + c.Name
				if c.Path != "" {
					line += " " + at(c.Path, c.Line, 0)
				}
			}
		}
		lines = append(lines, line)
	}
	if text := parts.Summary(report.Korean); text != "" {
		lines = append([]string{text}, lines...)
	}
	if w.job.Revision != nil {
		f.add("기존 시험 · 자동 검사 사본에서 관찰한 결과 (명령 번호가 있는 추가 시험과 구분)", lines...)
	} else {
		f.add("플랫폼이 돌려 본 기존 테스트(번호가 없으므로 근거로 쓰려면 다시 돌린다)", lines...)
	}
}
