package explore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	snapshot "github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The session profile (docs/REVIEW.md#세션-프로필) serves a long review
// session: one model conversation of several messages, each message its own
// OpenCode process with its own tool server, all of them continuing one
// Session. The Session carries what the profile keeps across the messages:
// the tool call count and served bytes, the wrap-up clock, the line ranges
// reads served and the lines searches showed, the accepted findings and
// their IDs, the chained digest and the tool log. The gates are the same as
// the per-call profile's: every byte still comes from the Source.

// ToolSubmit is the session profile's tool that stores one finding
// (codeye_submit_finding); the per-call profile does not offer it.
const ToolSubmit = "submit_finding"

// Refusal codes only the session profile gives (the per-call codes keep
// their meaning): a search pattern Go's regexp does not compile, a finding
// past the session's limit, and a finding the durable store could not take.
const (
	RefuseInvalidPattern = "invalid_pattern"
	RefuseFindingLimit   = "finding_limit_reached"
	RefuseStoreFailed    = "finding_not_stored"
)

// SessionRefusals lists every refusal code a session log may hold.
var SessionRefusals = append(slices.Clone(record.ToolRefusals), RefuseInvalidPattern, RefuseFindingLimit, RefuseStoreFailed)

// SessionLogMediaType is the media type of a session's tool log artifact
// (schemas/review-session.schema.json).
const SessionLogMediaType = "application/vnd.codeye.review-session+json"

// SessionLogSchema is the artifact's schema_version.
const SessionLogSchema = "0.1"

// Defaults and bounds of the session profile. The read bounds are the
// per-call profile's (a read stays below what OpenCode passes whole).
const (
	DefaultSessionToolCalls = 800
	MaxSessionToolCalls     = 1500
	DefaultSessionBytes     = 8 << 20
	MaxSessionBytes         = 32 << 20
	// MaxSessionLogBytes bounds the tool log artifact; past it the log
	// stops taking entries and says it was cut (the digest and the counts
	// still cover every call).
	MaxSessionLogBytes = 8 << 20
	// MaxFindings bounds the findings one session accepts.
	MaxFindings = 60
	// MaxFindingLocations bounds the locations of one finding.
	MaxFindingLocations = 10
	// MaxFindingTitle bounds a finding's title in bytes; claim and reason
	// are bounded as other model prose is (record.SafeText).
	MaxFindingTitle = 200
	// MaxWrapUpNote bounds the wrap-up note: it rides on every tool result,
	// and a long read is already close to the size OpenCode passes whole.
	MaxWrapUpNote = 2048
	// WrapUpPercent is the share of the session's time or tool calls after
	// which every tool result carries the wrap-up note.
	WrapUpPercent = 80
	// MaxPatternInsts bounds the program a search pattern compiles to, and
	// MaxPatternLineBytes the bytes of a line a pattern is matched against:
	// together they bound one match (measured in TestPatternSearchIsBounded).
	MaxPatternInsts     = 256
	MaxPatternLineBytes = 4096
	// SearchTime bounds the wall-clock time of one session search; past it
	// the search returns what it found with a cut note.
	SearchTime = 20 * time.Second
	// The served ranges and search-hit lines a session keeps; no session
	// within its call bound can reach them (one range per read, at most
	// maxSearchHits lines per search).
	maxSessionRanges   = MaxSessionToolCalls
	maxSessionHitLines = MaxSessionToolCalls * maxSearchHits
)

// SessionBudgetMessage is the fixed result of a read, search or listing
// once the session's tool budget is spent; ReadOnlyBudgetMessage is that of
// a session that offers no submission tool.
const (
	ReadOnlyBudgetMessage = "The tool budget of this session is spent: read, search and list calls are refused from now on, and more of them end this message's request."
	SessionBudgetMessage  = ReadOnlyBudgetMessage + " " + executor.ToolServer + "_" + ToolSubmit + " still stores findings."
)

