package report

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Pull-request focus (docs/REPORT.md#pull-request-보고서, builder 9): a run of a
// pull request analyzes the whole snapshot, and the report says how much of
// the pull request the review saw and which findings and tool diagnostics
// lie in its changes, apart from the pre-existing ones elsewhere. The
// section is computed from the run's pin and the report's own findings,
// observations and review records; it changes no count, status or verdict.

// PullRequestSince is the first builder version that writes the section.
const PullRequestSince = 9

// Where a finding or tool diagnostic lies relative to the pull request
// (PullRequestItem.Scope and the PullRequestCounts fields).
const (
	// ScopeChangedLines: on a line the pull request adds or changes.
	ScopeChangedLines = "changed_lines"
	// ScopeChangedFile: in a changed file whose changed lines GitHub did not
	// list (a diff too large to show): counted in the changes at file level.
	ScopeChangedFile = "changed_file"
	// ScopeChangedFileOtherLines: in a changed file, outside its changed
	// lines (pre-existing).
	ScopeChangedFileOtherLines = "changed_file_other_lines"
	// ScopeElsewhere: in a file the pull request does not change.
	ScopeElsewhere = "elsewhere"
)

// Line bases of the section: every listed changed file has its changed
// lines, none has, or some have.
const (
	LineBasisLines = "lines"
	LineBasisFiles = "files"
	LineBasisMixed = "mixed"
)

// Note of a pull-request report: the changed files were reviewed first and
// the rest of the repository was not necessarily reviewed at the same depth.
const NotePullRequestFocus = "pull_request_focus"

// NotePullRequestChange of an analysis by stages: the stages looked only at
// what the change concerns.
const NotePullRequestChange = "pull_request_change_only"

// PullRequestSection is the report's pull-request block.
type PullRequestSection struct {
	Number         int    `json:"number"`
	URL            string `json:"url"`
	Title          string `json:"title"`
	Repository     string `json:"repository"`
	HeadRepository string `json:"head_repository"`
	BaseRef        string `json:"base_ref"`
	HeadRef        string `json:"head_ref"`
	BaseSHA        string `json:"base_sha"`
	HeadSHA        string `json:"head_sha"`
	ResolvedAt     string `json:"resolved_at"`
	// HeadAnalyzed: the snapshot's commit is the pinned head.
	HeadAnalyzed bool `json:"head_analyzed"`
	// ChangedFiles is the pull request's own count; FilesListed what GitHub
	// listed (FilesTruncated when fewer).
	ChangedFiles      int               `json:"changed_files"`
	FilesListed       int               `json:"files_listed"`
	FilesTruncated    bool              `json:"files_truncated"`
	FilesRemoved      int               `json:"files_removed"`
	LineBasis         string            `json:"line_basis"`
	FilesWithoutLines int               `json:"files_without_lines"`
	Review            PullRequestReview `json:"review"`
	Findings          PullRequestCounts `json:"findings"`
	Observations      PullRequestCounts `json:"observations"`
	// Items are the findings and tool diagnostics in the changes (changed
	// lines, or changed files without line information), findings first.
	Items []PullRequestItem `json:"items"`
	// Change is what the AI review saw of the change itself (builder
	// ChangeScopeSince on; docs/REPORT.md#변경-범위).
	Change *PullRequestChange `json:"change,omitempty"`
}

// Relations of a finding to a pull request's change (Finding.ChangeRelation).
const (
	// RelationOnChangedLines: on a line the pull request adds or changes, or
	// citing lines it removed.
	RelationOnChangedLines = "on_changed_lines"
	// RelationInChangedFile: in a file the pull request changes, on other
	// lines or where the changed lines are not known.
	RelationInChangedFile = "in_changed_file"
	// RelationOutsideChange: in a file the pull request does not change.
	RelationOutsideChange = "outside_change"
)

// EvidenceRemoved is the kind of a finding's removed-code evidence.
const EvidenceRemoved = "removed"

// changeRelationOf is the relation of a finding in the given scope (the
// rule Build applies; rules.changeRelation).
func changeRelationOf(scope string) string {
	switch scope {
	case ScopeChangedLines:
		return RelationOnChangedLines
	case ScopeChangedFile, ScopeChangedFileOtherLines:
		return RelationInChangedFile
	}
	return RelationOutsideChange
}

// relationRank orders relations: the first is the closest to the change.
func relationRank(rel string) int {
	switch rel {
	case RelationOnChangedLines:
		return 0
	case RelationInChangedFile:
		return 1
	case RelationOutsideChange:
		return 2
	}
	return 3
}

// States of PullRequestChange.
const (
	// ChangeComputed: the node computed the change from the merge base.
	ChangeComputed = "computed"
	// ChangeUnavailable: the node could not (Unavailable names why); the
	// review saw no change content.
	ChangeUnavailable = "unavailable"
	// ChangeNotRecorded: no accepted review record states a change context
	// (a node that predates it, or no AI review request).
	ChangeNotRecorded = "not_recorded"
)

// PullRequestChange is what the AI review saw of a pull request's change,
// from the change contexts its accepted review records state.
type PullRequestChange struct {
	State       string `json:"state"`
	Unavailable string `json:"unavailable,omitempty"`
	// MergeBase and DiffSHA256 identify the diff (state computed).
	MergeBase    string `json:"merge_base,omitempty"`
	DiffSHA256   string `json:"diff_sha256,omitempty"`
	FilesChanged int    `json:"files_changed"`
	LinesAdded   int    `json:"lines_added"`
	LinesRemoved int    `json:"lines_removed"`
	// Level is the least change context a review request carried (full, map,
	// files, counts or none); FilesListed the most files one listed.
	Level       string `json:"level,omitempty"`
	FilesListed int    `json:"files_listed"`
	// Description is whether the requests carried the title and description
	// (sent, truncated, withheld or none).
	Description string `json:"description,omitempty"`
	// RemovedBlocks counts the blocks of removed lines the requests carried.
	RemovedBlocks int `json:"removed_blocks"`
	// Limitations are the records' change limitations, sorted.
	Limitations []string `json:"limitations"`
	// BaseScan is the secrets scan of the merge-base text the records state
	// (A116: counts only, the same in every record of the run); absent when
	// none does (a node or controller that predates it).
	BaseScan *record.BaseScanRef `json:"base_scan,omitempty"`
}

// changeLimitations are the record limitations about the change context.
var changeLimitations = map[string]bool{record.LimChangeUnavailable: true, record.LimChangeTrimmed: true, record.LimChangeOmitted: true,
	record.LimRemovedWithheld: true, record.LimDescriptionWithheld: true, record.LimRemovedPatternScreened: true, record.LimRemovedSecretScanned: true,
	// What the node could not keep of the diff (internal/worker/source).
	"change_files_truncated": true, "change_hunks_not_computed": true, "change_removed_lines_not_kept": true}

// pullRequestChange joins the change contexts of the accepted review
// records: the least level and the most files any request carried, the
// description state that says the most, the distinct removed blocks and the
// change limitations.
func pullRequestChange(recs []*record.Record) *PullRequestChange {
	c := &PullRequestChange{State: ChangeNotRecorded, Limitations: []string{}}
	blocks := map[record.RemovedBlock]bool{}
	patternOnly := false
	descRank := map[string]int{"": 0, record.DescriptionNone: 1, record.DescriptionSent: 2, record.DescriptionTruncated: 3, record.DescriptionWithheld: 4}
	for _, rec := range recs {
		ref := rec.ChangeContext
		if ref == nil {
			continue
		}
		for _, l := range rec.Limitations {
			if l == record.LimRemovedWithheld && len(ref.RemovedWithheld) > 0 {
				// The reasons: removed_lines_withheld:<reason>.
				for _, why := range ref.RemovedWithheld {
					if x := l + ":" + why; !slices.Contains(c.Limitations, x) {
						c.Limitations = append(c.Limitations, x)
					}
				}
				continue
			}
			if changeLimitations[l] && !slices.Contains(c.Limitations, l) {
				c.Limitations = append(c.Limitations, l)
			}
		}
		if ref.Unavailable != "" {
			if c.State != ChangeComputed {
				c.State, c.Unavailable = ChangeUnavailable, ref.Unavailable
			}
			continue
		}
		if c.State != ChangeComputed {
			*c = PullRequestChange{State: ChangeComputed, MergeBase: ref.MergeBase, DiffSHA256: ref.Digest, FilesChanged: ref.Files, LinesAdded: ref.Added, LinesRemoved: ref.Removed,
				Level: ref.Level, Limitations: c.Limitations}
		}
		if c.BaseScan == nil && ref.BaseScan != nil {
			b := *ref.BaseScan
			b.NotScannedReasons = slices.Clone(b.NotScannedReasons)
			b.FlaggedFiles = nil
			for _, f := range ref.BaseScan.FlaggedFiles {
				b.FlaggedFiles = append(b.FlaggedFiles, record.BaseScanFlag{Path: f.Path, Rules: slices.Clone(f.Rules)})
			}
			c.BaseScan = &b
		}
		if len(ref.RemovedBlocks) > 0 && !slices.Contains(rec.Limitations, record.LimRemovedSecretScanned) {
			// A record that sent removed lines no secrets analyzer scanned
			// (an older node's): the run cannot say they all were.
			patternOnly = true
		}
		if record.ChangeLevelRank(ref.Level) > record.ChangeLevelRank(c.Level) {
			c.Level = ref.Level
		}
		c.FilesListed = max(c.FilesListed, ref.FilesListed)
		if descRank[ref.Description] > descRank[c.Description] {
			c.Description = ref.Description
		}
		for _, b := range ref.RemovedBlocks {
			blocks[b] = true
		}
	}
	c.RemovedBlocks = len(blocks)
	if patternOnly {
		c.Limitations = slices.DeleteFunc(c.Limitations, func(l string) bool { return l == record.LimRemovedSecretScanned })
	}
	sort.Strings(c.Limitations)
	return c
}

// stagesChange is the change block of an analysis by stages: every stage is
// handed the files and the lines that changed, never a removed line or what
// the pull request says of itself. Its unavailable state is a run whose
// stages took the listed files as changed whole.
func stagesChange(ref *stagedoc.Change) *PullRequestChange {
	c := &PullRequestChange{State: ChangeNotRecorded, Limitations: []string{}}
	switch {
	case ref == nil:
	case ref.Unavailable != "":
		c.State, c.Unavailable = ChangeUnavailable, ref.Unavailable
	default:
		c.State, c.MergeBase, c.DiffSHA256, c.FilesChanged, c.LinesAdded, c.LinesRemoved = ChangeComputed, ref.MergeBase, ref.DiffSHA256, ref.Files, ref.Added, ref.Removed
		c.FilesListed, c.Level, c.Description, c.BaseScan = ref.Told, record.ChangeLevelMap, record.DescriptionNone, ref.BaseScan
		c.Limitations = append(c.Limitations, ref.Limitations...)
		slices.Sort(c.Limitations)
		if slices.Contains(c.Limitations, source.ChangeHunksNotComputed) {
			c.Level = record.ChangeLevelFiles
		}
	}
	return c
}

// validPullRequestChange checks the shape of a stored change block.
func validPullRequestChange(c PullRequestChange) bool {
	counts := c.FilesChanged >= 0 && c.LinesAdded >= 0 && c.LinesRemoved >= 0 && c.FilesListed >= 0 && c.RemovedBlocks >= 0 && c.FilesListed <= c.FilesChanged
	if c.Limitations == nil || !slices.IsSorted(c.Limitations) {
		return false
	}
	for _, l := range c.Limitations {
		if !codePattern.MatchString(l) {
			return false
		}
	}
	if c.BaseScan != nil && (c.State != ChangeComputed || !c.BaseScan.Valid()) {
		return false
	}
	switch c.State {
	case ChangeComputed:
		return counts && domain.ValidObjectID(c.MergeBase) && hex64.MatchString(c.DiffSHA256) && c.Unavailable == "" && record.ChangeLevelRank(c.Level) >= 0 &&
			slices.Contains([]string{record.DescriptionSent, record.DescriptionTruncated, record.DescriptionNone, record.DescriptionWithheld}, c.Description)
	case ChangeUnavailable:
		return codePattern.MatchString(c.Unavailable) && c.MergeBase == "" && c.DiffSHA256 == "" && c.Level == "" && c.Description == "" &&
			c.FilesChanged == 0 && c.LinesAdded == 0 && c.LinesRemoved == 0 && c.FilesListed == 0 && c.RemovedBlocks == 0
	case ChangeNotRecorded:
		return c.Unavailable == "" && c.MergeBase == "" && c.DiffSHA256 == "" && c.Level == "" && c.Description == "" &&
			c.FilesChanged == 0 && c.LinesAdded == 0 && c.LinesRemoved == 0 && c.FilesListed == 0 && c.RemovedBlocks == 0
	}
	return false
}

// validRemovedLines checks the place of removed-code evidence.
func validRemovedLines(x RemovedLines) bool {
	return domain.ValidateEvidencePath(x.Path) == nil && x.StartLine >= 1 && x.EndLine >= x.StartLine && hex64.MatchString(x.DiffSHA256)
}

// validateChangeRelation checks a finding's relation and removed-code
// evidence against the report's builder: both from ChangeScopeSince on,
// the relation exactly on a pull-request report's findings.
func validateChangeRelation(r Report, f Finding) error {
	since := builderAtLeast(r.Builder.Version, ChangeScopeSince)
	if !since && slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.Kind == EvidenceRemoved }) {
		return invalidf("finding %s has removed evidence before builder %d", f.ID, ChangeScopeSince)
	}
	want := since && r.PullRequest != nil
	if want != (f.ChangeRelation != "") || (want && relationRank(f.ChangeRelation) > 2) {
		return invalidf("finding %s change relation is invalid", f.ID)
	}
	// Each folded finding has its own relation; the finding's is the
	// strongest of them and its own, and names the folded finding that gave
	// it when its own place did not.
	from := f.ChangeRelationFrom == ""
	for _, m := range f.MergedFindings {
		if want != (m.ChangeRelation != "") || (want && (relationRank(m.ChangeRelation) > 2 || relationRank(m.ChangeRelation) < relationRank(f.ChangeRelation))) {
			return invalidf("finding %s: merged finding %s change relation is invalid", f.ID, m.ID)
		}
		if m.ID == f.ChangeRelationFrom && m.ChangeRelation == f.ChangeRelation {
			from = true
		}
	}
	if !from || (!want && f.ChangeRelationFrom != "") {
		return invalidf("finding %s change relation source is invalid", f.ID)
	}
	return nil
}

