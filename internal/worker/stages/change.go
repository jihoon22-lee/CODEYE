package stages

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

const (
	// nearLines is how far from a changed line a problem still belongs to
	// the change when nothing names the code around it.
	nearLines = 10
	// maxChangeItems bounds the checklist a model makes for a pull request.
	maxChangeItems = 20
	// maxToldFiles and maxToldRanges bound what the stages are told of the
	// changed files, and maxOtherResults the tool results of other files.
	maxToldFiles    = 400
	maxToldRanges   = 40
	maxOtherResults = 100
	// maxNamedLines bounds the changed lines of a file whose declarations
	// are looked up.
	maxNamedLines = 4000
)

// LimNewFilesUnlisted: the checklist of a pull request came from the
// project's saved list, and no item of it stands in a source file the pull
// request adds.
const LimNewFilesUnlisted = "checklist_without_added_files"

// change is what the pull request of a run changes and, from it, what each
// stage looks at (docs/EXECUTION.md#pull-request의-범위). The node computed
// the diff; a model decides nothing of it. A nil change is a run of no pull
// request: every stage looks at the whole scope.
type change struct {
	number int
	diff   *source.ChangeContext
	scan   *source.BaseScan
	// scanned: the controller reads the scan of the merge base.
	scanned bool
	// unavailable is why there is no diff; the files are then the ones
	// GitHub listed, each changed as a whole.
	unavailable string
	// files are the changed files; listed are the ones the stages are told
	// of, without those the repository's settings exclude. What was found in
	// an excluded file, a secret above all, is still of the pull request.
	files, listed []source.ChangedFile
	// now are the changed files the head still has, and renamed the files a
	// rename took a name from, each with the new one.
	now     map[string]source.ChangedFile
	renamed map[string]string
	places  *places
	// declared caches the names of the declarations the changed lines of a
	// file stand in.
	declared map[string]map[string]bool
}

func newChange(job analysis.Job, files *places) *change {
	pr := job.PullRequest
	if pr == nil {
		return nil
	}
	c := &change{number: pr.Number, now: map[string]source.ChangedFile{}, renamed: map[string]string{}, places: files, declared: map[string]map[string]bool{}}
	if x := job.Snapshot.Change; x.Available() {
		c.diff, c.files = x, x.Files
		c.scan, c.scanned = job.Snapshot.BaseScan, pr.RemovedScan
	} else {
		c.unavailable = source.ChangeNotRecorded
		if x != nil && x.Unavailable != "" {
			c.unavailable = x.Unavailable
		}
		for _, p := range pr.Changed {
			c.files = append(c.files, source.ChangedFile{Path: p, Status: source.ChangeModified})
		}
	}
	for _, f := range c.files {
		excludes := job.RepositorySettings.Excludes
		switch moved := f.Status == source.ChangeRenamed; {
		case !excludes(f.Path):
			c.listed = append(c.listed, f)
		case moved && !excludes(f.PreviousPath): // the scope lost a file
			c.listed = append(c.listed, source.ChangedFile{Path: f.PreviousPath, Status: source.ChangeDeleted})
		}
		if f.Status == source.ChangeDeleted {
			continue
		}
		c.now[f.Path] = f
		if f.Status == source.ChangeRenamed {
			c.renamed[f.PreviousPath] = f.Path
		}
	}
	return c
}

// touches reports a file of the head the pull request changes; every file is
// one for a run of no pull request.
func (c *change) touches(file string) bool {
	if c == nil {
		return true
	}
	_, ok := c.now[file]
	return ok
}

// names are the paths of the changed files, the ones they had before and the
// ones that are gone too.
func (c *change) names() []string {
	var out []string
	for _, f := range c.files {
		out = append(out, f.Path)
		if f.Status == source.ChangeRenamed {
			out = append(out, f.PreviousPath)
		}
	}
	return out
}

// span is a range of lines at the head.
type span struct{ first, last int }