// Profile configures a session. A zero field takes its default.
type Profile struct {
	// ToolCalls bounds the read, search and list calls of the whole
	// session (submissions are bounded by MaxFindings instead); Bytes the
	// bytes of source and listing they serve.
	ToolCalls int `json:"tool_calls,omitempty"`
	Bytes     int `json:"bytes,omitempty"`
	// ReadLines and ReadBytes bound one read; Grace is how many calls past
	// the budget message one message's request may make before it is
	// cancelled.
	ReadLines int `json:"read_lines,omitempty"`
	ReadBytes int `json:"read_bytes,omitempty"`
	Grace     int `json:"grace,omitempty"`
	// SearchFiles and SearchBytes bound the files one search or listing
	// checks: the snapshot's own limits (source.Limits MaxFiles and
	// MaxTotalBytes), so one search covers the whole snapshot.
	SearchFiles int   `json:"search_files,omitempty"`
	SearchBytes int64 `json:"search_bytes,omitempty"`
	// Timeout is the session's time; 0 leaves only the tool calls to start
	// the wrap-up.
	Timeout time.Duration `json:"-"`
	// WrapUpNote is appended to every tool result once WrapUpPercent of the
	// time or of the tool calls is used; "" appends nothing. Its text comes
	// from the instruction pack.
	WrapUpNote string `json:"-"`
	// OfferSubmit offers codeye_submit_finding. Without it (a recheck
	// session, which reads and searches only) the tool is not listed, a
	// call to it is refused as an unknown tool, and Dir must be empty: no
	// findings file is opened.
	OfferSubmit bool `json:"-"`
	// Dir, when set, holds the durable findings file (findings.jsonl): each
	// accepted finding is written and synced before it is answered, so the
	// worker reads it back (ReadFindings) whatever happened to the session.
	Dir string `json:"-"`
}

// Resolved is p with every zero field set to its default.
func (p Profile) Resolved() Profile {
	def := func(v, d int) int {
		if v == 0 {
			return d
		}
		return v
	}
	lim := snapshot.DefaultLimits()
	p.ToolCalls, p.Bytes = def(p.ToolCalls, DefaultSessionToolCalls), def(p.Bytes, DefaultSessionBytes)
	p.ReadLines, p.ReadBytes, p.Grace = def(p.ReadLines, DefaultReadLines), def(p.ReadBytes, DefaultReadBytes), def(p.Grace, DefaultGrace)
	p.SearchFiles = def(p.SearchFiles, lim.MaxFiles)
	if p.SearchBytes == 0 {
		p.SearchBytes = lim.MaxTotalBytes
	}
	return p
}

// Validate reports a profile field outside its bounds ("" when valid).
func (p Profile) Validate() (field, rule string) {
	check := []struct {
		name      string
		v, lo, hi int
	}{
		{"tool_calls", p.ToolCalls, 1, MaxSessionToolCalls}, {"bytes", p.Bytes, 1024, MaxSessionBytes},
		{"read_lines", p.ReadLines, 1, MaxReadLines}, {"read_bytes", p.ReadBytes, MinReadBytes, MaxReadBytes},
		{"grace", p.Grace, 0, MaxGrace}, {"search_files", p.SearchFiles, 0, 1 << 30},
	}
	for _, c := range check {
		if c.v != 0 && (c.v < c.lo || c.v > c.hi) {
			return c.name, "must be between " + itoa(c.lo) + " and " + itoa(c.hi) + " (0 = the default)"
		}
	}
	switch {
	case p.SearchBytes < 0:
		return "search_bytes", "must not be negative (0 = the default)"
	case p.Timeout < 0:
		return "timeout", "must not be negative"
	case len(p.WrapUpNote) > MaxWrapUpNote:
		return "wrap_up_note", "must be at most " + itoa(MaxWrapUpNote) + " bytes"
	case p.Dir != "" && !filepath.IsAbs(p.Dir):
		return "dir", "must be absolute"
	case p.Dir != "" && !p.OfferSubmit:
		return "dir", "is only for a session that offers " + executor.ToolServer + "_" + ToolSubmit
	}
	return "", ""
}