// citesRemoved reports a finding that cites lines the pull request removed.
func citesRemoved(f Finding) bool {
	return slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.Kind == EvidenceRemoved })
}

// PullRequestReview says how much of the pull request the model saw.
type PullRequestReview struct {
	// Reviewable are the listed changed files that exist at the head.
	Reviewable int `json:"reviewable"`
	// InSnapshot are those the snapshot holds as readable files (the rest
	// are excluded by the snapshot rules: secrets, generated or cache
	// directories, links).
	InSnapshot int `json:"in_snapshot"`
	// SentToModel are those a model review record shows were sent; null
	// when the run planned no model review.
	SentToModel *int `json:"sent_to_model"`
	// NotSent lists the reviewable changed files the model did not see
	// (empty when SentToModel is null), at most 50.
	NotSent      []string `json:"not_sent"`
	NotSentTotal int      `json:"not_sent_total"`
}

// PullRequestCounts counts items by scope.
type PullRequestCounts struct {
	ChangedLines          int `json:"changed_lines"`
	ChangedFile           int `json:"changed_file"`
	ChangedFileOtherLines int `json:"changed_file_other_lines"`
	Elsewhere             int `json:"elsewhere"`
}

// InChanges is the count in the pull request's changes.
func (c PullRequestCounts) InChanges() int { return c.ChangedLines + c.ChangedFile }

