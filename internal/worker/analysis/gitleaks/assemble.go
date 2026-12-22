package gitleaks

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Task reasons of the gitleaks adapter.
const (
	ReasonNotRun         = "gitleaks_not_run"
	ReasonFailed         = "gitleaks_failed"
	ReasonExitMismatch   = "exit_status_mismatch"
	ReasonScanIncomplete = "scan_incomplete"
	// ReasonConfigRejected: repository configuration gitleaks would read
	// names a path outside the workspace copy.
	ReasonConfigRejected = "repository_config_rejected"
	// ReasonOutsideSnapshot: gitleaks reported a file that is not one of the
	// selected snapshot files; the record is dropped, its path not kept.
	ReasonOutsideSnapshot = "result_outside_snapshot"
)

// Limitation codes.
const (
	LimHistoryNotScanned    = "history_not_scanned"
	LimSecretValuesWithheld = "secret_values_withheld"
	LimIgnoreFileHonored    = "repository_ignore_file_honored"
	LimBinaryNotClaimed     = "binary_files_not_claimed_processed"
	// LimIgnoreFileRejected names the refused option: a scan root's
	// .gitleaksignore (its entries are never recorded).
	LimIgnoreFileRejected = "rejected_option_gitleaksignore"
	// LimSecretNamedFlagged: the acquisition's scan reported a secret in a
	// file the snapshot withholds for its name (secret_named_files).
	LimSecretNamedFlagged = "secret_named_files_flagged"
	// LimSecretNamedNotScanned: a file or directory the snapshot withholds
	// for its name was not scanned (secret_named_files says why).
	LimSecretNamedNotScanned = "secret_named_files_not_scanned"
	// LimColumnsNotRecorded: gitleaks 8.30.1 reports byte columns one too
	// high on every line after a file's first (measured on small files,
	// TestCapturedColumnsAreOffByOne); its behaviour across the read
	// boundaries of large files was not measured, so observations keep the
	// line range only.
	LimColumnsNotRecorded = "secret_columns_not_recorded"
)

// Coverage unit states (files).
const (
	UnitScannedText = "scanned_text"
	UnitEmpty       = "skipped_empty"
	UnitAllowlisted = "skipped_default_allowlist"
	UnitNotText     = "not_text"
)

// RuleIDPattern bounds rule IDs of the CODEYE configuration (gitleaks'
// built-in rule names).
var RuleIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// Message is the fixed observation text of a rule: it names the rule and
// carries no secret material, no entropy and no position, so the
// fingerprint (analyzer, rule, path, message) never depends on the secret.
func Message(rule string) string {
	return "secret detected by gitleaks rule " + rule + " (value withheld)"
}

// record is one template record.
type record struct {
	Rule        *string  `json:"rule"`
	File        *string  `json:"file"`
	Symlink     *string  `json:"symlink"`
	StartLine   *int     `json:"start_line"`
	EndLine     *int     `json:"end_line"`
	StartColumn *int     `json:"start_column"`
	EndColumn   *int     `json:"end_column"`
	Entropy     *float64 `json:"entropy"`
	ValueBefore *int     `json:"value_before"`
	ValueAfter  *int     `json:"value_after"`
	LineBefore  *int     `json:"line_before"`
	LineAfter   *int     `json:"line_after"`
}

// around are the bytes of a match before and after its value, and those of
// the lines it stands in.
type around struct{ Before, After, LineBefore, LineAfter int }

func (r record) around() *around {
	if r.ValueBefore == nil || r.ValueAfter == nil || r.LineBefore == nil || r.LineAfter == nil {
		return nil
	}
	return &around{*r.ValueBefore, *r.ValueAfter, *r.LineBefore, *r.LineAfter}
}

type trailer struct {
	End      *bool `json:"codeye_end"`
	Findings *int  `json:"findings"`
}

type finding struct {
	Rule, File                                 string
	StartLine, EndLine, StartColumn, EndColumn int
	Entropy                                    float64
	// Around are the bytes around the value, nil when the record does not say.
	Around             *around
	Index              int
	ByteStart, ByteEnd int64
}