// spans are the changed lines of a file; where lines were only removed, the
// two around the place. known is false when they cannot be told: the whole
// file is then changed.
func spans(f source.ChangedFile) (out []span, known bool) {
	if !f.HunksKnown || f.Binary {
		return nil, false
	}
	for _, h := range f.Hunks {
		if h.NewLines == 0 {
			out = append(out, span{max(h.NewStart, 1), h.NewStart + 1})
			continue
		}
		out = append(out, span{h.NewStart, h.NewStart + h.NewLines - 1})
	}
	return out, true
}

// on reports a place on changed lines, or within so many lines of one.
func (c *change) on(p guide.Place, within int) bool {
	f, ok := c.now[p.Path]
	if !ok {
		return false
	}
	l, known := spans(f)
	return !known || slices.ContainsFunc(l, func(s span) bool { return p.Start <= s.last+within && p.End >= s.first-within })
}

// near reports a place that belongs to the change: a few lines from a
// changed one, or in the declaration a changed line stands in.
func (c *change) near(p guide.Place) bool {
	if c.on(p, nearLines) {
		return true
	}
	f, ok := c.now[p.Path]
	if !ok {
		return false
	}
	lines := c.places.text(p.Path)
	name := enclosing(p.Path, lines, p.Start, p.End)
	if name == "" {
		return false
	}
	names, known := c.declared[p.Path]
	if !known {
		names = map[string]bool{}
		l, _ := spans(f)
		left := maxNamedLines
		for _, s := range l {
			for n := s.first; n <= min(s.last, len(lines)) && left > 0; n++ {
				names[enclosing(p.Path, lines, n, n)] = true
				left--
			}
		}
		c.declared[p.Path] = names
	}
	return names[name]
}

// outside reports a problem that has places, none of them near the change. A
// problem without a place is one of a checklist item, which the change chose.
// None is outside for a run of no pull request.
func (c *change) outside(problem guide.Entry) bool {
	places := problem.Strs("locations")
	return c != nil && len(places) > 0 && !slices.ContainsFunc(places, c.nearText)
}

func (c *change) nearText(place string) bool {
	p, ok := guide.ParsePlace(place)
	return ok && c.near(p)
}

// tell puts what a stage has to know of the change before its other facts.
func (c *change) tell(stage string, f *facts, before *guide.Result) {
	if c == nil {
		return
	}
	var told facts
	told.add(fmt.Sprintf(textChangeHead, c.number), changeRules[domain.Stage(stage)]...)
	var lines []string
	for _, x := range c.listed[:min(len(c.listed), maxToldFiles)] {
		lines = append(lines, jsonLine(toldFile(x)))
	}
	total := len(c.listed)
	if c.diff != nil {
		total += c.diff.FilesTotal - len(c.files) // those the diff does not list
	}
	if more := total - min(len(c.listed), maxToldFiles); more > 0 {
		lines = append(lines, fmt.Sprintf(textMoreFiles, more))
	}
	if total == 0 {
		lines = append(lines, textNoFileInScope)
	}
	told.add(fmt.Sprintf(textChangedFiles, total), lines...)
	if domain.Stage(stage) == domain.StageSummary {
		if ids := c.outsiders(before); len(ids) > 0 {
			told.add(fmt.Sprintf(textOutside, len(ids)), strings.Join(ids, ", "))
		}
	}
	f.Sections = append(told.Sections, f.Sections...)
}

func toldFile(f source.ChangedFile) map[string]any {
	out := map[string]any{"path": f.Path, "status": f.Status}
	if f.PreviousPath != "" {
		out["previous_path"] = f.PreviousPath
	}
	if f.Status == source.ChangeDeleted {
		return out // the head has no line of it
	}
	if !f.HunksKnown || f.Binary {
		out["whole_file"] = true
		return out
	}
	var lines []string
	var removed []int
	for _, h := range f.Hunks[:min(len(f.Hunks), maxToldRanges)] {
		switch {
		case h.NewLines == 0:
			removed = append(removed, h.NewStart)
		case h.NewLines == 1:
			lines = append(lines, fmt.Sprint(h.NewStart))
		default:
			lines = append(lines, fmt.Sprintf("%d-%d", h.NewStart, h.NewStart+h.NewLines-1))
		}
	}
	if len(lines) > 0 {
		out["lines"] = lines
	}
	if len(removed) > 0 {
		out["removed_at"] = removed
	}
	if more := len(f.Hunks) - maxToldRanges; more > 0 {
		out["more_ranges"] = more
	}
	return out
}

