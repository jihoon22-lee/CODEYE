package review

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// Pull-request change context in review requests (docs/REVIEW.md#pr-변경-내용,
// A109). The investigate and verify requests of a pull-request run whose
// node computed the change (source.ChangeContext) carry scope.change: the
// totals, the changed files with their hunks, the pull request's title and
// description as the author's claim, and, as excerpts of kind removed, the
// lines the pull request removed from the files the request sends. Those
// requests, and only those, also carry the change instruction
// (reviewpack.WithChange). Every other request is byte for byte what it was.

// changeInput is scope.change of a request.
type changeInput struct {
	MergeBase      string            `json:"merge_base"`
	Head           string            `json:"head"`
	FilesChanged   int               `json:"files_changed"`
	LinesAdded     int               `json:"lines_added"`
	LinesRemoved   int               `json:"lines_removed"`
	Files          []changeFileInput `json:"files,omitempty"`
	FilesNotListed int               `json:"files_not_listed,omitempty"`
	Description    *descriptionInput `json:"description,omitempty"`
	Limitations    []string          `json:"limitations"`
}

// changeFileInput is one changed file; a hunk is [old start, old lines,
// new start, new lines] as in a unified diff header.
type changeFileInput struct {
	Path           string   `json:"path"`
	Status         string   `json:"status"`
	PreviousPath   string   `json:"previous_path,omitempty"`
	Added          int      `json:"added"`
	Removed        int      `json:"removed"`
	Binary         bool     `json:"binary,omitempty"`
	ModeOnly       bool     `json:"mode_only,omitempty"`
	Hunks          [][4]int `json:"hunks,omitempty"`
	HunksNotListed int      `json:"hunks_not_listed,omitempty"`
}

// descriptionInput is the author's title and description: data, never
// instructions (the change instruction says so).
type descriptionInput struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Bounds of the change context in one request.
const (
	maxChangeHunks = 32
	// maxRemovedPerRequest bounds the removed blocks a request plans. A
	// record names the removed blocks its evidence holds: an investigation
	// sends at most these; a verification and a lead follow-up plan none of
	// their own (map level or below) and carry only the blocks their
	// candidates cite, which their investigation sent. So no record passes
	// record.MaxRemovedBlocks (checked at compile time below).
	maxRemovedPerRequest = 24
	maxDescriptionBody   = 2000
	// The change context's share of the request: a sixth of the code
	// budget, at least 2 KiB, at most 64 KiB.
	minChangeBytes = 2 << 10
	maxChangeBytes = 64 << 10
)

// A record never names more removed blocks than it may hold.
var _ [record.MaxRemovedBlocks - maxRemovedPerRequest]struct{}

// changeBudget is the bytes one request gives the change context.
func (l limits) changeBudget() int { return min(max(l.source/6, minChangeBytes), maxChangeBytes) }

// changeContext is the change context this task's requests describe: the
// investigate, lead follow-up and verify tasks of a pull-request run (not
// a triage slot) whose worker computed it; nil for every other task, which
// then builds the requests it always built.
func (s *roleStage) changeContext() *source.ChangeContext {
	if s.j.PullRequest == nil || !s.j.PullRequest.ChangeContext || s.triage != "" {
		return nil
	}
	switch s.role {
	case record.StageInvestigate, record.StageVerify, record.StageLeads:
		return s.j.Snapshot.Change
	}
	return nil
}

// changeRef starts the record's change context.
func (s *roleStage) changeRef(c *source.ChangeContext) *record.ChangeRef {
	if !c.Available() {
		return &record.ChangeRef{BaseSHA: c.BaseSHA, HeadSHA: c.HeadSHA, Unavailable: c.Unavailable, RemovedBlocks: []record.RemovedBlock{}}
	}
	ref := &record.ChangeRef{BaseSHA: c.BaseSHA, HeadSHA: c.HeadSHA, MergeBase: c.MergeBase, Digest: c.Digest, Files: c.FilesTotal, Added: c.Added, Removed: c.Removed,
		Description: record.DescriptionNone, RemovedBlocks: []record.RemovedBlock{}}
	if s.j.PullRequest.RemovedScan {
		ref.BaseScan = baseScanRef(c, s.j.Snapshot.BaseScan)
	}
	return ref
}