// PreExisting is the count outside them.
func (c PullRequestCounts) PreExisting() int { return c.ChangedFileOtherLines + c.Elsewhere }

func (c *PullRequestCounts) add(scope string) {
	switch scope {
	case ScopeChangedLines:
		c.ChangedLines++
	case ScopeChangedFile:
		c.ChangedFile++
	case ScopeChangedFileOtherLines:
		c.ChangedFileOtherLines++
	default:
		c.Elsewhere++
	}
}

// PullRequestItem is one finding or tool diagnostic in the changes.
type PullRequestItem struct {
	Kind  string `json:"kind"` // finding | observation
	ID    string `json:"id"`
	Scope string `json:"scope"`
	Path  string `json:"path"`
	Line  int    `json:"line"`
}

const maxNotSentListed = 50

// changeIndex answers where a location lies.
type changeIndex map[string]domain.PullRequestFile

func (x changeIndex) scope(path string, start, end int) string {
	f, ok := x[path]
	if !ok || !f.Reviewable() {
		return ScopeElsewhere
	}
	if !f.LinesKnown {
		return ScopeChangedFile
	}
	if end < start {
		end = start
	}
	for _, r := range f.Lines {
		if start <= r[1] && end >= r[0] {
			return ScopeChangedLines
		}
	}
	return ScopeChangedFileOtherLines
}