// outsiders are the ids of the earlier stages' problems outside the change.
func (c *change) outsiders(before *guide.Result) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(before.Stages)) {
		for _, p := range before.List(id + "." + listProblems) {
			if c.outside(p) {
				out = append(out, p.Str("id"))
			}
		}
	}
	return out
}

// pick is the checklist of a pull request's analysis: the saved items in a
// changed file or in one that uses a changed file, at the place the head has
// them. Without any, saved or not, the model makes a short one.
func (c *change) pick(k *kept, graph map[string][]string) *kept {
	out := &kept{start: guide.Start{List: listItems, Most: maxChangeItems}}
	if k == nil {
		return out
	}
	out.saved, out.start.Refuse, out.out = k.saved, k.start.Refuse, k.out
	uses := newImports(c.names(), graph)
	for _, i := range k.saved.Items {
		p, placed := guide.ParsePlace(i.Location)
		if _, refused := k.start.Refuse[i.ID]; refused || !placed || i.Missing != "" {
			continue
		}
		if now, moved := c.renamed[p.Path]; moved {
			p.Path = now
		}
		lines, there := c.places.Lines(p.Path)
		if !there || lines == 0 || !c.touches(p.Path) && !uses.use(p.Path, c.places.text(p.Path)) {
			continue
		}
		out.ids = append(out.ids, i.ID)
		out.start.Entries = append(out.start.Entries, guide.Entry{"id": i.ID, "kind": i.Kind, "name": i.Name, "how_to_check": i.HowToCheck,
			"location": at(p.Path, min(p.Start, lines), min(p.End, lines))})
	}
	return out
}

// unlisted reports a source file the pull request adds that no item of a
// checklist stands in.
func (c *change) unlisted(items []guide.Entry) bool {
	in := map[string]bool{}
	for _, i := range items {
		if p, ok := guide.ParsePlace(i.Str("location")); ok {
			in[p.Path] = true
		}
	}
	return slices.ContainsFunc(c.listed, func(f source.ChangedFile) bool {
		return f.Status == source.ChangeAdded && languageForms[strings.ToLower(path.Ext(f.Path))] != "" && !in[f.Path]
	})
}

var pathWord = regexp.MustCompile(`[\w@+.-]+(?:/[\w@+.-]+)*/?`)

// concerns reports a promise the change is about: one whose lines of a
// document changed, one a changed source file makes itself, or one that names
// a changed file or its folder.
func (c *change) concerns(promise guide.Entry) bool {
	said := promise.Str("text")
	if p, ok := guide.ParsePlace(promise.Str("location")); ok {
		if c.on(p, 0) || c.touches(p.Path) && languageForms[strings.ToLower(path.Ext(p.Path))] != "" {
			return true
		}
		if lines := c.places.text(p.Path); p.Start >= 1 && p.Start <= len(lines) {
			said += "\n" + strings.Join(lines[p.Start-1:min(max(p.End, p.Start), len(lines))], "\n")
		}
	}
	names := c.names()
	return slices.ContainsFunc(pathWord.FindAllString(said, -1), func(word string) bool {
		return slices.ContainsFunc(names, func(name string) bool { return namesFile(word, name) })
	})
}