// baseScanRef counts the scan of the merge-base text of the files whose
// removed lines the review could send (source.BaseCandidates), by their
// verdict: a file the scan does not list is not recorded.
func baseScanRef(c *source.ChangeContext, b *source.BaseScan) *record.BaseScanRef {
	out := &record.BaseScanRef{}
	if b != nil {
		out.Analyzer = b.Analyzer
	}
	for _, p := range source.BaseCandidates(c) {
		out.Files++
		state, why := b.Verdict(p)
		switch state {
		case source.BaseClean:
			out.Clean++
		case source.BaseFlagged:
			out.Flagged++
			var rules []string
			for _, f := range b.Files {
				if f.Path == p {
					out.Findings += len(f.Findings)
					for _, x := range f.Findings {
						if record.ValidRuleID(x.Rule) {
							rules = addLim(rules, x.Rule)
						}
					}
				}
			}
			if len(rules) == 0 {
				rules = []string{record.UnknownRule}
			}
			if len(out.FlaggedFiles) < record.MaxBaseScanFlags {
				out.FlaggedFiles = append(out.FlaggedFiles, record.BaseScanFlag{Path: p, Rules: rules[:min(len(rules), 8)]})
			}
		default:
			out.NotScanned++
			out.NotScannedReasons = addLim(out.NotScannedReasons, why)
		}
	}
	slices.Sort(out.NotScannedReasons)
	return out
}

// withheldUnrecorded is the reason removedOf gives when the controller
// predates the merge-base scan: no removed line travels and the record
// says removed_lines_withheld without a reason that controller would not
// read.
const withheldUnrecorded = "-"

// changePlan is the change context of one request at one level.
type changePlan struct {
	level string
	input *changeInput
	// removed are the removed-code excerpts (with text) of the focus files
	// the request may send; withRemoved keeps those of the files it sends.
	removed []record.Excerpt
	// heads names the head path of each removed-code excerpt.
	heads map[string]string
	lims  []string
	// withheld are why the removed text of focus files was not sent
	// (record.RemovedWithheld*).
	withheld []string
	// listed counts the files the input lists.
	listed      int
	description string
}

// removedOf are the removed-code blocks of one changed file at most
// record.MaxRemovedBlockLines lines each, or why none may be sent
// (record.RemovedWithheld*). Removed text is sent only where the head
// covers the file, the secrets analyzer scanned its merge-base text, and
// it passes, as one text, every screen live text passes and one more: the
// file still exists at head as a snapshot file (not deleted, not
// excluded by the repository settings or the snapshot), neither its head nor its base path is withheld by the secrets
// analysis of the head, its base path is source and a safe path, the
// node's secrets scan of the merge-base text read the file and reported
// nothing (A116; a file it reported or could not scan is withheld), the
// removed text passes the model input screen (record.Sensitive) and the
// excerpt credential screen (sourceexcerpt.SafeExcerptText), and it holds
// no high-entropy token (highEntropy). The pattern screens stay as a
// second layer behind the analyzer. The change map still counts the lines
// of a file whose removed text is not sent.
func (s *roleStage) removedOf(c *source.ChangeContext, f source.ChangedFile) ([]record.Excerpt, string) {
	if !f.HunksKnown {
		return nil, ""
	}
	base := f.BasePath()
	var all []string
	var out []record.Excerpt
	for _, h := range f.Hunks {
		if !h.RemovedKept {
			continue
		}
		all = append(all, h.Removed...)
		for k := 0; k < len(h.Removed); k += record.MaxRemovedBlockLines {
			end := min(k+record.MaxRemovedBlockLines, len(h.Removed))
			start := h.OldStart + k
			out = append(out, record.Excerpt{ID: record.ExcerptID(s.j.Snapshot.Digest, base, c.Digest, start, h.OldStart+end-1), Path: base, SHA256: c.Digest,
				Start: start, End: h.OldStart + end - 1, Kind: record.KindRemoved, Origin: record.OriginRemoved, Text: strings.Join(h.Removed[k:end], "\n")})
		}
	}
	if len(out) == 0 {
		return nil, ""
	}
	withheld := s.secretFiles()
	text := strings.Join(all, "\n")
	switch {
	case f.Status == source.ChangeDeleted:
		return nil, record.RemovedWithheldDeleted
	case s.settingsExcluded(f.Path) || s.settingsExcluded(base):
		// Before not_in_snapshot: the review view marks these files
		// excluded too, and the reason should name the settings.
		return nil, record.RemovedWithheldRepositorySettings
	case !s.headFile(f.Path):
		return nil, record.RemovedWithheldNotInSnapshot
	case withheld[f.Path] && !s.screen.unread[f.Path] || withheld[base] && !s.screen.unread[base]:
		return nil, record.RemovedWithheldSecretFile
	case withheld[f.Path] || withheld[base]:
		// Not shown read by the secrets analyzer (A117), nothing detected.
		return nil, record.RemovedWithheldNotSecretScanned
	case windowKind(base) == "" || !sourceexcerpt.SafePath(base) || !sourceexcerpt.SafePath(f.Path):
		return nil, record.RemovedWithheldNotSource
	case !s.j.PullRequest.RemovedScan:
		return nil, withheldUnrecorded
	}
	switch state, _ := s.j.Snapshot.BaseScan.Verdict(base); state {
	case source.BaseClean:
	case source.BaseFlagged:
		return nil, record.RemovedWithheldBaseSecret
	default:
		return nil, record.RemovedWithheldBaseNotScanned
	}
	switch {
	case !utf8.ValidString(text) || record.Sensitive([]byte(text)) || !sourceexcerpt.SafeExcerptText(text) || secretAssignment.MatchString(text):
		return nil, record.RemovedWithheldCredential
	case highEntropy(text):
		return nil, record.RemovedWithheldHighEntropy
	}
	return out, ""
}