// rank orders scopes: the first is the most specific.
func scopeRank(s string) int {
	switch s {
	case ScopeChangedLines:
		return 0
	case ScopeChangedFile:
		return 1
	case ScopeChangedFileOtherLines:
		return 2
	}
	return 3
}

// pullRequestSection builds the section of a pull-request run (nil
// otherwise). sent are the snapshot paths the model review records show as
// sent, reviewRan whether the run sent the model a request (modelRequested).
//
// change is what the review records state of the change (pullRequestChange);
// with it, each finding gets its relation to the change, and a finding that
// cites lines the pull request removed is on its changed lines.
func pullRequestSection(r *Report, pin *domain.PullRequest, inSnapshot map[string]string, sent map[string]bool, reviewRan bool, change *PullRequestChange) *PullRequestSection {
	if pin == nil {
		return nil
	}
	s := &PullRequestSection{Number: pin.Number, URL: pin.URL, Title: pin.Title, Repository: pin.Host + "/" + pin.Repository, HeadRepository: pin.HeadRepository,
		BaseRef: pin.BaseRef, HeadRef: pin.HeadRef, BaseSHA: pin.BaseSHA, HeadSHA: pin.HeadSHA, ResolvedAt: pin.ResolvedAt.UTC().Format(time.RFC3339),
		HeadAnalyzed: r.Inputs.CommitSHA != nil && *r.Inputs.CommitSHA == pin.HeadSHA,
		ChangedFiles: pin.ChangedFiles, FilesListed: len(pin.Files), FilesTruncated: pin.FilesTruncated, Items: []PullRequestItem{}}
	idx := changeIndex{}
	withLines := 0
	var notSent []string
	for _, f := range pin.Files {
		idx[f.Path] = f
		if !f.Reviewable() {
			s.FilesRemoved++
			continue
		}
		if f.LinesKnown {
			withLines++
		} else {
			s.FilesWithoutLines++
		}
		s.Review.Reviewable++
		if _, ok := inSnapshot[f.Path]; ok {
			s.Review.InSnapshot++
		}
		if reviewRan && !sent[f.Path] {
			notSent = append(notSent, f.Path)
		}
	}
	switch {
	case s.FilesWithoutLines == 0:
		s.LineBasis = LineBasisLines
	case withLines == 0:
		s.LineBasis = LineBasisFiles
	default:
		s.LineBasis = LineBasisMixed
	}
	s.Review.NotSent = []string{}
	if reviewRan {
		n := s.Review.Reviewable - len(notSent)
		s.Review.SentToModel = &n
		sort.Strings(notSent)
		s.Review.NotSentTotal = len(notSent)
		s.Review.NotSent = append(s.Review.NotSent, notSent[:min(len(notSent), maxNotSentListed)]...)
	}
	s.Change = change
	for i, f := range r.Findings {
		best, path, line := ScopeElsewhere, "", 0
		for _, l := range f.Locations {
			if sc := idx.scope(l.Path, l.StartLine, l.EndLine); path == "" || scopeRank(sc) < scopeRank(best) {
				best, path, line = sc, l.Path, l.StartLine
			}
		}
		if change != nil && citesRemoved(f) {
			// Removed lines are changed lines; the place stays the finding's
			// own current code.
			best = ScopeChangedLines
		}
		if change != nil {
			// The folded findings keep their own relation; the one that stays
			// takes the strongest, and its place, naming the folded finding
			// that gave it.
			from := ""
			merged := slices.Clone(f.MergedFindings)
			for k, m := range merged {
				mbest, mpath, mline := ScopeElsewhere, "", 0
				for _, e := range m.Evidence {
					if e.Location == nil {
						continue
					}
					if sc := idx.scope(e.Location.Path, e.Location.StartLine, e.Location.EndLine); mpath == "" || scopeRank(sc) < scopeRank(mbest) {
						mbest, mpath, mline = sc, e.Location.Path, e.Location.StartLine
					}
				}
				merged[k].ChangeRelation = changeRelationOf(mbest)
				if relationRank(changeRelationOf(mbest)) < relationRank(changeRelationOf(best)) {
					best, path, line, from = mbest, mpath, mline, m.ID
				}
			}
			if merged != nil {
				r.Findings[i].MergedFindings = merged
			}
			r.Findings[i].ChangeRelation = changeRelationOf(best)
			r.Findings[i].ChangeRelationFrom = from
		}
		s.Findings.add(best)
		if best == ScopeChangedLines || best == ScopeChangedFile {
			s.Items = append(s.Items, PullRequestItem{Kind: "finding", ID: f.ID, Scope: best, Path: path, Line: line})
		}
	}
	for _, o := range r.Observations {
		if o.Metric != nil || o.Suppressed {
			continue
		}
		sc := ScopeElsewhere
		path, line := "", 0
		if o.Location != nil {
			sc, path, line = idx.scope(o.Location.Path, o.Location.StartLine, o.Location.EndLine), o.Location.Path, o.Location.StartLine
		}
		s.Observations.add(sc)
		if sc == ScopeChangedLines || sc == ScopeChangedFile {
			s.Items = append(s.Items, PullRequestItem{Kind: "observation", ID: o.ID, Scope: sc, Path: path, Line: line})
		}
	}
	return s
}

