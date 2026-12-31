package stagetools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// The read tools' names.
const (
	ToolListFiles = "list_files"
	ToolReadFile  = "read_file"
	ToolSearch    = "search"
)

// Bounds of one answer. OpenCode passes a tool result on whole up to 2,000
// lines and 50 KiB.
const (
	maxReadResult = 40 << 10
	maxReadLines  = 1500
	maxLineShown  = 2000
	maxHits       = 200
	maxHitShown   = 300
	maxPattern    = 1000
	// maxMatched bounds the part of a line a pattern is matched against.
	maxMatched = 64 << 10
	// lateFile: a search looks at larger files after all the others. A dump
	// or two would use up its time and its lines before it came to the code.
	lateFile   = 512 << 10
	searchTime = 25 * time.Second
)

// ReadSet reads the analysis's snapshot: the project as it was received,
// not the working copy the commands change.
type ReadSet struct {
	src explore.Source
	// TrackLines asks for the ranges a refutation can use. Set before
	// serving the conversation. Other stages need no list of hits.
	TrackLines bool
	// hid: a line that holds a secret was hidden.
	hid atomic.Bool
}

// NewReadSet offers the files of src (sourceview.View): list_files,
// read_file and search. src decides what of a file a model may see.
func NewReadSet(src explore.Source) *ReadSet { return &ReadSet{src: src} }

// Hid reports whether a line was hidden for the secret it holds.
func (r *ReadSet) Hid() bool { return r.hid.Load() }

// hidden are the numbers of the lines of p src hides for a secret.
func (r *ReadSet) hidden(p string) map[int]bool {
	if src, ok := r.src.(interface{ Hidden(p string) map[int]bool }); ok {
		return src.Hidden(p)
	}
	return nil
}

func (r *ReadSet) Definitions() []Definition {
	return []Definition{
		{Name: ToolListFiles, Description: "List the project's files, as it was received for this analysis. A long list is given as counts by directory.", InputSchema: object(nil, props{
			"path_prefix": str("Only files at or below this path. Omit for all."),
			"glob":        str("Only files whose path matches, for example src/**/*.py. A pattern without / matches the file name."),
		})},
		{Name: ToolReadFile, Description: fmt.Sprintf("Read lines of one file of the project, as it was received for this analysis. Up to %d lines or %d KiB at a time. "+
			"A line that holds a secret is shown as "+credshape.Masked+"; the numbers are still those of the file. Note a secret by its file and line only.", maxReadLines, maxReadResult>>10), InputSchema: object([]string{"path"}, props{
			"path":       str("File path from the project's top directory."),
			"start_line": integer(1, 0, "First line, counted from 1. Omit for the start of the file."),
			"end_line":   integer(1, 0, "Last line wanted. Omit for as much as one read returns."),
		})},
		{Name: ToolSearch, Description: fmt.Sprintf("Find lines in the project's files, as it was received for this analysis. Returns each file with the matching lines and their numbers, %d lines at most.", maxHits),
			InputSchema: object([]string{"pattern"}, props{
				"pattern":     str("What to find: a regular expression (RE2), or exact text when literal is true. (?i) at the start ignores case."),
				"literal":     boolean("Take pattern as exact text."),
				"path_prefix": str("Only files at or below this path."),
				"glob":        str("Only files whose path matches, for example **/*.ts."),
			})},
	}
}

func (r *ReadSet) Call(ctx context.Context, name string, raw json.RawMessage) Result {
	a := readArguments(raw)
	var res Result
	switch name {
	case ToolListFiles:
		res = r.list(a)
	case ToolReadFile:
		res = r.read(a)
	case ToolSearch:
		res = r.search(ctx, a)
	default:
		return Refused(RefuseUnknownTool, "")
	}
	if res.IsError {
		return res
	}
	return withNote(res, a.ignored())
}

// projectPath is a path argument from the project's top directory; a
// path of the working copy names the same file. "" is the top itself.
func (a *arguments) projectPath(name string) string {
	s := strings.TrimSpace(a.text(name))
	if s == space.WorkDir || strings.HasPrefix(s, space.WorkDir+"/") {
		s = strings.TrimPrefix(strings.TrimPrefix(s, space.WorkDir), "/")
	}
	if s == "" {
		return ""
	}
	p := path.Clean(s)
	if path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") {
		a.fail("%s has to be a path from the project's top directory, for example src/app.py", name)
	}
	if p == "." {
		return ""
	}
	return p
}

// selected includes the number of matching files an earlier read could
// not serve. Only path-approved files can contribute to that count.
func (r *ReadSet) selected(a *arguments) ([]explore.File, int) {
	prefix, pattern := a.projectPath("path_prefix"), strings.TrimPrefix(strings.TrimSpace(a.text("glob")), "./")
	var glob *regexp.Regexp
	if pattern != "" {
		var err error
		if glob, err = explore.Glob(pattern); err != nil {
			a.fail("glob is not a file name pattern: %v", err)
		}
	}
	if a.bad != "" {
		return nil, 0
	}
	filter := explore.FileFilter{Prefix: prefix, Glob: glob}
	if src, ok := r.src.(interface {
		SelectFiles(explore.FileFilter) ([]explore.File, int)
	}); ok {
		return src.SelectFiles(filter)
	}
	return slices.DeleteFunc(r.src.Files(), func(f explore.File) bool { return !filter.Matches(f.Path) }), 0
}