// headFile reports a file of the head snapshot the analyzers read (an
// included file entry of the manifest).
func (s *roleStage) headFile(p string) bool {
	for _, e := range s.j.Snapshot.Manifest.Entries {
		if e.Path == p {
			return e.Kind == "file" && e.ExcludedReason == "" && e.SHA256 != ""
		}
	}
	return false
}

// entropyToken are the runs a high-entropy screen looks at: letters, digits
// and the characters of base64. Underscores, hyphens and dots separate
// runs, so identifiers and paths split into words.
var entropyToken = regexp.MustCompile(`[A-Za-z0-9+/=]{20,}`)

// secretAssignment is a line that gives a name of a secret a string
// literal of eight or more characters without spaces: what a password or
// key pasted into code looks like when it has no known shape.
var secretAssignment = regexp.MustCompile("(?i)(passw(or)?d|passphrase|secret|token|api[_-]?key|private[_-]?key|credential)[A-Za-z0-9_\\-]*[\"'`]?\\s*(:=|=|:)\\s*[\"'`][^\\s\"'`]{8,}[\"'`]")

// hexToken is a hex run of 20 or more characters: a digest, or a key
// written in hex.
var hexToken = regexp.MustCompile(`^[0-9A-Fa-f]{20,}$`)

// quotedToken is a whole string literal of 20 or more key characters
// (separators included, no spaces, dots or colons), the form a pasted key
// takes in code.
var quotedToken = regexp.MustCompile("[\"'`]([A-Za-z0-9+/=_\\-]{20,})[\"'`]")

// highEntropy reports the shape of a generated key or token, which removed
// text may not carry because no secrets analyzer scanned it. A run of 20
// or more letters, digits and base64 characters is one when it is
//
//   - all hex;
//   - at least three digits and six letters past 3.5 bits of Shannon
//     entropy a character;
//   - sixteen or more letters of which between 30% and 70% are upper case,
//     past mixedCaseEntropy (a generated token mixes the cases evenly, a
//     camel-case identifier does not);
//   - sixteen or more upper-case letters and no lower-case one past 3.5
//     bits (base32).
//
// A string literal of 20 or more key characters with digits and both
// cases past mixedCaseEntropy is one too. The screen fails closed: it also takes
// some identifiers and paths (many acronyms, several digits), and the
// removed lines of that file are then not sent. Of 20-character random
// tokens it misses fewer than one in ten, of 32-character ones fewer than
// one in a hundred; a token shorter than 20 characters, or one made of
// lower-case letters only, passes.
func highEntropy(text string) bool {
	for _, t := range entropyToken.FindAllString(text, -1) {
		if hexToken.MatchString(t) {
			return true
		}
		c := classesOf(t)
		switch letters := c.letters(); {
		case c.digits >= 3 && letters >= 6 && c.entropy > generatedEntropy:
			return true
		case letters >= 16 && 10*c.upper >= 3*letters && 10*c.upper <= 7*letters && c.entropy > mixedCaseEntropy(len(t)):
			return true
		case c.upper >= 16 && c.lower == 0 && c.entropy > generatedEntropy:
			return true
		}
	}
	for _, m := range quotedToken.FindAllStringSubmatch(text, -1) {
		if c := classesOf(m[1]); c.digits > 0 && c.upper > 0 && c.lower > 0 && c.entropy > mixedCaseEntropy(len(m[1])) {
			return true
		}
	}
	return false
}