// validPullRequestSection checks the section's own consistency; at build
// time also that each finding's relation is the one the rules give its
// scope.
func validPullRequestSection(r Report, x *rules) error {
	s := r.PullRequest
	if s == nil {
		return nil
	}
	since := builderAtLeast(r.Builder.Version, ChangeScopeSince)
	if since != (s.Change != nil) || (s.Change != nil && !validPullRequestChange(*s.Change)) {
		return invalidf("pull_request change is invalid")
	}
	if x.built() && since {
		if err := validChangeRelations(r, x); err != nil {
			return err
		}
	}
	switch {
	case s.Number < 1 || !domain.ValidObjectID(s.BaseSHA) || !domain.ValidObjectID(s.HeadSHA) || s.Items == nil || s.Review.NotSent == nil:
		return invalidf("pull_request section is invalid")
	case s.LineBasis != LineBasisLines && s.LineBasis != LineBasisFiles && s.LineBasis != LineBasisMixed:
		return invalidf("pull_request line basis is invalid")
	case s.FilesListed != s.FilesRemoved+s.Review.Reviewable || s.Review.InSnapshot > s.Review.Reviewable:
		return invalidf("pull_request file counts are inconsistent")
	case s.Review.SentToModel != nil && (*s.Review.SentToModel < 0 || *s.Review.SentToModel+s.Review.NotSentTotal != s.Review.Reviewable):
		return invalidf("pull_request review counts are inconsistent")
	}
	findings, observations := 0, 0
	for _, o := range r.Observations {
		if o.Metric == nil && !o.Suppressed {
			observations++
		}
	}
	findings = len(r.Findings)
	f, o := s.Findings, s.Observations
	if f.InChanges()+f.PreExisting() != findings || o.InChanges()+o.PreExisting() != observations || len(s.Items) != f.InChanges()+o.InChanges() {
		return invalidf("pull_request item counts are inconsistent")
	}
	return nil
}