// namesFile reports a word of a text that names a file: its path or the end of
// it, a folder it is in, or its module written with dots.
func namesFile(word, file string) bool {
	folder := strings.HasSuffix(word, "/")
	word = strings.TrimPrefix(path.Clean(strings.TrimRight(word, ".")), "../")
	slash, dot := strings.Contains(word, "/"), strings.Contains(strings.Trim(word, "."), ".")
	switch {
	case !slash && !dot && !folder || word == "." || word == "/":
		return false
	case file == word || strings.HasSuffix(file, "/"+word):
		return true
	case (slash || folder) && strings.HasPrefix(file, word+"/"):
		return true
	case slash:
		return false
	}
	module := moduleOf(file)
	dotted := strings.ReplaceAll(word, ".", "/")
	return module != file && (module == dotted || strings.HasSuffix(module, "/"+dotted))
}

// before is the earlier results as one stage works through them: the
// conformance stage goes through the promises the change concerns.
func (c *change) before(stage string, r *guide.Result) *guide.Result {
	id := string(domain.StageDocuments)
	docs := r.Stages[id]
	if c == nil || domain.Stage(stage) != domain.StageConformance || docs == nil {
		return r
	}
	out, narrowed := *r, *docs
	narrowed.Lists = maps.Clone(docs.Lists)
	narrowed.Lists["promises"] = c.promises(docs.Lists["promises"])
	out.Stages = maps.Clone(r.Stages)
	out.Stages[id] = &narrowed
	return &out
}

func (c *change) promises(l []guide.Entry) []guide.Entry {
	return slices.DeleteFunc(slices.Clone(l), func(e guide.Entry) bool { return !c.concerns(e) })
}

// nothing is why a stage has nothing to look at in this pull request, "" when
// it has.
func (c *change) nothing(stage string, before *guide.Result) string {
	if c == nil {
		return ""
	}
	settled := func(id domain.Stage) bool {
		s := before.Stages[string(id)]
		return s != nil && (s.Status == guide.StatusDone || s.Status == guide.StatusNotApplicable)
	}
	switch domain.Stage(stage) {
	case domain.StageTest, domain.StageCodeReview, domain.StageApp, domain.StageLoad:
		if settled(domain.StageChecklist) && len(before.List("checklist.items")) == 0 {
			return textNothingItems
		}
	case domain.StageConformance:
		if all := before.List("documents.promises"); len(all) > 0 && len(c.promises(all)) == 0 {
			return textNothingPromises
		}
	}
	return ""
}

// clean reports a static analysis whose tools ran and found nothing in the
// changed files: there is nothing to judge, and the tools the platform ran are
// what the stage did.
func (c *change) clean(stage string, f facts) bool {
	return c != nil && domain.Stage(stage) == domain.StageStaticAnalysis && len(f.Order) == 0 &&
		slices.ContainsFunc(f.Entries["tools"], func(e guide.Entry) bool { return e.Str("result") == "ran" })
}

// record is what the record of a stage says of the change: the diff the
// stage was handed and which of its problems belong to it.
func (c *change) record(stage string, result *guide.StageResult) *stagedoc.Change {
	if c == nil {
		return nil
	}
	out := &stagedoc.Change{Unavailable: c.unavailable, Files: len(c.files), Told: min(len(c.listed), maxToldFiles), Limitations: []string{}, Near: []string{}}
	if d := c.diff; d != nil {
		out.MergeBase, out.DiffSHA256, out.Files, out.Added, out.Removed = d.MergeBase, d.Digest, d.FilesTotal, d.Added, d.Removed
		for _, l := range d.Limitations {
			if l != source.ChangeRemovedNotKept { // no stage is handed removed lines
				out.Limitations = append(out.Limitations, l)
			}
		}
		if c.scanned {
			out.BaseScan = sourceview.BaseScanOf(d, c.scan)
		}
	}
	if result == nil {
		return out
	}
	for _, p := range result.Lists[listProblems] {
		for _, place := range p.Strs("locations") {
			if c.nearText(place) && !slices.Contains(out.Near, place) {
				out.Near = append(out.Near, place)
			}
		}
	}
	if domain.Stage(stage) == domain.StageDocuments {
		out.Promises = []string{}
		for _, e := range c.promises(result.Lists["promises"]) {
			out.Promises = append(out.Promises, e.Str("id"))
		}
	}
	return out
}