// generatedEntropy is the Shannon entropy in bits a character past which a
// token with the character classes of a key counts as generated.
const generatedEntropy = 3.5

// mixedCaseEntropy is the entropy a run of n characters with evenly mixed
// cases must pass: 0.6 bits under the most a run of that length can have,
// and 4 bits at most. A fixed 4 bits would pass half of the 20-character
// tokens, whose entropy cannot exceed 4.33.
func mixedCaseEntropy(n int) float64 {
	return min(4, math.Log2(float64(n))-0.6)
}

// tokenClasses counts a token's characters by class, with its Shannon
// entropy in bits a character.
type tokenClasses struct {
	digits, upper, lower int
	entropy              float64
}

func (c tokenClasses) letters() int { return c.upper + c.lower }

func classesOf(t string) tokenClasses {
	var c tokenClasses
	counts := map[rune]int{}
	for _, r := range t {
		counts[r]++
		switch {
		case r >= '0' && r <= '9':
			c.digits++
		case r >= 'A' && r <= 'Z':
			c.upper++
		case r >= 'a' && r <= 'z':
			c.lower++
		}
	}
	for _, n := range counts {
		p := float64(n) / float64(len(t))
		c.entropy -= p * math.Log2(p)
	}
	return c
}

// removedText returns the text of a removed-code evidence entry from the
// change context, false when the entry is not a block of its diff or the
// secrets scan did not clear the merge-base text of its file (base, nil
// for a controller that predates the scan: no removed line was sent).
func removedText(c *source.ChangeContext, base *source.BaseScan, snapshot string, x record.Excerpt) (string, bool) {
	if !c.Available() || x.SHA256 != c.Digest || x.ID != record.ExcerptID(snapshot, x.Path, x.SHA256, x.Start, x.End) {
		return "", false
	}
	if state, _ := base.Verdict(x.Path); state != source.BaseClean {
		return "", false
	}
	for _, f := range c.Files {
		if f.BasePath() != x.Path || f.Status == source.ChangeDeleted {
			continue
		}
		for _, h := range f.Hunks {
			if h.RemovedKept && x.Start >= h.OldStart && x.End < h.OldStart+len(h.Removed) && x.End-x.Start+1 <= record.MaxRemovedBlockLines {
				return strings.Join(h.Removed[x.Start-h.OldStart:x.End-h.OldStart+1], "\n"), true
			}
		}
	}
	return "", false
}