// pullRequestParas are the overview sentences of a pull-request report:
// which pull request and commits, how many changed files the model saw, the
// line basis and the counts in and outside the changes. Nothing for any
// other report.
func pullRequestParas(r Report, l Locale) []string {
	s := r.PullRequest
	if s == nil {
		return nil
	}
	if r.Analysis != nil {
		return stagedPullRequestParas(r, l)
	}
	out := []string{pullRequestLead(s, l)}
	if !s.HeadAnalyzed {
		out = append(out, tf(l, "pr.head_differs", short(s.HeadSHA)))
	}
	if s.Review.SentToModel != nil {
		out = append(out, tf(l, "pr.files", s.Review.Reviewable, *s.Review.SentToModel))
	} else {
		out = append(out, tf(l, "pr.files_no_model", s.Review.Reviewable))
	}
	if s.FilesRemoved > 0 {
		out = append(out, tf(l, "pr.files_removed", s.FilesRemoved))
	}
	if n := s.Review.Reviewable - s.Review.InSnapshot; n > 0 {
		out = append(out, tf(l, "pr.files_missing", n))
	}
	if s.FilesTruncated {
		out = append(out, tf(l, "pr.truncated", s.ChangedFiles, s.FilesListed))
	}
	switch s.LineBasis {
	case LineBasisLines:
		out = append(out, l.Label("pr.basis_lines"))
	case LineBasisMixed:
		out = append(out, tf(l, "pr.basis_mixed", s.FilesWithoutLines))
	default:
		out = append(out, l.Label("pr.basis_files"))
	}
	out = append(out, tf(l, "pr.counts", s.Findings.InChanges(), s.Observations.InChanges(), s.Findings.PreExisting(), s.Observations.PreExisting()))
	out = append(out, changeParas(s.Change, l)...)
	return append(out, l.Label("pr.depth"))
}