func (r *ReadSet) list(a *arguments) Result {
	all := len(a.values) == 0 || a.projectPath("path_prefix") == "" && a.text("glob") == ""
	found, skipped := r.selected(a)
	if bad, is := a.problem(); is {
		return bad
	}
	// What the project has and a read does not serve is told once, by
	// count: the model must not take the list for the whole project.
	note := ""
	if src, ok := r.src.(interface{ Refused() map[string]int }); ok && all {
		refused := src.Refused()
		var parts []string
		for _, code := range slices.Sorted(maps.Keys(refused)) {
			parts = append(parts, fmt.Sprintf("%d %s", refused[code], code))
		}
		if len(parts) > 0 {
			note = "; not readable here: " + strings.Join(parts, ", ")
		}
	} else if skipped > 0 {
		note = "; " + count(skipped, "matching file") + " not readable here"
	}
	if len(found) == 0 {
		if note != "" {
			return Result{Text: "(" + strings.TrimPrefix(note, "; ") + ")\n"}
		}
		return Result{Text: "no files\n"}
	}
	size := 0
	for _, f := range found {
		size += len(f.Path) + 1
	}
	if len(found) <= maxReadLines && size <= maxReadResult {
		var b strings.Builder
		for _, f := range found {
			b.WriteString(f.Path + "\n")
		}
		return Result{Text: b.String() + fmt.Sprintf("(%s%s)\n", count(len(found), "file"), note)}
	}
	return Result{Text: byDirectory(found, a.projectPath("path_prefix"), note)}
}