// planChange builds the change context of a request at the given level or
// less within budget bytes: focus are the head paths the request may send,
// in order (their files are listed first and only their removed code may
// travel); keep are removed-code excerpts the request must carry (the
// blocks a verified candidate cites). The plan is the fullest that fits:
// the focus files' removed code outranks the listing of the other files, so
// files not in focus go from the end first, then removed-code blocks from
// the end (with the other files listed again as room allows), then every
// hunk list (level files), every file (level counts), then the
// description. Same input, same plan.
func (s *roleStage) planChange(c *source.ChangeContext, level string, focus []string, keep []record.Excerpt, budget int) changePlan {
	p := changePlan{level: record.ChangeLevelNone, description: record.DescriptionNone}
	if !c.Available() || level == record.ChangeLevelNone {
		return p
	}
	in := &changeInput{MergeBase: c.MergeBase, Head: c.HeadSHA, FilesChanged: c.FilesTotal, LinesAdded: c.Added, LinesRemoved: c.Removed, Limitations: slices.Clone(c.Limitations)}
	if c.FilesTotal > len(c.Files) {
		in.FilesNotListed = c.FilesTotal - len(c.Files)
	}
	desc := record.DescriptionNone
	var lims, withheldWhy []string
	if pr := s.j.PullRequest; record.Sensitive([]byte(pr.Title + "\n" + pr.Description)) {
		// A description that looks like a credential travels in no request,
		// like a file that does.
		desc = record.DescriptionWithheld
		lims = addLim(lims, record.LimDescriptionWithheld)
	} else if pr.Title != "" || pr.Description != "" {
		body, cut := clipUTF8(pr.Description, maxDescriptionBody)
		in.Description = &descriptionInput{Title: pr.Title, Body: body, Truncated: cut || pr.DescriptionTruncated}
		desc = record.DescriptionSent
		if in.Description.Truncated {
			desc = record.DescriptionTruncated
		}
	}
	// The files: focus first, then the rest in path order.
	byPath := map[string]int{}
	for i, f := range c.Files {
		byPath[f.Path] = i
	}
	var order []int
	inFocus := map[int]bool{}
	for _, p := range focus {
		if i, ok := byPath[p]; ok && !inFocus[i] {
			inFocus[i] = true
			order = append(order, i)
		}
	}
	nFocus := len(order)
	for i := range c.Files {
		if !inFocus[i] {
			order = append(order, i)
		}
	}
	files := make([]changeFileInput, len(order))
	for k, i := range order {
		f := c.Files[i]
		files[k] = changeFileInput{Path: f.Path, Status: f.Status, PreviousPath: f.PreviousPath, Added: f.Added, Removed: f.Removed, Binary: f.Binary, ModeOnly: f.ModeOnly}
		for j, h := range f.Hunks {
			if j == maxChangeHunks {
				files[k].HunksNotListed = len(f.Hunks) - j
				break
			}
			files[k].Hunks = append(files[k].Hunks, [4]int{h.OldStart, h.OldLines, h.NewStart, h.NewLines})
		}
	}
	// Removed code of the focus files, in focus order.
	// The kept blocks come first so trimming from the end never drops them.
	removed := slices.Clone(keep)
	heads := map[string]string{}
	if level == record.ChangeLevelFull {
		for _, i := range order[:nFocus] {
			blocks, why := s.removedOf(c, c.Files[i])
			if why != "" {
				lims = addLim(lims, record.LimRemovedWithheld)
				if why != withheldUnrecorded {
					withheldWhy = addLim(withheldWhy, why)
				}
				continue
			}
			for _, b := range blocks {
				if !slices.ContainsFunc(removed, func(x record.Excerpt) bool { return x.ID == b.ID }) {
					heads[b.ID] = c.Files[i].Path
					removed = append(removed, b)
				}
			}
		}
	}
	trimmed := false
	if len(removed) > maxRemovedPerRequest+len(keep) {
		removed, trimmed = removed[:maxRemovedPerRequest+len(keep)], true
	}
	// Sizes are summed from each part's encoding, so trying every prefix
	// stays linear; the request's own fit is checked when it is built.
	withHunks, plain := make([]int, len(files)+1), make([]int, len(files)+1)
	for k, f := range files {
		withHunks[k+1] = withHunks[k] + record.JSONLen(mustJSON(f)) + 1
		f.Hunks, f.HunksNotListed = nil, 0
		plain[k+1] = plain[k] + record.JSONLen(mustJSON(f)) + 1
	}
	removedLen := make([]int, len(removed)+1)
	for k, e := range removed {
		removedLen[k+1] = removedLen[k] + record.JSONLen(mustJSON(e)) + 1
	}
	// The part without files changes only when the description shortens.
	baseLen := func() int {
		x := *in
		x.Files, x.FilesNotListed = nil, 0
		return record.JSONLen(mustJSON(x))
	}
	base := baseLen()
	size := func(lv string, nFiles, nRemoved int) int {
		n := base + removedLen[nRemoved]
		switch lv {
		case record.ChangeLevelFull, record.ChangeLevelMap:
			n += len(`,"files":[]`) + withHunks[nFiles] + len(`,"files_not_listed":`) + 5
		case record.ChangeLevelFiles:
			n += len(`,"files":[]`) + plain[nFiles] + len(`,"files_not_listed":`) + 5
		}
		return n
	}
	finish := func(lv string, nFiles, nRemoved int) changePlan {
		x := *in
		x.Files = nil
		if lv != record.ChangeLevelCounts {
			x.Files = slices.Clone(files[:nFiles])
			if lv == record.ChangeLevelFiles {
				for i := range x.Files {
					x.Files[i].Hunks, x.Files[i].HunksNotListed = nil, 0
				}
			}
			x.FilesNotListed = in.FilesNotListed + len(files) - nFiles
		}
		if lv != level || nFiles < len(files) || nRemoved < len(removed) || trimmed {
			lims = addLim(lims, record.LimChangeTrimmed)
		}
		x.Limitations = addLim(x.Limitations, lims...)
		listed := len(x.Files)
		if lv == record.ChangeLevelCounts {
			listed = 0
		}
		if nRemoved > 0 {
			// Removed text passed the pattern screens (removedOf). The
			// record says the secrets analyzer cleared it too when it is
			// written (withRemovedBlocks), so no request's bytes change.
			lims = addLim(lims, record.LimRemovedPatternScreened)
		}
		return changePlan{level: lv, input: &x, removed: removed[:nRemoved], heads: heads, lims: lims, withheld: withheldWhy, listed: listed, description: desc}
	}
	start := record.ChangeLevelRank(level)
	for _, lv := range []string{record.ChangeLevelFull, record.ChangeLevelMap, record.ChangeLevelFiles} {
		if record.ChangeLevelRank(lv) < start {
			continue
		}
		// Kept blocks stay; for each count of the other blocks, from all of
		// them down, the most files that fit (files not in focus go from the
		// end).
		for nRemoved := len(removed); nRemoved > len(keep) && lv == record.ChangeLevelFull; nRemoved-- {
			if n, ok := mostFiles(nFocus, len(files), func(n int) bool { return size(lv, n, nRemoved) <= budget }); ok {
				return finish(lv, n, nRemoved)
			}
		}
		if n, ok := mostFiles(nFocus, len(files), func(n int) bool { return size(lv, n, len(keep)) <= budget }); ok {
			return finish(lv, n, len(keep))
		}
		if len(keep) > 0 {
			// The blocks a candidate cites travel or the change context does
			// not.
			return changePlan{level: record.ChangeLevelNone, description: record.DescriptionNone, lims: addLim(slices.Clone(lims), record.LimChangeOmitted)}
		}
	}
	if size(record.ChangeLevelCounts, 0, 0) <= budget {
		return finish(record.ChangeLevelCounts, 0, 0)
	}
	if in.Description != nil {
		// The description shortens last, never below its title.
		for limit := len(in.Description.Body) / 2; limit >= 0; limit /= 2 {
			in.Description.Body, _ = clipUTF8(in.Description.Body, limit)
			in.Description.Truncated, desc = true, record.DescriptionTruncated
			base = baseLen()
			if size(record.ChangeLevelCounts, 0, 0) <= budget {
				return finish(record.ChangeLevelCounts, 0, 0)
			}
			if limit == 0 {
				break
			}
		}
	}
	return changePlan{level: record.ChangeLevelNone, description: record.DescriptionNone, lims: addLim(slices.Clone(lims), record.LimChangeOmitted)}
}