// LineRange is lines Start..End of a file, inclusive.
type LineRange struct {
	Start int `json:"start_line"`
	End   int `json:"end_line"`
}

// FileRanges are the merged line ranges of one file, ascending; ranges that
// overlap or touch are one range.
type FileRanges struct {
	Path   string      `json:"path"`
	Ranges []LineRange `json:"ranges"`
}

// FileLines are line numbers of one file, ascending.
type FileLines struct {
	Path  string `json:"path"`
	Lines []int  `json:"lines"`
}

// Coverage is what a session showed the model: the ranges its reads served
// and the lines its searches showed, per file in path order.
type Coverage struct {
	Served []FileRanges `json:"served"`
	Hits   []FileLines  `json:"search_hits"`
}

// CitationCheck is how one cited range relates to a session's Coverage.
type CitationCheck struct {
	// Overlaps: at least one cited line was served by a read.
	Overlaps bool
	// Contained: every cited line was served by reads (strict).
	Contained bool
	// SearchHit: at least one cited line was shown as a search hit.
	SearchHit bool
}

// Valid is the session citation rule: the range overlaps a range a read
// served in this session, or holds a line a search of this session showed.
func (c CitationCheck) Valid() bool { return c.Overlaps || c.SearchHit }

// CheckCitation relates lines start..end of path to cov. It is pure: the
// answer depends only on its arguments. A range with start < 1 or end <
// start relates to nothing.
func CheckCitation(cov Coverage, path string, start, end int) CitationCheck {
	var out CitationCheck
	if start < 1 || end < start {
		return out
	}
	for _, f := range cov.Served {
		if f.Path != path {
			continue
		}
		for _, r := range f.Ranges {
			if r.Start <= end && start <= r.End {
				out.Overlaps = true
			}
			if r.Start <= start && end <= r.End {
				out.Contained = true
			}
		}
	}
	for _, f := range cov.Hits {
		if f.Path != path {
			continue
		}
		for _, l := range f.Lines {
			if start <= l && l <= end {
				out.SearchHit = true
			}
		}
	}
	return out
}

// Location is one cited range of a submitted finding.
type Location struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// Finding is one accepted submission. The text is the model's, screened
// and bounded; the platform checked every location against the gates and
// the file's lines, not the claim.
type Finding struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Claim     string     `json:"claim"`
	Reason    string     `json:"reason"`
	Category  string     `json:"category"`
	Severity  string     `json:"severity"`
	Locations []Location `json:"locations"`
	// Message is the session message (1-based) and Call the session's tool
	// call (1-based, every tool) that submitted it.
	Message int `json:"message"`
	Call    int `json:"call"`
}

// FindingSeverities are the severities a submission may name.
var FindingSeverities = []string{"high", "medium", "low"}

// SessionCall is one entry of a session's tool log: the per-call record of
// the tool call with what only the session profile has.
type SessionCall struct {
	Call
	// Pattern is a search's regular expression (Query is then empty) and
	// Glob the file name pattern of a search or listing.
	Pattern string `json:"pattern,omitempty"`
	Glob    string `json:"glob,omitempty"`
	// Finding is the ID a submission was answered with (a new one or the
	// earlier one of the same title and locations).
	Finding string `json:"finding,omitempty"`
	// Message is the session message (1-based) the call arrived in.
	Message int `json:"message"`
	// WrapUp: the result carried the wrap-up note.
	WrapUp bool `json:"wrap_up,omitempty"`
}