// byDirectory is a listing too long to show: the counts of the directories
// below prefix, the largest first when even those are many, and the files
// that lie directly in it.
func byDirectory(found []explore.File, prefix, note string) string {
	if prefix != "" {
		prefix += "/"
	}
	counts := map[string]int{}
	for _, f := range found {
		rest := strings.TrimPrefix(f.Path, prefix)
		if dir, _, below := strings.Cut(rest, "/"); below {
			counts[prefix+dir+"/"]++
		} else {
			counts[f.Path] = 0
		}
	}
	names := slices.Sorted(maps.Keys(counts))
	left := 0
	if len(names) > maxReadLines/2 {
		slices.SortStableFunc(names, func(x, y string) int { return cmp.Compare(counts[y], counts[x]) })
		left = len(names) - maxReadLines/2
		names = names[:maxReadLines/2]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d files are too many to list; by directory:\n", len(found))
	for i, n := range names {
		if b.Len() > maxReadResult {
			left += len(names) - i
			break
		}
		if counts[n] > 0 {
			n = fmt.Sprintf("%s %d", n, counts[n])
		}
		b.WriteString(n + "\n")
	}
	if left > 0 {
		fmt.Fprintf(&b, "(%d more names left out)\n", left)
	}
	return b.String() + "(narrow it with path_prefix or glob" + note + ")\n"
}

// refusedHint says what a refusal means for the next step.
var refusedHint = map[string]string{
	explore.RefuseNotInSnapshot: "the project has no such file; list_files shows the paths",
	explore.RefuseWithheld:      "most of the file is a secret, or the secrets check could not tell where in it one is, so its text is not shown",
	explore.RefuseExcluded:      "installed dependencies, build output and files the operator excludes are not part of the analysis",
	explore.RefuseNotProject:    "it lies in a build output or installed dependency directory",
	explore.RefuseGenerated:     "generated or minified code; look at what it is made from",
	explore.RefuseTooLarge:      "larger than a read serves; look at a part of it with a command",
	explore.RefuseUnreadable:    "not a UTF-8 text file",
	explore.RefuseSymlink:       "a symbolic link; read the file it points to",
}

// LineRange is contiguous, unmasked source text shown in full. End is inclusive.
type LineRange struct {
	Path       string
	Start, End int
}

func (r *Result) markLine(file string, line int) {
	if n := len(r.Shown); n > 0 {
		last := &r.Shown[n-1]
		if last.Path == file && last.End+1 == line {
			last.End = line
			return
		}
	}
	r.Shown = append(r.Shown, LineRange{file, line, line})
}

func (r *ReadSet) read(a *arguments) Result {
	p, start, end := a.projectPath("path"), a.integer("start_line", 1, 1<<30), a.integer("end_line", 1, 1<<30)
	if p == "" {
		a.fail("path is missing")
	}
	if start == 0 {
		start = 1
	}
	if end != 0 && end < start {
		a.fail("end_line is below start_line")
	}
	if bad, is := a.problem(); is {
		return bad
	}
	lines, code, err := r.src.Lines(p)
	switch {
	case err != nil:
		return Refused(RefuseToolFailed, "the file could not be read")
	case code == explore.RefuseNotInSnapshot && slices.ContainsFunc(r.src.Files(), func(f explore.File) bool { return strings.HasPrefix(f.Path, p+"/") }):
		return Refused(code, p+" is a directory; list_files with path_prefix shows what it holds")
	case code != "":
		return Refused(code, refusedHint[code])
	case start > len(lines):
		return Refused(RefuseArguments, fmt.Sprintf("the file has %d lines", len(lines)))
	}
	if end == 0 || end > len(lines) {
		end = len(lines)
	}
	var b strings.Builder
	var result Result
	last, hid, hidden := start-1, 0, r.hidden(p)
	for n := start; n <= end && n < start+maxReadLines; n++ {
		line := fmt.Sprintf("%d| %s\n", n, shorten(lines[n-1], maxLineShown))
		if b.Len()+len(line) > maxReadResult {
			break
		}
		b.WriteString(line)
		last = n
		if hidden[n] {
			hid++
		} else if r.TrackLines && len(lines[n-1]) <= maxLineShown {
			result.markLine(p, n)
		}
	}
	text := fmt.Sprintf("%s, lines %d-%d of %d\n%s", p, start, last, len(lines), b.String())
	if hid > 0 {
		r.hid.Store(true)
		text += fmt.Sprintf("(%s shown as %s for a secret)\n", count(hid, "line"), credshape.Masked)
	}
	if last < end {
		text += fmt.Sprintf("(go on with start_line %d)\n", last+1)
	}
	result.Text = text
	return result
}

func (r *ReadSet) search(ctx context.Context, a *arguments) Result {
	pattern, literal := a.text("pattern"), a.flag("literal")
	switch {
	case pattern == "":
		a.fail("pattern is missing")
	case len(pattern) > maxPattern:
		a.fail("pattern has to be at most %d bytes", maxPattern)
	}
	found, skipped := r.selected(a)
	if bad, is := a.problem(); is {
		return bad
	}
	note := ""
	re, err := regexp.Compile(pattern)
	if err != nil && !literal {
		literal, note = true, "; the pattern is no regular expression and was taken as exact text"
	}
	if literal {
		re = regexp.MustCompile(regexp.QuoteMeta(pattern))
	}
	slices.SortStableFunc(found, func(x, y explore.File) int { return cmp.Compare(max(x.Size, lateFile), max(y.Size, lateFile)) })
	var b strings.Builder
	var result Result
	hits, in, stopped := 0, 0, ""
	deadline := time.Now().Add(searchTime)
search:
	for i, f := range found {
		if ctx.Err() != nil {
			return Refused("session_ended", "")
		}
		if time.Now().After(deadline) {
			stopped = fmt.Sprintf("; stopped after %d of %d files, narrow it with path_prefix or glob", i, len(found))
			break
		}
		lines, code, err := r.src.Lines(f.Path)
		if err != nil {
			return Refused(RefuseToolFailed, "the project's files could not be read")
		}
		if code != "" {
			skipped++
			continue
		}
		first, hidden := true, r.hidden(f.Path)
		for n, line := range lines {
			at := re.FindStringIndex(line[:min(len(line), maxMatched)])
			if at == nil {
				continue
			}
			text := fmt.Sprintf("  %d: %s\n", n+1, around(line, at[0]))
			if first {
				text = f.Path + "\n" + text
			}
			if hits == maxHits || b.Len()+len(text) > maxReadResult {
				stopped = fmt.Sprintf("; stopped at %s line %d, narrow it with path_prefix, glob or the pattern", f.Path, n+1)
				break search
			}
			b.WriteString(text)
			if hidden[n+1] {
				r.hid.Store(true)
			} else if r.TrackLines && len(line) <= maxHitShown {
				result.markLine(f.Path, n+1)
			}
			hits++
			if first {
				first = false
				in++
			}
		}
	}
	if skipped == 1 {
		note += "; 1 file not searched because its contents were not readable"
	} else if skipped > 1 {
		note += "; " + count(skipped, "file") + " not searched because their contents were not readable"
	}
	if hits == 0 {
		if note += stopped; note != "" {
			note = "(" + strings.TrimPrefix(note, "; ") + ")\n"
		}
		return Result{Text: "no matching lines\n" + note}
	}
	result.Text = b.String() + fmt.Sprintf("(%s in %s%s%s)\n", count(hits, "line"), count(in, "file"), note, stopped)
	return result
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// shorten cuts a line longer than most and says how long it is.
func shorten(line string, most int) string {
	if len(line) <= most {
		return line
	}
	return clip(line, most) + fmt.Sprintf(" ... [cut: the line has %d bytes]", len(line))
}

// clip is the first at most n bytes of s, whole characters.
func clip(s string, n int) string {
	for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:min(n, len(s))]
}

// around is the part of a line that shows its match, which starts at from.
func around(line string, from int) string {
	if len(line) <= maxHitShown {
		return line
	}
	start := max(0, from-maxHitShown/3)
	if start+maxHitShown > len(line) {
		start = len(line) - maxHitShown
	}
	for start < len(line) && !utf8.RuneStart(line[start]) {
		start++
	}
	text, head, tail := clip(line[start:], maxHitShown), "", ""
	if start > 0 {
		head = "..."
	}
	if start+len(text) < len(line) {
		tail = "..."
	}
	return head + text + tail
}