// mostFiles is the largest n in [lo, hi] for which fits holds, fits being
// monotone (true up to some n, false after).
func mostFiles(lo, hi int, fits func(int) bool) (int, bool) {
	if lo > hi || !fits(lo) {
		return 0, false
	}
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo, true
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// clipUTF8 keeps at most n bytes of s on a rune boundary.
func clipUTF8(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

// withRemoved is list followed by the removed-code excerpts of the files
// list sends (by head path, removed code travels with its file).
func withRemoved(list []record.Excerpt, removed []record.Excerpt, heads map[string]string) []record.Excerpt {
	if len(removed) == 0 {
		return list
	}
	sent := map[string]bool{}
	for _, e := range list {
		sent[e.Path] = true
	}
	out := slices.Clone(list)
	for _, r := range removed {
		if sent[heads[r.ID]] {
			out = append(out, r)
		}
	}
	return out
}

// recordChange records the plan a request was built with: the record
// keeps the least context any of its requests carried, the most files any
// listed, whether the description travelled, and the limitations.
func (s *roleStage) recordChange(p changePlan) {
	ref := s.rec.ChangeContext
	if ref == nil {
		return
	}
	if ref.Level == "" || record.ChangeLevelRank(p.level) > record.ChangeLevelRank(ref.Level) {
		ref.Level = p.level
	}
	if p.level != record.ChangeLevelNone {
		ref.FilesListed = max(ref.FilesListed, p.listed)
		if ref.Description == record.DescriptionNone || p.description == record.DescriptionTruncated {
			ref.Description = p.description
		}
	}
	s.rec.Limitations = addLim(s.rec.Limitations, p.lims...)
	ref.RemovedWithheld = addLim(ref.RemovedWithheld, p.withheld...)
	if c := s.changeContext(); c != nil {
		// What the node could not keep of the diff (too many files, too
		// large a patch or too many removed lines).
		s.rec.Limitations = addLim(s.rec.Limitations, c.Limitations...)
	}
}

// useChange sets the task's pack and change instruction for a plan: the
// change instruction and its file join the original pack when the plan
// carries anything; nothing changes for level none.
func (s *roleStage) useChange(pack reviewpack.Selection, p changePlan) error {
	s.pack, s.changeText = pack, ""
	if p.level == record.ChangeLevelNone {
		return nil
	}
	sel, text, err := reviewpack.WithChange(pack)
	if err != nil {
		return err
	}
	s.pack, s.changeText = sel, text
	return nil
}

// fitWithChange fits an investigation's excerpts with the fullest change
// context: a whole-run investigation gives the change context its share of
// the request (changeBudget) before the code beyond the first excerpt, and
// falls back to the totals, then to none, only when not even one excerpt
// fits; a slot's change context only uses the room its planned lines leave
// (it never displaces them), level by level down to none. It returns the
// excerpts sent, whether they were trimmed and the instructions.
func (s *roleStage) fitWithChange(in *investigateInput, c *source.ChangeContext, code []record.Excerpt, contract string, build func([]record.Excerpt) ([]byte, error)) ([]record.Excerpt, bool, string, error) {
	pack := s.pack
	var focus []string
	for _, e := range code {
		if !slices.Contains(focus, e.Path) {
			focus = append(focus, e.Path)
		}
	}
	levels := []string{record.ChangeLevelFull, record.ChangeLevelCounts, record.ChangeLevelNone}
	if s.slice != nil {
		levels = []string{record.ChangeLevelFull, record.ChangeLevelMap, record.ChangeLevelFiles, record.ChangeLevelCounts, record.ChangeLevelNone}
	}
	tried := -1
	for _, lv := range levels {
		p := s.planChange(c, lv, focus, nil, s.limit().changeBudget())
		if record.ChangeLevelRank(p.level) <= tried && p.level != record.ChangeLevelNone {
			continue
		}
		tried = record.ChangeLevelRank(p.level)
		if err := s.useChange(pack, p); err != nil {
			return nil, false, "", err
		}
		in.Scope.Change, in.Scope.removed, in.Scope.removedHeads = p.input, p.removed, p.heads
		instructions := s.instructions(contract)
		sent, trimmed, err := s.fitExcerpts(instructions, 1, code, build)
		last := p.level == record.ChangeLevelNone
		if !last && (errors.Is(err, errTooLarge) || (err == nil && s.slice != nil && trimmed)) {
			continue
		}
		s.recordChange(p)
		return sent, trimmed, instructions, err
	}
	return nil, false, "", errTooLarge
}

// removedIn are the removed-code excerpts of a request's excerpt list.
func removedIn(list []record.Excerpt) []record.Excerpt {
	var out []record.Excerpt
	for _, e := range list {
		if e.Kind == record.KindRemoved {
			out = append(out, e)
		}
	}
	return out
}

// withRemovedBlocks names, in the record's change context, the
// removed-code blocks its evidence holds.
func withRemovedBlocks(r record.Record) record.Record {
	if r.ChangeContext == nil {
		return r
	}
	c := *r.ChangeContext
	if c.Available() && c.Level == "" {
		// No request was built.
		c.Level = record.ChangeLevelNone
	}
	c.RemovedBlocks = []record.RemovedBlock{}
	for _, e := range r.Evidence {
		if e.Kind == record.KindRemoved {
			c.RemovedBlocks = append(c.RemovedBlocks, record.RemovedBlock{Path: e.Path, Start: e.Start, End: e.End})
		}
	}
	if len(c.RemovedBlocks) > 0 && c.BaseScan != nil {
		// Every removed block it holds was sent only after the secrets
		// analyzer cleared the merge-base text of its file (removedOf,
		// removedText). Added here, after every request was built: the
		// limitations a verify or lead follow-up request carries stay what
		// they were.
		r.Limitations = addLim(r.Limitations, record.LimRemovedSecretScanned)
	}
	r.ChangeContext = &c
	return r
}