// SessionCounts count every tool call of a session, whether or not the log
// kept its entry.
type SessionCounts struct {
	Messages    int `json:"messages"`
	Calls       int `json:"calls"`
	Reads       int `json:"reads"`
	Searches    int `json:"searches"`
	Lists       int `json:"lists"`
	Submissions int `json:"submissions"`
	Unknown     int `json:"unknown"`
	Served      int `json:"served"`
	Refused     int `json:"refused"`
	// Budgeted counts the read, search and list calls served or refused
	// within the tool budget; OverBudget those answered with the budget
	// message.
	Budgeted   int `json:"budgeted"`
	OverBudget int `json:"over_budget"`
	Bytes      int `json:"bytes"`
	Findings   int `json:"findings"`
	// Logged is the calls whose entry the tool log holds.
	Logged int `json:"logged"`
}

// SessionSummary is what a session's record keeps: the chained digest of
// every tool call, the counts, the served ranges and how the session's tool
// budget ended.
type SessionSummary struct {
	Digest       string        `json:"tool_calls_sha256"`
	Counts       SessionCounts `json:"counts"`
	Served       []FileRanges  `json:"served"`
	LogCut       bool          `json:"log_cut,omitempty"`
	WrapUpCall   int           `json:"wrap_up_call,omitempty"`
	Exhausted    bool          `json:"exhausted,omitempty"`
	Cancelled    bool          `json:"cancelled,omitempty"`
	SourceFailed bool          `json:"source_failed,omitempty"`
}

// Session is the state of one review session across its messages. Create it
// once per session (NewSession), start each message's tool server on it
// (StartSession), read it back once the messages are done, and Close it.
type Session struct {
	p   Profile
	now func() time.Time

	// work serves one tool call of the session at a time, whichever of its
	// servers it arrived at; mu guards everything below and is not held
	// across a source read.
	work sync.Mutex
	mu   sync.Mutex

	started  time.Time
	forced   bool
	wrapCall int // the first call that carried the note (0: none yet)

	counted, used int
	counts        SessionCounts
	digest        [32]byte
	logged        []SessionCall
	logBytes      int
	logCut        bool
	exhausted     bool
	cancelled     bool
	sourceFailed  bool

	served map[string][]LineRange
	hits   map[string]map[int]bool
	ranges int
	hitN   int

	findings []Finding
	keys     map[string]string
	store    findingStore
	// broken: a failed write could not be taken back, so the file may
	// hold a partial line; every later submission is refused.
	broken bool
	closed bool
}

// NewSession validates p and creates the state of one session; with p.Dir
// it creates the durable findings file there.
func NewSession(p Profile) (*Session, error) {
	if field, rule := p.Validate(); field != "" {
		return nil, errors.New("session profile: " + field + " " + rule)
	}
	s := &Session{p: p.Resolved(), now: time.Now, served: map[string][]LineRange{}, hits: map[string]map[int]bool{}, keys: map[string]string{}}
	s.digest = sha256.Sum256(nil)
	if p.Dir != "" {
		// Not O_APPEND: on Windows an append-only handle cannot truncate,
		// and taking back a failed write needs it. The session is the
		// file's only writer and writes at its end (storeFinding).
		f, err := os.OpenFile(filepath.Join(p.Dir, findingsFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, err
		}
		s.store = f
	}
	return s, nil
}

// findingsFile is the durable store's name under Profile.Dir.
const findingsFile = "findings.jsonl"

// Close closes the durable findings file; the findings, coverage, summary
// and artifact stay readable, and no further message server starts on it.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.store == nil {
		return nil
	}
	err := s.store.Close()
	s.store = nil
	return err
}

// Profile is the session's resolved profile.
func (s *Session) Profile() Profile { return s.p }

// WrapUpNow starts the wrap-up before its share of time or tool calls (for
// example when the worker sees the session's tokens run high).
func (s *Session) WrapUpNow() {
	s.mu.Lock()
	s.forced = true
	s.mu.Unlock()
}

// Findings are the accepted findings in the order they were accepted.
func (s *Session) Findings() []Finding {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.findings)
}

// Coverage is what the session has shown the model so far.
func (s *Session) Coverage() Coverage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.coverage()
}

