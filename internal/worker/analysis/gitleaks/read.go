package gitleaks

import (
	"bytes"
	"context"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Read check of the head scan (A117, docs/analyzers/structure.md#gitleaks). The
// ordinary scans read the workspace copy as gitleaks walks it. gitleaks
// neither reports a match across the cut between two pieces of a file
// (sources/file.go and common.go of 8.30.1: a read of 100,000 bytes, then
// up to 25,000 more until a blank line) nor says which files it skipped (a
// default allowlist path, content it sniffs as binary or an archive, a file
// it cannot open). After them, every non-empty UTF-8 text file of the task
// is copied from its manifest-verified snapshot bytes into a scratch tree
// as one or more pieces and scanned once more:
//
//   - a piece is whole lines of at most pieceText bytes, so with the read
//     mark of tree.go it is one piece of gitleaks (decision A116), and each next
//     piece starts late enough that a match that ends on the line it
//     starts on, or that is at most pieceOverlap bytes long, lies whole in
//     the last piece starting at or before it (splitPieces); only that
//     piece's report of it is kept;
//   - every piece ends with the scan's read mark; a file was read only when
//     the mark of each of its pieces is reported on that piece's last line;
//   - a file of gitleaks' default allowlist is copied under a name the
//     allowlist does not match (screenName) and its reports only screen it;
//     in a checksum manifest (HashManifests) the generic rules'
//     (GenericRules) reports are left out.
//
// The reports are mapped back to the snapshot path and lines and join the
// ordinary scan's observations without duplicates (assemble). The copy is
// written, scanned and removed batch by batch; gitleaks stops itself at the
// check's time budget (--timeout), so a budget ends a batch's files as not
// read, never as clean and never as a failed task.

const (
	// pieceText is the largest piece: with its read mark it is one piece of
	// the tested gitleaks (MaxFileBytes).
	pieceText = pieceBytes - markLineBytes
	// pieceOverlap is the least overlap of consecutive pieces: every
	// multi-line rule of the configuration with a bounded length matches at
	// most 1,213 bytes; private-key blocks of RSA 16,384 bits are about
	// 12.6 KB (decision A117; docs/analyzers/structure.md#gitleaks).
	pieceOverlap = 32 << 10
	// readMarkRecordBytes bounds one read-mark record of the report beside
	// its JSON-escaped path.
	readMarkRecordBytes = 192
)

// Budgets of the read check (variables for the tests of several batches
// and of a gitleaks that does not stop at its own budget).
var (
	// readBatchBytes bounds the text copied for one scan.
	readBatchBytes int64 = 32 << 20
	// readCopyBytes bounds the text the read check copies in all.
	readCopyBytes int64 = 2 << 30
	// readGrace is what the executor waits past gitleaks' own --timeout.
	readGrace = 30 * time.Second
	// readClock is the read check's clock for its budget.
	readClock = time.Now
)

// Units of the files the read check did not show read (coverage.units)
// and of the default allowlist files it screened.
const (
	UnitScreenedAllowlist = "screened_default_allowlist"
	UnitFlaggedAllowlist  = "flagged_default_allowlist"
	UnitNotShownRead      = "not_shown_read"
	UnitLineTooLong       = "line_too_long_for_pieces"
	UnitNameUnscreenable  = "allowlist_name_unscreenable"
	UnitReadTimeBudget    = "read_check_time_budget"
	UnitReadSizeBudget    = "read_check_size_budget"
	UnitReadFailed        = "read_check_failed"
)

// Limitations of the read check.
const (
	// LimFilesNotShownRead: a text file in scope was not shown read; it is
	// not a processed file and the stages withhold it.
	LimFilesNotShownRead = "files_not_shown_read"
	// LimAllowlistFlagged: the screen of a default allowlist file reported
	// something; the stages withhold it, the report has no finding.
	LimAllowlistFlagged = "default_allowlist_files_flagged"
	// LimPiecesRead: a file larger than one piece was read as overlapping
	// pieces (the bound of decision A117).
	LimPiecesRead = "large_files_read_in_pieces"
	// LimReadCopyNotRemoved: the scratch copy could not be removed.
	LimReadCopyNotRemoved = "read_copy_not_removed"
)

// Target properties of the read check: obsdoc.PropReadProof says that
// processed_paths are the files the read check showed read (and did not
// flag), not an estimate; PropPieceOverlap is the piece overlap bound of decision A117.
const (
	PropReadProof         = obsdoc.PropReadProof
	ReadProofMarkedPieces = obsdoc.ReadProofMarkedPieces
	PropPieceOverlap      = "piece_overlap_bytes"
)

// execRead names the read check's executions.
const execRead = "gitleaks.read"

// span is one piece of a file: bytes [start, end) whose first line is line.
type span struct{ start, end, line int }

// splitPieces cuts data into pieces of whole lines of at most pieceText
// bytes. A piece [a, b) takes as many whole lines as fit; the next one
// starts at the end v of the last line [u, v) from a on for which the first
// line start at or after v-1+pieceOverlap (or the end of the data) is at
// most b. So every match starting at s in [a, next) that ends on its own
// line or is at most pieceOverlap bytes long ends by b, and piece a holds it
// whole (decision A117). ok is false when some line [u, v) cannot be held so: the
// first line start at or after v-1+pieceOverlap (or the end of the data)
// lies more than pieceText bytes after u. Such a file is not read.
func splitPieces(data []byte) (pieces []span, ok bool) {
	if len(data) <= pieceText {
		return []span{{0, len(data), 1}}, true
	}
	starts := []int{0}
	for i, c := range data {
		if c == '\n' && i+1 < len(data) {
			starts = append(starts, i+1)
		}
	}
	// last is the last line start s with lo < s <= hi, or -1.
	last := func(lo, hi int) int {
		i := sort.SearchInts(starts, hi+1) - 1
		if i >= 0 && starts[i] > lo {
			return starts[i]
		}
		return -1
	}
	// next is the first line start at or after x, or the end of the data.
	next := func(x int) int {
		if i := sort.SearchInts(starts, x); i < len(starts) {
			return starts[i]
		}
		return len(data)
	}
	line := func(off int) int { return sort.SearchInts(starts, off+1) }
	for a := 0; ; {
		if len(data)-a <= pieceText {
			return append(pieces, span{a, len(data), line(a)}), true
		}
		b := last(a, a+pieceText)
		if b < 0 {
			return nil, false
		}
		pieces = append(pieces, span{a, b, line(a)})
		// next(v-1+pieceOverlap) grows with v: take the last line end v
		// whose bound still fits in [a, b).
		na := -1
		for k := sort.SearchInts(starts, a+1); k < len(starts) && starts[k] <= b; k++ {
			if v := starts[k]; next(v-1+pieceOverlap) <= b {
				na = v
			} else {
				break
			}
		}
		if na < 0 {
			return nil, false
		}
		a = na
	}
}

// RulePaths are the path conditions of rules of the gitleaks 8.30.1
// default configuration (config/gitleaks.toml): a screened allowlist file
// keeps how each of them matches.
var RulePaths = compile([]string{
	`(?i)\.php$`,
	`(?i)\.(?:tf|hcl)$`,
	`(?i)\.ya?ml$`,
	`(?i)nuget\.config$`,
	`(?i)(?:^|\/)[^\/]+\.p(?:12|fx)$`,
})

// GenericRules are the rules of the configuration (the gitleaks 8.30.1
// default rules, config/gitleaks.toml) that match by keyword and entropy
// rather than by a provider's token format: generic-api-key is the only
// one. They misfire on the hashes of checksum manifests
// ("golang.org/x/oauth2 v0.21.0 h1:<hash>" has the keyword "auth"), so the
// screen of a HashManifests file leaves their reports out (decision A117).
var GenericRules = []string{"generic-api-key"}

// HashManifests are the file names of the default allowlist
// (AllowlistPaths) whose files are checksum manifests: lines of package
// names, versions and hashes. Every other default allowlist file
// (vendor/, node_modules/, virtualenv lib/, dist-info, go.mod,
// vendor/modules.txt, gradle.lockfile without checksums, images, ...) is
// screened with every rule.
var HashManifests = []string{"deno.lock", "go.sum", "go.work.sum", "npm-shrinkwrap.json", "package-lock.json", "Pipfile.lock",
	"pnpm-lock.yaml", "poetry.lock", "verification-metadata.xml", "yarn.lock"}

// hashManifest reports a default allowlist file named in HashManifests.
func hashManifest(p string) bool {
	return Allowlisted(p) && slices.Contains(HashManifests, path.Base(p))
}

// screenName is the name of a default allowlist file p in the piece
// directory dir: the first candidate the allowlist does not match whose
// RulePaths verdicts are those of p.
func screenName(dir, p string) (string, bool) {
	base := path.Base(p)
	ext := path.Ext(base)
	for _, c := range []string{base, "codeye-" + base, base + ".codeye", strings.ReplaceAll(base, ".", "_") + ext, "codeye-screen" + ext} {
		q := dir + "/" + c
		if c == "" || strings.HasPrefix(c, ".") || Allowlisted(q) {
			continue
		}
		if !slices.ContainsFunc(RulePaths, func(re *regexp.Regexp) bool { return re.MatchString(q) != re.MatchString(p) }) {
			return c, true
		}
	}
	return "", false
}

// readHit is one report of the read check, at the snapshot path and lines,
// with where its record is.
type readHit struct {
	Path, Rule         string
	StartLine, EndLine int
	Exec, StreamSHA256 string
	Index              int
	ByteStart, ByteEnd int64
}

// readFile is one text file of the read check.
type readFile struct {
	Entry       source.Entry
	Allowlisted bool
	// State is the unit of a file not shown read ("" when read).
	State string
	Hits  []readHit
}

// readCheck is the read check's result.
type readCheck struct {
	// Ran: the check started (its files have a state).
	Ran   bool
	Files map[string]*readFile
	// Results are the executions, in order.
	Results []*executor.Result
	// Split: a file was read as more than one piece.
	Split bool
	// RemoveFailed: the scratch copy could not be removed.
	RemoveFailed bool
}

// pieceRef is one written piece.
type pieceRef struct {
	File     *readFile
	Line     int // first snapshot line
	MarkLine int // the mark's line in the piece
	Next     int // first snapshot line of the next piece; 0 for the last
	Read     bool
}

// readArgs is the read check's argv: the ordinary argv of root "." with
// gitleaks' own time budget.
func readArgs(config, ignoreDir, template string, seconds int) []string {
	args := ScanArgs(".", config, ignoreDir, template)
	out := append([]string{}, args[:len(args)-2]...)
	return append(out, "--timeout", strconv.Itoa(seconds), "--", ".")
}

// ignoreSets are the global fingerprints ("path:rule:line") of the
// .gitleaksignore of each scan root, read as gitleaks 8.30 reads them
// (detect.AddGitleaksIgnore): trimmed lines, "#" comments skipped, the path
// of a three-field entry with "\" as "/".
func ignoreSets(snapshotDir string, files []source.Entry, roots []string) map[string]map[string]bool {
	byPath := map[string]source.Entry{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	out := map[string]map[string]bool{}
	for _, root := range roots {
		e, ok := byPath[IgnoreFile(root)]
		if !ok {
			continue
		}
		b, err := govet.ReadSnapshotFile(snapshotDir, e.Path)
		if err != nil || obsdoc.SHA256Hex(b) != e.SHA256 {
			continue
		}
		set := map[string]bool{}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			s := strings.Split(line, ":")
			if len(s) == 3 {
				s[0] = strings.ReplaceAll(s[0], `\`, "/")
			}
			set[strings.Join(s, ":")] = true
		}
		out[root] = set
	}
	return out
}

// ignored reports a report every scan root holding p ignores by its
// fingerprint, as the ordinary scans would have.
func ignored(sets map[string]map[string]bool, roots []string, p, rule string, line int) bool {
	fp := p + ":" + rule + ":" + strconv.Itoa(line)
	held := false
	for _, r := range roots {
		if r != "." && p != r && !strings.HasPrefix(p, r+"/") {
			continue
		}
		held = true
		if !sets[r][fp] {
			return false
		}
	}
	return held
}

// readOrder puts the files a stage may show a model first (envdoc.ModelInputPath),
// then the others, each by path.
func readOrder(files []*readFile) {
	sort.SliceStable(files, func(a, b int) bool {
		ma, mb := envdoc.ModelInputPath(files[a].Entry.Path), envdoc.ModelInputPath(files[b].Entry.Path)
		if ma != mb {
			return ma
		}
		return files[a].Entry.Path < files[b].Entry.Path
	})
}

// estimatePieces bounds the pieces of a file of size bytes.
func estimatePieces(size int64) int64 {
	if size <= pieceText {
		return 1
	}
	return 2 * (size/(pieceText-pieceOverlap) + 1)
}

// batches groups the files (in order) for one scan each: at most
// readBatchBytes of text (a larger file alone) and read-mark records of at
// most a quarter of the stdout limit. Files past readCopyBytes in all are
// left out (UnitReadSizeBudget).
func batches(files []*readFile, stdoutLimit int64) [][]*readFile {
	var out [][]*readFile
	var cur []*readFile
	var bytesNow, marksNow, total int64
	for _, f := range files {
		size := *f.Entry.Size
		if total+size > readCopyBytes {
			f.State = UnitReadSizeBudget
			continue
		}
		marks := estimatePieces(size) * (readMarkRecordBytes + 6*int64(len(f.Entry.Path)+32))
		if marks > stdoutLimit/4 {
			f.State = UnitReadSizeBudget
			continue
		}
		total += size
		if len(cur) > 0 && (bytesNow+size > readBatchBytes || marksNow+marks > stdoutLimit/4) {
			out = append(out, cur)
			cur, bytesNow, marksNow = nil, 0, 0
		}
		cur = append(cur, f)
		bytesNow += size
		marksNow += marks
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// readExecName is the execution of batch i of n.
func readExecName(i, n int) string {
	if n == 1 {
		return execRead
	}
	return execRead + ".b" + pad(i+1)
}

// writePieces writes the pieces of the batch's files into tree and returns
// them by tree path. A file that cannot be read from the snapshot, cut or
// named gets its State.
func writePieces(snapshotDir, tree, mark string, batch []*readFile, index map[*readFile]int) (map[string]*pieceRef, bool) {
	refs := map[string]*pieceRef{}
	split := false
	for _, f := range batch {
		data, err := govet.ReadSnapshotFile(snapshotDir, f.Entry.Path)
		if err != nil || obsdoc.SHA256Hex(data) != f.Entry.SHA256 {
			f.State = UnitReadFailed
			continue
		}
		spans, ok := splitPieces(data)
		if !ok {
			f.State = UnitLineTooLong
			continue
		}
		split = split || len(spans) > 1
		var written []string
		for k, sp := range spans {
			rel := "p" + strconv.Itoa(k) + "/" + f.Entry.Path
			if f.Allowlisted || Allowlisted(rel) {
				dir := "a" + strconv.Itoa(index[f]) + "." + strconv.Itoa(k)
				name, ok := screenName(dir, f.Entry.Path)
				if !ok {
					f.State = UnitNameUnscreenable
					break
				}
				rel = dir + "/" + name
			}
			text := data[sp.start:sp.end]
			var b bytes.Buffer
			b.Grow(len(text) + markLineBytes)
			b.Write(text)
			if len(text) > 0 && text[len(text)-1] != '\n' {
				b.WriteByte('\n')
			}
			markLine := bytes.Count(b.Bytes(), []byte("\n")) + 1
			b.WriteString(mark + "\n")
			p := filepath.Join(tree, filepath.FromSlash(rel))
			if os.MkdirAll(filepath.Dir(p), 0o700) != nil || writeScratch(p, b.Bytes()) != nil {
				// Two snapshot paths one file system cannot tell apart.
				f.State = UnitReadFailed
				break
			}
			next := 0
			if k+1 < len(spans) {
				next = spans[k+1].line
			}
			refs[rel] = &pieceRef{File: f, Line: sp.line, MarkLine: markLine, Next: next}
			written = append(written, rel)
		}
		if f.State != "" {
			for _, rel := range written {
				delete(refs, rel)
			}
		}
	}
	return refs, split
}

// writeScratch creates p with data and no sync: the copy is scratch that
// nothing reads after the scan, so durability buys nothing.
func writeScratch(p string, data []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// orderReadStdout puts the report records of a read check scan in byte
// order before the stream is stored: gitleaks prints them as its workers
// finish, so the same input gave different streams. The rule moves whole
// record lines and keeps the trailer last; a stream that is not records
// and one trailer line ending with a newline stays as captured.
func orderReadStdout(r *executor.Result) {
	if r == nil || r.Stdout.Truncated || r.Stdout.Incomplete {
		return
	}
	b := r.Stdout.Data
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return
	}
	lines := bytes.Split(b[:len(b)-1], []byte("\n"))
	n := len(lines)
	if !bytes.HasPrefix(lines[n-1], []byte(`{"codeye_end":`)) {
		return
	}
	for _, l := range lines[:n-1] {
		if !bytes.HasPrefix(l, []byte(`{"rule":`)) {
			return
		}
	}
	slices.SortFunc(lines[:n-1], bytes.Compare)
	r.Stdout.Data = append(bytes.Join(lines, []byte("\n")), '\n')
}

// batchVerdict reads one batch's execution: "" when gitleaks ran to its
// end and its whole report was read (the mark records and reports are then
// applied to refs), else the files' unit.
func batchVerdict(res *executor.Result, refs map[string]*pieceRef, exec string) (string, []readHit) {
	if res == nil || pack.Stoppable(res) || !pack.StreamsComplete(res) {
		return UnitReadFailed, nil
	}
	code := pack.ExitCode(res)
	if code == 1 && bytes.Contains(res.Stderr.Data, []byte("context deadline exceeded")) {
		// gitleaks stopped itself at --timeout: a piece may have been
		// matched by some rules only, so none of its marks counts.
		return UnitReadTimeBudget, nil
	}
	st := parseStdout(res.Stdout.Data)
	lg := parseStderr(res.Stderr.Data)
	n := len(st.Findings)
	if (code != 0 && code != ExitCodeLeaks) || lg.Other > 0 || !lg.Scanned || st.Trailer != n || st.ShapeErrors != 0 || st.UnparsedBytes != 0 || st.Records != n ||
		(code == 0) != (n == 0) || (code == 0 && !lg.NoLeaks) || (code == ExitCodeLeaks && lg.Leaks != n) {
		return UnitReadFailed, nil
	}
	sha := obsdoc.SHA256Hex(res.Stdout.Data)
	type keep struct {
		ref *pieceRef
		f   finding
	}
	var reports []keep
	for _, f := range st.Findings {
		ref, ok := refs[filepath.ToSlash(strings.TrimPrefix(f.File, "./"))]
		if !ok {
			// A report about a file it was not given: nothing it said counts.
			return UnitReadFailed, nil
		}
		if f.Rule == readMarkRule {
			if f.StartLine == ref.MarkLine && f.EndLine == ref.MarkLine {
				ref.Read = true
			}
			continue
		}
		reports = append(reports, keep{ref, f})
	}
	var hits []readHit
	for _, k := range reports {
		ref, f := k.ref, k.f
		if f.StartLine >= ref.MarkLine {
			// Inside the mark CODEYE appended, not the file's text.
			continue
		}
		start := ref.Line + f.StartLine - 1
		end := ref.Line + min(f.EndLine, ref.MarkLine-1) - 1
		if ref.Next > 0 && start >= ref.Next {
			// The next piece holds this start and reports the match whole.
			continue
		}
		hits = append(hits, readHit{Path: ref.File.Entry.Path, Rule: f.Rule, StartLine: start, EndLine: end, Exec: exec, StreamSHA256: sha,
			Index: f.Index, ByteStart: f.ByteStart, ByteEnd: f.ByteEnd})
	}
	return "", hits
}

// runReadCheck copies, scans and removes the text files of the task batch
// by batch (A117). texts are the snapshot files to check (non-empty UTF-8
// text); roots are the ordinary scan roots, whose ignore files apply.
func (a *Analyzer) runReadCheck(ctx context.Context, r *anypack.Run, runner executor.Runner, texts []source.Entry, all []source.Entry, roots []string) *readCheck {
	rc := &readCheck{Ran: true, Files: map[string]*readFile{}}
	var order []*readFile
	index := map[*readFile]int{}
	for i, e := range texts {
		f := &readFile{Entry: e, Allowlisted: Allowlisted(e.Path)}
		rc.Files[e.Path] = f
		order = append(order, f)
		index[f] = i
	}
	fail := func(files []*readFile, unit string) {
		for _, f := range files {
			if f.State == "" {
				f.State = unit
			}
		}
	}
	dir, err := r.Mkdir("read")
	if err != nil {
		fail(order, UnitReadFailed)
		return rc
	}
	keep := false
	defer func() {
		if !keep && os.RemoveAll(dir) != nil {
			rc.RemoveFailed = true
		}
	}()
	mark, err := newReadMark()
	conf, ignore := filepath.Join(dir, "conf"), filepath.Join(dir, "conf", "ignore")
	cfg, tmpl := filepath.Join(conf, "codeye-gitleaks.toml"), filepath.Join(conf, "report.tmpl")
	if err != nil || os.Mkdir(conf, 0o700) != nil || os.Mkdir(ignore, 0o700) != nil ||
		analysis.WriteFileExclusive(cfg, []byte(readMarkConfig(mark))) != nil || analysis.WriteFileExclusive(tmpl, []byte(Template)) != nil {
		fail(order, UnitReadFailed)
		return rc
	}
	readOrder(order)
	groups := batches(order, a.cfg.StdoutLimit)
	sets := ignoreSets(r.Job.Snapshot.SnapshotDir, all, roots)
	deadline := readClock().Add(a.cfg.Timeout)
	env := a.tool.Env(nil)
	outOfTime := func(i int) bool {
		if deadline.Sub(readClock()) >= time.Second {
			return false
		}
		for _, b := range groups[i:] {
			fail(b, UnitReadTimeBudget)
		}
		return true
	}
	for i, batch := range groups {
		if outOfTime(i) {
			break
		}
		tree := filepath.Join(dir, "b"+pad(i+1))
		if os.Mkdir(tree, 0o700) != nil {
			fail(batch, UnitReadFailed)
			continue
		}
		refs, split := writePieces(r.Job.Snapshot.SnapshotDir, tree, mark, batch, index)
		rc.Split = rc.Split || split
		name := readExecName(i, len(groups))
		var res *executor.Result
		// The budget left is taken after the copy is written, so writing
		// never runs the scan past the shared limit.
		if len(refs) > 0 && outOfTime(i) {
			if os.RemoveAll(tree) != nil {
				rc.RemoveFailed = true
			}
			break
		}
		if len(refs) > 0 {
			left := deadline.Sub(readClock())
			spec := r.Spec(a.tool, env, left+readGrace, a.cfg.StdoutLimit, a.cfg.StderrLimit, readArgs(cfg, ignore, tmpl, int(left/time.Second))...)
			spec.WorkspaceRoot, spec.Dir = dir, tree
			res = r.ExecOrdered(ctx, runner, name, spec, orderReadStdout)
			rc.Results = append(rc.Results, res)
		}
		if res != nil && res.Cleanup == executor.CleanupUncertain {
			// The copy stays for inspection with the recovery record.
			keep = true
			fail(order, UnitReadFailed)
			return rc
		}
		if os.RemoveAll(tree) != nil {
			rc.RemoveFailed = true
		}
		if len(refs) == 0 {
			continue
		}
		verdict, hits := batchVerdict(res, refs, name)
		if verdict != "" {
			fail(batch, verdict)
			if res == nil || pack.Stoppable(res) {
				for _, b := range groups[i+1:] {
					fail(b, UnitReadFailed)
				}
				break
			}
			continue
		}
		for _, ref := range refs {
			if !ref.Read && ref.File.State == "" {
				ref.File.State = UnitNotShownRead
			}
		}
		for _, h := range hits {
			f := rc.Files[h.Path]
			switch {
			case f.Allowlisted && hashManifest(h.Path) && slices.Contains(GenericRules, h.Rule):
				// Hashes of a checksum manifest, not a provider's token.
				continue
			case !f.Allowlisted && ignored(sets, roots, h.Path, h.Rule, h.StartLine):
				// The repository's .gitleaksignore applies to findings as in
				// the ordinary scans. It never clears a default allowlist
				// file's screen, which makes no finding (decision A117).
				continue
			}
			f.Hits = append(f.Hits, h)
		}
	}
	return rc
}