// pullRequestLead names the pull request and the commits.
func pullRequestLead(s *PullRequestSection, l Locale) string {
	repo := strings.TrimPrefix(s.Repository, "github.com/")
	if s.HeadRepository != "" && !strings.EqualFold(s.HeadRepository, repo) {
		return tf(l, "pr.lead_fork", s.Number, repo, s.HeadRepository, s.HeadRef, s.BaseRef, short(s.HeadSHA), short(s.BaseSHA))
	}
	return tf(l, "pr.lead", s.Number, repo, s.HeadRef, s.BaseRef, short(s.HeadSHA), short(s.BaseSHA))
}

// stagedPullRequestLead opens the analysis of a pull request: which one, and
// what of it the stages looked at.
func stagedPullRequestLead(r Report, l Locale) []string {
	s := r.PullRequest
	out := []string{pullRequestLead(s, l)}
	switch c := s.Change; {
	case c == nil || c.State == ChangeNotRecorded:
		out = append(out, l.Label("pr.stages_not_recorded"))
	case c.State == ChangeUnavailable:
		out = append(out, tf(l, "pr.stages_whole_files", lab(l, "pr.unavailable", c.Unavailable), s.Review.Reviewable))
	default:
		out = append(out, tf(l, "pr.stages_change", short(c.MergeBase), c.FilesChanged, c.LinesAdded, c.LinesRemoved))
	}
	return out
}

// stagedPullRequestParas are the overview sentences of an analysis by stages
// of a pull request.
func stagedPullRequestParas(r Report, l Locale) []string {
	s := r.PullRequest
	out := stagedPullRequestLead(r, l)
	if !s.HeadAnalyzed {
		out = append(out, tf(l, "pr.head_differs", short(s.HeadSHA)))
	}
	if c := s.Change; c != nil && c.FilesChanged > c.FilesListed {
		out = append(out, tf(l, "pr.stages_files_left", c.FilesChanged-c.FilesListed))
	}
	if s.FilesRemoved > 0 {
		out = append(out, tf(l, "pr.stages_files_removed", s.FilesRemoved))
	}
	if n := s.Review.Reviewable - s.Review.InSnapshot; n > 0 {
		out = append(out, tf(l, "pr.files_missing", n))
	}
	inside, outside := r.Analysis.problems()
	out = append(out, tf(l, "pr.stages_counts", inside, outside, s.Observations.InChanges(), s.Observations.PreExisting()))
	if c := s.Change; c != nil {
		if b := c.BaseScan; b != nil && b.Files > 0 {
			out = append(out, tf(l, "pr.stages_base_scan", b.Files, b.Clean, b.Flagged, b.Findings, b.NotScanned))
			out = append(out, baseScanDetails(b, l)...)
		}
		out = append(out, changeLimits(c, l)...)
	}
	return out
}