func (s *Session) coverage() Coverage {
	cov := Coverage{Served: []FileRanges{}, Hits: []FileLines{}}
	for _, p := range sortedPaths(s.served) {
		cov.Served = append(cov.Served, FileRanges{Path: p, Ranges: slices.Clone(s.served[p])})
	}
	for _, p := range sortedPaths(s.hits) {
		var lines []int
		for l := range s.hits[p] {
			lines = append(lines, l)
		}
		sort.Ints(lines)
		cov.Hits = append(cov.Hits, FileLines{Path: p, Lines: lines})
	}
	return cov
}

func sortedPaths[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Summary is what the session's record keeps.
func (s *Session) Summary() SessionSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SessionSummary{Digest: s.digestHex(), Counts: s.counts, Served: s.coverage().Served, LogCut: s.logCut, WrapUpCall: s.wrapCall,
		Exhausted: s.exhausted, Cancelled: s.cancelled, SourceFailed: s.sourceFailed}
}

func (s *Session) digestHex() string {
	if s.counts.Calls == 0 {
		return ""
	}
	return hex.EncodeToString(s.digest[:])
}

// SessionLog is the tool log artifact (SessionLogMediaType).
type SessionLog struct {
	SchemaVersion string        `json:"schema_version"`
	Digest        string        `json:"tool_calls_sha256"`
	Counts        SessionCounts `json:"counts"`
	LogCut        bool          `json:"log_cut"`
	WrapUpCall    int           `json:"wrap_up_call,omitempty"`
	Calls         []SessionCall `json:"calls"`
}

// Artifact is the session's tool log as its artifact's bytes, at most
// MaxSessionLogBytes.
func (s *Session) Artifact() ([]byte, error) {
	s.mu.Lock()
	doc := SessionLog{SchemaVersion: SessionLogSchema, Digest: s.digestHex(), Counts: s.counts, LogCut: s.logCut, WrapUpCall: s.wrapCall,
		Calls: slices.Clone(s.logged)}
	s.mu.Unlock()
	if doc.Calls == nil {
		doc.Calls = []SessionCall{}
	}
	b, err := json.Marshal(doc)
	if err == nil && len(b) > MaxSessionLogBytes {
		err = errors.New("session log over its bound")
	}
	return b, err
}

// SessionDigest chains session log entries as ToolDigest chains calls: d0
// is the SHA-256 of nothing and d(i) the SHA-256 of d(i-1) and the JSON of
// entry i, hex; "" without entries.
func SessionDigest(calls []SessionCall) string {
	if len(calls) == 0 {
		return ""
	}
	h := sha256.Sum256(nil)
	for _, c := range calls {
		b, _ := json.Marshal(c)
		h = sha256.Sum256(append(h[:], b...))
	}
	return hex.EncodeToString(h[:])
}

// logHeadroom is kept free of entries for the artifact's other fields.
const logHeadroom = 4 << 10

// note records one tool call: its digest link and counts always, its entry
// while the log has room. Called with s.mu held.
func (s *Session) note(e SessionCall) {
	b, _ := json.Marshal(e)
	s.digest = sha256.Sum256(append(s.digest[:], b...))
	c := &s.counts
	c.Calls++
	switch e.Tool {
	case ToolRead:
		c.Reads++
	case ToolSearch:
		c.Searches++
	case ToolList:
		c.Lists++
	case ToolSubmit:
		c.Submissions++
	default:
		c.Unknown++
	}
	if e.Refusal == "" {
		c.Served++
	} else {
		c.Refused++
	}
	if e.Refusal == RefuseBudget {
		c.OverBudget++
	}
	if s.logCut || s.logBytes+len(b)+1 > MaxSessionLogBytes-logHeadroom {
		s.logCut = true
		return
	}
	s.logged = append(s.logged, e)
	s.logBytes += len(b) + 1
	c.Logged++
}