type stream struct {
	Findings      []finding
	Trailer       int // -1 when missing
	Records       int
	UnparsedBytes int64
	ShapeErrors   int
}

// parseStdout reads the CODEYE template output strictly: one object per
// line, known fields only, the trailer last.
func parseStdout(b []byte) stream {
	st := stream{Trailer: -1}
	var off int64
	for _, raw := range strings.SplitAfter(string(b), "\n") {
		start := off
		off += int64(len(raw))
		line := strings.TrimRight(raw, "\r\n")
		if line == "" {
			continue
		}
		if !strings.HasSuffix(raw, "\n") || st.Trailer >= 0 {
			st.UnparsedBytes += int64(len(raw))
			continue
		}
		if strings.HasPrefix(line, `{"codeye_end"`) {
			var t trailer
			if strictDecode(line, &t) != nil || t.End == nil || !*t.End || t.Findings == nil || *t.Findings < 0 {
				st.ShapeErrors++
				continue
			}
			st.Trailer = *t.Findings
			continue
		}
		var rec record
		if err := strictDecode(line, &rec); err != nil {
			st.UnparsedBytes += int64(len(raw))
			continue
		}
		st.Records++
		if rec.Rule == nil || rec.File == nil || rec.Symlink == nil || rec.StartLine == nil || rec.EndLine == nil || rec.StartColumn == nil || rec.EndColumn == nil || rec.Entropy == nil ||
			!RuleIDPattern.MatchString(*rec.Rule) || *rec.Symlink != "" || *rec.StartLine < 1 || *rec.EndLine < *rec.StartLine || *rec.StartColumn < 0 || *rec.EndColumn < 0 {
			st.ShapeErrors++
			continue
		}
		st.Findings = append(st.Findings, finding{Rule: *rec.Rule, File: *rec.File, StartLine: *rec.StartLine, EndLine: *rec.EndLine,
			StartColumn: *rec.StartColumn, EndColumn: *rec.EndColumn, Entropy: *rec.Entropy, Around: rec.around(), Index: st.Records - 1, ByteStart: start, ByteEnd: start + int64(len(line))})
	}
	return st
}

func strictDecode(line string, v any) error {
	d := json.NewDecoder(strings.NewReader(line))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.More() {
		return errTrailing
	}
	return nil
}

var errTrailing = errors.New("trailing data after the record")

// stderr of gitleaks 8.30 with --no-color at log level info.
var (
	logLine     = regexp.MustCompile(`^[0-9]{1,2}:[0-9]{2}(?:AM|PM) (TRC|DBG|INF|WRN|ERR|FTL) (.*)$`)
	scannedLine = regexp.MustCompile(`^scanned ~([0-9]+) bytes \(.*\) in .+$`)
	leaksLine   = regexp.MustCompile(`^leaks found: ([0-9]+)$`)
)

type logs struct {
	Scanned bool
	NoLeaks bool
	Leaks   int // -1 when not reported
	Other   int // any other line (skipped files, partial scan, fatal errors)
}

func parseStderr(b []byte) logs {
	l := logs{Leaks: -1}
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := logLine.FindStringSubmatch(line)
		switch {
		case m == nil:
			l.Other++
		case m[1] == "INF" && scannedLine.MatchString(m[2]):
			l.Scanned = true
		case m[1] == "INF" && m[2] == "no leaks found":
			l.NoLeaks = true
		case m[1] == "WRN" && leaksLine.MatchString(m[2]):
			l.Leaks, _ = strconv.Atoi(leaksLine.FindStringSubmatch(m[2])[1])
		default:
			l.Other++
		}
	}
	return l
}

type scan struct {
	Root, Exec string
	Result     *executor.Result
}