// changeParas are the sentences of the change scope block: what the review
// saw of the change, and its limitations. Nothing before ChangeScopeSince.
func changeParas(c *PullRequestChange, l Locale) []string {
	if c == nil {
		return nil
	}
	var out []string
	switch c.State {
	case ChangeComputed:
		out = append(out, tf(l, "pr.change_computed", short(c.MergeBase), c.FilesChanged, c.LinesAdded, c.LinesRemoved,
			lab(l, "pr.level", c.Level), lab(l, "pr.description", c.Description), c.RemovedBlocks))
	case ChangeUnavailable:
		out = append(out, tf(l, "pr.change_unavailable", c.Unavailable))
	default:
		out = append(out, l.Label("pr.change_not_recorded"))
	}
	if b := c.BaseScan; b != nil {
		out = append(out, tf(l, "pr.change_base_scan", b.Files, b.Clean, b.Flagged, b.Findings, b.NotScanned))
		out = append(out, baseScanDetails(b, l)...)
	}
	return append(out, changeLimits(c, l)...)
}

// baseScanDetails name the files the scan of the merge base found a secret in
// and why it could not read others.
func baseScanDetails(b *record.BaseScanRef, l Locale) []string {
	var out []string
	if len(b.FlaggedFiles) > 0 {
		var names []string
		for _, f := range b.FlaggedFiles {
			names = append(names, tf(l, "pr.change_base_flagged_file", f.Path, strings.Join(f.Rules, ", ")))
		}
		s := tf(l, "pr.change_base_flagged", strings.Join(names, "; "))
		if more := b.Flagged - len(b.FlaggedFiles); more > 0 {
			s += " " + tf(l, "pr.change_base_flagged_more", more)
		}
		out = append(out, s)
	}
	if len(b.NotScannedReasons) > 0 {
		var why []string
		for _, r := range b.NotScannedReasons {
			why = append(why, lab(l, "pr.base_reason", r))
		}
		out = append(out, tf(l, "pr.change_base_not_scanned", strings.Join(why, ", ")))
	}
	return out
}

func changeLimits(c *PullRequestChange, l Locale) []string {
	if len(c.Limitations) == 0 {
		return nil
	}
	var names []string
	for _, code := range c.Limitations {
		names = append(names, l.Code(code))
	}
	return []string{tf(l, "pr.change_limits", strings.Join(names, "; "))}
}

// modelRequested is whether any recorded review call carried a request. A
// run without a model records its calls as model_not_configured with no
// request.
func modelRequested(calls []ReviewCall) bool {
	for _, c := range calls {
		if c.RequestDigest != "" {
			return true
		}
	}
	return false
}

// validChangeRelations checks, at build time, that the findings' relations
// follow the section: every finding listed in the changes has the relation
// the rules give its scope, and the relations count as the section's scope
// counts map.
func validChangeRelations(r Report, x *rules) error {
	s := r.PullRequest
	byID := map[string]string{}
	got := map[string]int{}
	for _, f := range r.Findings {
		byID[f.ID] = f.ChangeRelation
		got[f.ChangeRelation]++
	}
	for _, it := range s.Items {
		if it.Kind == "finding" && byID[it.ID] != x.changeRelation(it.Scope) {
			return invalidf("finding %s relation does not follow its scope", it.ID)
		}
	}
	want := map[string]int{}
	for scope, n := range map[string]int{ScopeChangedLines: s.Findings.ChangedLines, ScopeChangedFile: s.Findings.ChangedFile,
		ScopeChangedFileOtherLines: s.Findings.ChangedFileOtherLines, ScopeElsewhere: s.Findings.Elsewhere} {
		want[x.changeRelation(scope)] += n
	}
	for _, rel := range []string{RelationOnChangedLines, RelationInChangedFile, RelationOutsideChange} {
		if got[rel] != want[rel] {
			return invalidf("finding relations do not count as the pull_request section")
		}
	}
	return nil
}

// acceptedRecords are the review records the report keeps, in task order.
func acceptedRecords(states map[string]*taskState) []*record.Record {
	var out []*record.Record
	for _, k := range reviewRecordKeys(states) {
		if st := states[k]; reviewAccepted(st) || verifyIncomplete(k, st) {
			out = append(out, st.reviewResult.Record)
		}
	}
	return out
}