// addServed merges a read's range into the served ranges of its file.
func (s *Session) addServed(path string, start, end int) {
	rs := append(s.served[path], LineRange{Start: start, End: end})
	sort.Slice(rs, func(i, j int) bool { return rs[i].Start < rs[j].Start })
	out := rs[:1]
	for _, r := range rs[1:] {
		last := &out[len(out)-1]
		if r.Start <= last.End+1 {
			last.End = max(last.End, r.End)
			continue
		}
		out = append(out, r)
	}
	s.ranges += len(out) - len(s.served[path])
	s.served[path] = out
}

// addHits keeps the lines a search showed.
func (s *Session) addHits(paths []string, lines [][]int) {
	for i, p := range paths {
		if i >= len(lines) {
			break
		}
		if s.hits[p] == nil {
			s.hits[p] = map[int]bool{}
		}
		for _, l := range lines[i] {
			if !s.hits[p][l] && s.hitN < maxSessionHitLines {
				s.hits[p][l] = true
				s.hitN++
			}
		}
	}
}

// wrapping reports whether a result now carries the wrap-up note. Called
// with s.mu held.
func (s *Session) wrapping() bool {
	if s.p.WrapUpNote == "" {
		return false
	}
	switch {
	case s.forced, s.counted*100 >= s.p.ToolCalls*WrapUpPercent:
		return true
	case s.p.Timeout > 0 && !s.started.IsZero():
		return s.now().Sub(s.started)*100 >= s.p.Timeout*WrapUpPercent
	}
	return false
}

// storeFinding writes f to the durable file and syncs it. Called with s.mu
// held.
//
// A write or sync that fails is taken back: the file is cut to its size
// before the write and synced, so no partial line and no line of a refused
// finding stays to break or duplicate a later one. When that cannot be
// confirmed the store is marked broken and takes nothing more. A session
// with a Dir whose store is closed or broken stores nothing.
func (s *Session) storeFinding(f Finding) error {
	switch {
	case s.p.Dir == "":
		return nil
	case s.store == nil:
		return errors.New("findings store closed")
	case s.broken:
		return errors.New("findings store failed")
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	info, err := s.store.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	if _, err = s.store.Seek(size, io.SeekStart); err != nil {
		return err
	}
	if _, err = s.store.Write(append(b, '\n')); err == nil {
		if err = s.store.Sync(); err == nil {
			return nil
		}
	}
	if s.store.Truncate(size) != nil || s.store.Sync() != nil {
		s.broken = true
	}
	return err
}

// findingStore is the durable findings file (an *os.File).
type findingStore interface {
	Write([]byte) (int, error)
	Sync() error
	Truncate(size int64) error
	Seek(offset int64, whence int) (int64, error)
	Stat() (os.FileInfo, error)
	Close() error
}

// ReadFindings reads the durable findings of a session whose Profile.Dir
// was dir, in the order they were accepted. A last line cut short by a
// stop while it was written is not a finding: it was never answered as
// accepted.
func ReadFindings(dir string) ([]Finding, error) {
	b, err := os.ReadFile(filepath.Join(dir, findingsFile))
	if err != nil {
		return nil, err
	}
	// Every finding is written as one line ending in a newline; text after
	// the last newline is a write a stop cut short, never answered.
	whole := b[:bytes.LastIndexByte(b, '\n')+1]
	var out []Finding
	for line := range bytes.Lines(whole) {
		var f Finding
		if err := json.Unmarshal(line, &f); err != nil {
			return nil, fmt.Errorf("findings file: %w", err)
		}
		out = append(out, f)
	}
	return out, nil
}

// findingKey is what makes two submissions the same finding: the title with
// its spacing normalised and the set of locations.
func findingKey(title string, locs []Location) string {
	ls := slices.Clone(locs)
	slices.SortFunc(ls, func(a, b Location) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		if a.StartLine != b.StartLine {
			return a.StartLine - b.StartLine
		}
		return a.EndLine - b.EndLine
	})
	ls = slices.Compact(ls)
	b, _ := json.Marshal(struct {
		T string
		L []Location
	}{strings.Join(strings.Fields(title), " "), ls})
	return string(b)
}