type assembleInput struct {
	TaskKey, ManifestDigest string
	Patterns                []string
	Files                   []source.Entry
	Roots                   []string
	Text                    map[string]anypack.TextState
	Version                 *executor.Result
	Scans                   []scan
	Executions              []analysis.Execution
	Drift                   []string
	Resolver                *anypack.Resolver
	Cancelled               bool
	ScratchFailed           bool
	// Integrity: a selected snapshot file could not be read or does not
	// match its manifest SHA-256; nothing was started.
	Integrity bool
	// ConfigRejected: a scan root's .gitleaksignore names a path outside
	// the workspace copy; Linked: a scan root holds a link. Nothing started.
	ConfigRejected, Linked bool
	// Read is the read check (A117); nil when the scans did not end so
	// that it ran.
	Read *readCheck
	// SecretNamed is the acquisition's scan of the files withheld for a
	// secret-like name (A159); nil when there is none.
	SecretNamed *source.WithheldScan
	// Public classifies public-by-design values (A158); its detections are
	// dropped only after a complete scan with a read check.
	Public *publicValues
}

// assemble builds the envelope and decides the task outcome. Beside it, and
// never in it, it returns where the values of the observations stand
// (analysis.TaskResult.SecretSpans): those of a scan by a tested gitleaks the
// read check agrees with, once both ended well.
func assemble(in assembleInput) (obsdoc.Document, map[string]analysis.SecretSpan) {
	doc := obsdoc.New(Descriptor().Analyzer(), obsdoc.Component{ID: Name, Version: AdapterVersion},
		obsdoc.Component{ID: ParserID, Version: ParserVersion}, in.TaskKey, in.ManifestDigest)
	doc.Module.Dir = anypack.ModuleDir
	doc.Patterns = append([]string{}, in.Patterns...)
	doc.Tool.Name = Tool
	byPath := map[string]source.Entry{}
	for _, f := range in.Files {
		byPath[f.Path] = f
	}
	// --config replaces a repository .gitleaks.toml and --ignore-gitleaks-allow
	// turns inline gitleaks:allow off, but gitleaks always reads the
	// .gitleaksignore of a scan root (measured): repository configuration is
	// honored and bound to that file's manifest digest.
	configFiles := []obsdoc.ConfigFile{}
	for _, root := range in.Roots {
		if e, ok := byPath[IgnoreFile(root)]; ok {
			configFiles = append(configFiles, obsdoc.ConfigFile{Path: e.Path, SHA256: e.SHA256})
		}
	}
	sort.Slice(configFiles, func(a, b int) bool { return configFiles[a].Path < configFiles[b].Path })
	doc.RulePack = obsdoc.RulePack{ID: RulePackID, Version: RulePackVersion, Selection: append([]string{}, Selection...),
		RepositoryConfig: obsdoc.RepoConfigHonored, SourceSuppressions: obsdoc.SuppressDisabled, ConfigFiles: configFiles, UnreportedSuppressionRules: []string{}}
	doc.Target.Properties = map[string]string{"source": "workspace_directory", "history": "not_scanned", "archive_depth": "0", "decode_depth": "5"}
	doc.Coverage.Unit = "file"
	doc.Coverage.FilesInScope = anypack.Ptr(len(in.Files))
	doc.Executions = anypack.ExecutionsOf(in.Executions)
	lims := []string{LimHistoryNotScanned, LimSecretValuesWithheld, LimColumnsNotRecorded}
	if len(configFiles) > 0 {
		lims = append(lims, LimIgnoreFileHonored)
	}
	doc.WorkspaceDrift = append([]string{}, in.Drift...)
	if len(in.Drift) > 0 {
		lims = append(lims, anypack.ReasonWorkspaceDrift)
	}
	var o anypack.Outcome
	results := []*executor.Result{in.Version}
	for _, s := range in.Scans {
		results = append(results, s.Result)
	}
	if in.Read != nil {
		// A read check batch gitleaks stopped at its own budget exits; one
		// the executor had to stop, or whose cleanup is uncertain, fails the
		// task like a scan.
		results = append(results, in.Read.Results...)
	}
	o.Executions(in.Cancelled, results...)
	if in.Read != nil {
		for _, res := range in.Read.Results {
			if res != nil && !pack.StreamsComplete(res) {
				o.Fail(domain.TaskFailed, anypack.ReasonOutputTruncated, obsdoc.ExitExecutionError)
			}
		}
		if in.Read.RemoveFailed {
			lims = append(lims, LimReadCopyNotRemoved)
			o.Fail(domain.TaskFailed, analysis.ReasonHandlerError, obsdoc.ExitExecutionError)
		}
	}
	switch {
	case in.Integrity:
		o.Fail(domain.TaskFailed, anypack.ReasonSnapshotIntegrity, obsdoc.ExitNotRun)
	case in.ConfigRejected:
		// The option is named (limitation), the value never recorded.
		lims = append(lims, LimIgnoreFileRejected)
		o.Fail(domain.TaskFailed, ReasonConfigRejected, obsdoc.ExitNotRun)
	case in.Linked:
		o.Fail(domain.TaskFailed, anypack.ReasonWorkspaceLink, obsdoc.ExitNotRun)
	case in.ScratchFailed:
		o.Fail(domain.TaskFailed, analysis.ReasonHandlerError, obsdoc.ExitNotRun)
	}
	toolOK := false
	if in.Version != nil && pack.ExitedZero(in.Version) {
		if v, ok := ParseVersion(in.Version.Stdout.Data); ok {
			toolOK = true
			doc.Tool.Version, doc.Tool.VersionTested = anypack.Ptr(v), VersionTested(v)
			if !doc.Tool.VersionTested {
				lims = append(lims, "tool_version_untested")
			}
		}
	}
	if in.Version != nil && !toolOK {
		o.Fail(domain.TaskFailed, anypack.ReasonToolVersion, obsdoc.ExitConfigurationError)
	}
	if len(in.Scans) != len(in.Roots) || len(in.Roots) == 0 {
		o.Fail(domain.TaskFailed, ReasonNotRun, obsdoc.ExitNotRun)
	}
	if len(in.Drift) > 0 {
		o.Fail(domain.TaskFailed, anypack.ReasonWorkspaceDrift, obsdoc.ExitExecutionError)
	}
	records := 0
	ordinals := map[string]int{}
	// candidates are the observations of scan records whose matched value
	// is public by design (A158), by index. They are dropped only after a
	// complete scan whose read check proved the file read; otherwise they
	// stay observations.
	candidates := map[int]bool{}
	// spans are the values' places by observation.
	spans := map[int]analysis.SecretSpan{}
	// seen holds the scans' observations by file, rule and start line, so a
	// read check report of the same match adds nothing; ends are their end
	// lines. A match whose last line crosses a cut of the scans is reported
	// there ending on its first line: the read check's fuller range replaces
	// it (decision A117).
	seen := map[string][]int{}
	ends := map[int]int{}
	place := func(file, rule string, start int) string {
		return file + "\x00" + rule + "\x00" + strconv.Itoa(start)
	}
	for _, s := range in.Scans {
		res := s.Result
		if res == nil {
			continue
		}
		dropped := 0
		st := parseStdout(res.Stdout.Data)
		lg := parseStderr(res.Stderr.Data)
		records += st.Records
		doc.Parse.Records += st.Records
		doc.Parse.UnparsedBytes += st.UnparsedBytes
		doc.Parse.ShapeErrors += st.ShapeErrors
		parsed := st.UnparsedBytes == 0 && st.ShapeErrors == 0 && st.Trailer == len(st.Findings)
		if st.Trailer != len(st.Findings) {
			doc.Parse.DecodeError = "report trailer does not match the records"
		}
		if !pack.StreamsComplete(res) {
			o.Fail(domain.TaskFailed, anypack.ReasonOutputTruncated, obsdoc.ExitExecutionError)
		}
		code := pack.ExitCode(res)
		switch {
		case code == 1, lg.Other > 0:
			// A fatal error, a skipped file or directory, or a partial scan
			// (all exit 1 or log a warning): the scan did not cover the root.
			doc.ToolErrors = append(doc.ToolErrors, obsdoc.ToolError{Execution: s.Exec, Kind: "scan_incomplete", Unit: s.Root, Message: "gitleaks reported an error or a skipped path for this scan root"})
			o.Fail(domain.TaskFailed, ReasonScanIncomplete, obsdoc.ExitExecutionError)
		case code != 0 && code != ExitCodeLeaks:
			o.Fail(domain.TaskFailed, ReasonFailed, obsdoc.ExitExecutionError)
		case !parsed:
			o.Fail(domain.TaskFailed, anypack.ReasonOutputUnparsed, obsdoc.ExitExecutionError)
		case !lg.Scanned,
			code == 0 && (!lg.NoLeaks || len(st.Findings) != 0),
			code == ExitCodeLeaks && (lg.Leaks != len(st.Findings) || len(st.Findings) == 0):
			// The exit status, the log summary and the records must agree.
			o.Fail(domain.TaskFailed, ReasonExitMismatch, obsdoc.ExitExecutionError)
		}
		stdoutSHA := obsdoc.SHA256Hex(res.Stdout.Data)
		for _, f := range st.Findings {
			file := f.File
			if runtime.GOOS == "windows" {
				file = filepath.ToSlash(file)
			}
			file = strings.TrimPrefix(file, "./")
			if _, ok := byPath[file]; !ok || domain.ValidateEvidencePath(file) != nil {
				// Not a selected snapshot file (outside the copy or never
				// selected): nothing of the record is kept.
				dropped++
				continue
			}
			msg := Message(f.Rule)
			// Columns are parsed for the record shape but not kept
			// (LimColumnsNotRecorded): 0 is "not recorded".
			pos := file + ":" + strconv.Itoa(f.StartLine) + ":0"
			end := file + ":" + strconv.Itoa(f.EndLine) + ":0"
			tuple := strings.Join([]string{file, f.Rule, pos, end, msg}, "\x00")
			ord := ordinals[tuple]
			ordinals[tuple]++
			pathPtr, loc, state := in.Resolver.Resolve(file, f.StartLine, f.EndLine, 0, 0)
			doc.Observations = append(doc.Observations, obsdoc.Observation{ID: obsdoc.ObservationID(AnalyzerID, anypack.ModuleDir, file, f.Rule, pos, end, msg, ord),
				RuleID: f.Rule, Category: "security", RawMessage: msg, Path: pathPtr, Location: loc, LocationState: state, Related: []obsdoc.Related{},
				RawRef: obsdoc.RawRef{Execution: s.Exec, Stream: "stdout", StreamSHA256: stdoutSHA, RecordIndex: f.Index, ByteStart: f.ByteStart, ByteEnd: f.ByteEnd},
				Unit:   file})
			k := place(file, f.Rule, f.StartLine)
			seen[k] = append(seen[k], len(doc.Observations)-1)
			ends[len(doc.Observations)-1] = f.EndLine
			if in.Public.Public(file, f.Rule, f.StartLine, f.EndLine, f.StartColumn, f.EndColumn) {
				candidates[len(doc.Observations)-1] = true
			}
			if s, ok := in.Public.valueSpan(file, f); ok {
				spans[len(doc.Observations)-1] = s
			}
		}
		if dropped > 0 {
			doc.ToolErrors = append(doc.ToolErrors, obsdoc.ToolError{Execution: s.Exec, Kind: "result_outside_snapshot", Unit: s.Root,
				Message: "gitleaks reported " + strconv.Itoa(dropped) + " result(s) for files outside the selected snapshot files (paths not recorded)"})
			o.Fail(domain.TaskFailed, ReasonOutsideSnapshot, obsdoc.ExitExecutionError)
		}
	}
	// Reports of the read check beyond the scans' observations of the same
	// match (a match across a cut of the scans, decision A117) become observations
	// of their own, in path, line and rule order after the scans'.
	var extra []readHit
	if in.Read != nil {
		for _, f := range in.Read.Files {
			if !f.Allowlisted {
				extra = append(extra, f.Hits...)
			}
		}
	}
	sort.Slice(extra, func(a, b int) bool {
		x, y := extra[a], extra[b]
		if x.Path != y.Path {
			return x.Path < y.Path
		}
		if x.StartLine != y.StartLine {
			return x.StartLine < y.StartLine
		}
		if x.EndLine != y.EndLine {
			return x.EndLine < y.EndLine
		}
		if x.Rule != y.Rule {
			return x.Rule < y.Rule
		}
		if x.Exec != y.Exec {
			return x.Exec < y.Exec
		}
		return x.Index < y.Index
	})
	for _, h := range extra {
		if _, ok := byPath[h.Path]; !ok || !RuleIDPattern.MatchString(h.Rule) {
			continue
		}
		replace := -1
		if k := place(h.Path, h.Rule, h.StartLine); len(seen[k]) > 0 {
			i := seen[k][0]
			seen[k] = seen[k][1:]
			if h.EndLine <= ends[i] {
				continue
			}
			replace = i
		}
		msg := Message(h.Rule)
		pos := h.Path + ":" + strconv.Itoa(h.StartLine) + ":0"
		end := h.Path + ":" + strconv.Itoa(h.EndLine) + ":0"
		tuple := strings.Join([]string{h.Path, h.Rule, pos, end, msg}, "\x00")
		ord := ordinals[tuple]
		ordinals[tuple]++
		pathPtr, loc, state := in.Resolver.Resolve(h.Path, h.StartLine, h.EndLine, 0, 0)
		ob := obsdoc.Observation{ID: obsdoc.ObservationID(AnalyzerID, anypack.ModuleDir, h.Path, h.Rule, pos, end, msg, ord),
			RuleID: h.Rule, Category: "security", RawMessage: msg, Path: pathPtr, Location: loc, LocationState: state, Related: []obsdoc.Related{},
			RawRef: obsdoc.RawRef{Execution: h.Exec, Stream: "stdout", StreamSHA256: h.StreamSHA256, RecordIndex: h.Index, ByteStart: h.ByteStart, ByteEnd: h.ByteEnd},
			Unit:   h.Path}
		if replace >= 0 {
			// A longer match than the scan's: not the classified value.
			doc.Observations[replace] = ob
			delete(candidates, replace)
			delete(spans, replace)
			continue
		}
		doc.Observations = append(doc.Observations, ob)
	}
	// A report the read check did not make is not one two scans agree on.
	for _, left := range seen {
		for _, i := range left {
			delete(spans, i)
		}
	}
	values := map[string]analysis.SecretSpan{}
	for i, s := range spans {
		values[doc.Observations[i].ID] = s
	}
	// processed_paths are claimed fail-closed. With the read check (A117)
	// they are the files it showed read and did not flag; without one
	// (the scans did not end, so the task fails) the non-empty valid UTF-8
	// text without NUL bytes outside the default allowlist.
	// Public values are dropped only when every scan ended, nothing has
	// failed and the read check proved the file read whole; their files are
	// recorded so the secrets screen withholds them on every outcome.
	public := map[string]bool{}
	if in.Read != nil && !o.Failed() && len(candidates) > 0 {
		kept := doc.Observations[:0]
		for i, ob := range doc.Observations {
			if rf := in.Read.Files[ob.Unit]; candidates[i] && rf != nil && rf.State == "" && !rf.Allowlisted {
				public[ob.Unit] = true
				delete(values, ob.ID)
				continue
			}
			kept = append(kept, ob)
		}
		doc.Observations = kept
	}
	units := map[string]int{}
	processed := []string{}
	proven := 0
	observed := map[string]bool{}
	for _, o := range doc.Observations {
		observed[o.Unit] = true
	}
	for _, f := range in.Files {
		var rf *readFile
		if in.Read != nil {
			rf = in.Read.Files[f.Path]
		}
		switch {
		case f.Size != nil && *f.Size == 0:
			units[UnitEmpty]++
		case in.Text[f.Path] != anypack.TextUTF8 && Allowlisted(f.Path):
			units[UnitAllowlisted]++
		case in.Text[f.Path] != anypack.TextUTF8:
			units[UnitNotText]++
		case in.Read == nil && Allowlisted(f.Path):
			units[UnitAllowlisted]++
		case in.Read == nil:
			units[UnitScannedText]++
			processed = append(processed, f.Path)
		case rf == nil:
			units[UnitNotShownRead]++
		case rf.State != "":
			units[rf.State]++
		case public[f.Path] && !observed[f.Path]:
			// Read, and every detection a public value: not reported and not
			// claimed processed, so the model never reads it either.
			proven++
			units[UnitPublicValue]++
		case rf.Allowlisted && len(rf.Hits) > 0:
			proven++
			units[UnitFlaggedAllowlist]++
		case rf.Allowlisted:
			proven++
			units[UnitScreenedAllowlist]++
			processed = append(processed, f.Path)
		default:
			proven++
			units[UnitScannedText]++
			processed = append(processed, f.Path)
		}
	}
	if units[UnitNotText] > 0 {
		lims = append(lims, LimBinaryNotClaimed)
	}
	if w := in.SecretNamed; w != nil && len(w.Files) > 0 {
		// The withheld files are carried as the acquisition scanned them;
		// they are not snapshot files, never observations or processed.
		doc.SecretNamedFiles = append([]source.BaseScanEntry{}, w.Files...)
		for _, f := range w.Files {
			switch f.State {
			case source.BaseFlagged:
				lims = append(lims, LimSecretNamedFlagged)
			case source.BaseNotScanned:
				lims = append(lims, LimSecretNamedNotScanned)
			}
		}
		lims = slices.Compact(slices.Sorted(slices.Values(lims)))
	}
	if len(public) > 0 {
		lims = append(lims, LimPublicValuesNotReported)
		for p := range public {
			doc.WithheldFromModel = append(doc.WithheldFromModel, p)
		}
		sort.Strings(doc.WithheldFromModel)
	}
	if in.Read != nil {
		doc.Target.Properties[PropReadProof] = ReadProofMarkedPieces
		doc.Target.Properties[PropPieceOverlap] = strconv.Itoa(pieceOverlap)
		for _, u := range []string{UnitNotShownRead, UnitLineTooLong, UnitNameUnscreenable, UnitReadTimeBudget, UnitReadSizeBudget, UnitReadFailed} {
			if units[u] > 0 {
				lims = append(lims, LimFilesNotShownRead)
				break
			}
		}
		if units[UnitFlaggedAllowlist] > 0 {
			lims = append(lims, LimAllowlistFlagged)
		}
		if in.Read.Split {
			lims = append(lims, LimPiecesRead)
		}
		if proven == 0 && len(in.Read.Files) > 0 && !o.Failed() {
			// No text file was shown read: the scan is not a screen, and
			// the task fails as any unusable secrets result does.
			o.Fail(domain.TaskFailed, LimFilesNotShownRead, obsdoc.ExitExecutionError)
		}
	}
	doc.Coverage.Units = units
	doc.Coverage.FilesSkipped = units[UnitEmpty] + units[UnitAllowlisted]
	doc.Coverage.ProcessedPaths = processed
	if !o.Failed() && len(processed) == 0 {
		o.Fail(domain.TaskUnsupported, anypack.ReasonNoAnalyzableFiles, obsdoc.ExitConfigurationError)
	}
	doc.Parse.OK = !o.Failed()
	o.Apply(&doc, records > 0)
	if doc.Outcome.ExitClass == obsdoc.ExitNotRun {
		doc.Coverage.Units = map[string]int{}
		doc.Coverage.FilesSkipped = 0
	}
	doc.Limitations = lims
	if in.Read == nil || o.Failed() || !doc.Tool.VersionTested {
		return doc, nil
	}
	return doc, values
}
