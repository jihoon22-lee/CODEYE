// Package sourceexcerpt defines the bounded snapshot evidence uploaded by a worker.
package sourceexcerpt

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const (
	MediaType       = "application/vnd.codeye.source-excerpts+json"
	Version         = "0.2"
	DocumentVersion = "0.3"
	DocumentKind    = "document"
	LegacyVersion   = "0.1"
	// WideVersion is DocumentVersion with room for more than NarrowMaxItems
	// windows under the same byte cap. A worker writes it only when a bundle
	// needs that room, so smaller bundles keep the earlier editions.
	WideVersion = "0.4"
	// OmittedVersion is WideVersion plus Document.Omitted: the finding
	// citations the worker could not store and why. A worker writes it only
	// when it has such a citation and the controller reads this edition.
	OmittedVersion  = "0.5"
	NarrowMaxItems  = 128
	MaxItems        = 512
	MaxBytes        = 384 << 10
	maxFile         = 512 << 10
	maxText         = 1800 // JSON-encoded bytes per item
	DiagnosticLines = 9
	ModelLines      = 50
	DocumentLines   = 40
	DocumentBytes   = 2000 // JSON-encoded bytes in an accepted document citation
)

type Excerpt struct {
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Text      string `json:"text"`
}

type Item struct {
	Kind   string `json:"kind,omitempty"`
	Path   string `json:"path"`
	SHA256 string `json:"blob_sha256"`
	Anchor int    `json:"anchor_line"`
	Excerpt
}

type Document struct {
	SchemaVersion string     `json:"schema_version"`
	RunID         string     `json:"run_id"`
	AttemptID     string     `json:"attempt_id"`
	Snapshot      string     `json:"snapshot_manifest_digest"`
	Items         []Item     `json:"items"`
	Omitted       []Omission `json:"omitted,omitempty"`
}

// Omission is a finding citation (its path, blob and first line) the bundle
// holds no window for, with the reason (OmittedVersion only).
type Omission struct {
	Path   string `json:"path"`
	SHA256 string `json:"blob_sha256"`
	Anchor int    `json:"anchor_line"`
	Reason string `json:"reason"`
}

func (o Omission) Key() Key { return Key{o.Path, o.SHA256, o.Anchor} }

// Why a finding citation has no window (Omission.Reason).
const (
	// OmitCredentialScreen: the credential screen withholds the whole file
	// (a credential path, or credential-like text anywhere in it).
	OmitCredentialScreen = "credential_screen"
	// OmitBundleLimit: the window was readable but the bundle's byte or
	// window cap left no room for it.
	OmitBundleLimit = "bundle_limit"
)

type Key struct {
	Path   string
	SHA256 string
	Line   int
}

func (i Item) Key() Key { return Key{i.Path, i.SHA256, i.Anchor} }

type WindowKey struct {
	Key
	Start, End int
	Kind       string
}

func (i Item) WindowKey() WindowKey { return WindowKey{i.Key(), i.StartLine, i.EndLine, i.Kind} }

var moreCredentials = regexp.MustCompile(`(?i)(\bgithub_pat_[a-z0-9_]{15,}|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b|\b(?:xox[baprs]-|glpat-|npm_)[a-z0-9_/-]{12,}|\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]{8,}|[a-z][a-z0-9+.-]*://[^\s/@:]+:[^\s/@]+@|\b(?:api[_-]?key|password|passwd|secret|token)\s*[:=]\s*["'][^"'\r\n]{8,}["'])`)

func safeText(b []byte) bool {
	return utf8.Valid(b) && !bytes.ContainsRune(b, 0) && !record.Sensitive(b) && !moreCredentials.Match(b)
}

// The excerpt screen is moreCredentials with one narrow exception: a URL
// whose userinfo password is exactly one form that cannot be a literal
// password where it stands (a format verb %s, %v, %d, %q or an indexed one
// such as %[2]s, or the empty {}) holds no secret. Anything else in the
// password, a verb with other characters, an escaped %%s, $NAME, ${NAME},
// {name}, {{...}}, words (PASSWORD, xxx) or <password>, still counts: a
// real password can take those shapes. Every other pattern, the model input
// screen (record.Sensitive), tool notes (SafeDiagnosticText) and paths
// (SafePath) keep moreCredentials as it is.
var (
	otherCredentials = regexp.MustCompile(`(?i)(\bgithub_pat_[a-z0-9_]{15,}|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b|\b(?:xox[baprs]-|glpat-|npm_)[a-z0-9_/-]{12,}|\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]{8,}|\b(?:api[_-]?key|password|passwd|secret|token)\s*[:=]\s*["'][^"'\r\n]{8,}["'])`)
	urlUserinfo      = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s/@:]+:([^\s/@]+)@`)
	placeholderValue = regexp.MustCompile(`^(?:%(?:\[\d+\])?[svdq]|\{\})$`)
)

// excerptCredentials is the excerpt screen's pattern match (see above).
func excerptCredentials(b []byte) bool {
	if otherCredentials.Match(b) {
		return true
	}
	for _, m := range urlUserinfo.FindAllSubmatch(b, -1) {
		if !placeholderValue.Match(m[1]) {
			return true
		}
	}
	return false
}

// excerptText is safeText with the excerpt screen's placeholder exception.
func excerptText(b []byte) bool {
	return utf8.Valid(b) && !bytes.ContainsRune(b, 0) && !record.Sensitive(b) && !excerptCredentials(b)
}

// SafeDiagnosticText applies the code excerpt credential screen to tool notes.
func SafeDiagnosticText(text string) bool { return safeText([]byte(text)) }

// SafeExcerptText is the credential screen an excerpt's text passes (the
// window rules apart), for auditing stored excerpts against today's screen.
func SafeExcerptText(text string) bool { return excerptText([]byte(text)) }

func (e Excerpt) validText(anchor, maxBytes int) bool {
	return e.StartLine >= 1 && anchor >= e.StartLine && anchor <= e.EndLine &&
		e.EndLine-e.StartLine == strings.Count(e.Text, "\n") &&
		strings.TrimSpace(e.Text) != "" && record.JSONLen(e.Text) <= maxBytes && excerptText([]byte(e.Text)) &&
		strings.IndexFunc(e.Text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) < 0
}

func (e Excerpt) ValidDiagnostic(anchor int) bool {
	return e.validText(anchor, maxText) && e.EndLine-e.StartLine < DiagnosticLines
}

// ValidCitation accepts the context window of a stored report and requires a
// longer excerpt to start and end within the actual model citation.
func (e Excerpt) ValidCitation(start, end int) bool {
	return e.ValidDiagnostic(start) || e.validModel(start, end)
}

func (e Excerpt) validModel(start, end int) bool {
	return e.StartLine == start && e.EndLine <= end && e.validText(start, maxText) && e.EndLine-start < ModelLines
}

// ValidDocumentCitation accepts an exact assigned document citation. This
// wider byte cap is never used for code or diagnostic context.
func (e Excerpt) ValidDocumentCitation(start, end int) bool {
	return e.StartLine == start && e.EndLine == end && e.validText(start, DocumentBytes) && e.EndLine-e.StartLine < DocumentLines
}

// AtDocumentCitation can reuse a complete stored document window for a
// shorter citation that shares its start. It never claims a missing tail.
func (e Excerpt) AtDocumentCitation(start, end int) (Excerpt, bool) {
	if end < start || end > e.EndLine || !e.ValidDocumentCitation(start, e.EndLine) {
		return Excerpt{}, false
	}
	if end < e.EndLine {
		lines := strings.SplitN(e.Text, "\n", end-start+2)
		e.EndLine, e.Text = end, strings.Join(lines[:end-start+1], "\n")
	}
	return e, e.ValidDocumentCitation(start, end)
}

// AtCitation narrows a new forward window to one of the references that
// share its starting line. A clipped prefix can become entirely blank.
func (e Excerpt) AtCitation(start, end int) (Excerpt, bool) {
	if end < start || !e.validModel(start, e.EndLine) {
		return Excerpt{}, false
	}
	if e.EndLine > end {
		lines := strings.SplitN(e.Text, "\n", end-start+2)
		e.EndLine, e.Text = end, strings.Join(lines[:end-start+1], "\n")
	}
	return e, e.validModel(start, end)
}

// SafePath excludes conventional credential files before opening them.
func SafePath(p string) bool {
	base := strings.ToLower(path.Base(p))
	ext := path.Ext(base)
	return domain.ValidateEvidencePath(p) == nil && safeText([]byte(p)) &&
		base != ".env" && !strings.HasPrefix(base, ".env.") && !strings.HasSuffix(base, ".env") &&
		base != ".netrc" && base != ".npmrc" && base != ".git-credentials" && !strings.HasPrefix(base, "id_") &&
		ext != ".pem" && ext != ".key" && ext != ".p12" && ext != ".pfx"
}

// ItemCap is the number of windows an edition may hold.
func ItemCap(version string) int {
	if version == WideVersion || version == OmittedVersion {
		return MaxItems
	}
	return NarrowMaxItems
}

// ReadableEditions are the editions this build's report builder reads. The
// controller announces them to workers (nodeproto.Job).
var ReadableEditions = []string{LegacyVersion, Version, DocumentVersion, WideVersion, OmittedVersion}

// Why a bundle was refused (Check). A refused bundle gives the report no
// excerpt at all, so the reason is a report limitation of its own.
const (
	RefusedOversize = "oversize"
	RefusedSyntax   = "syntax"
	// RefusedEdition: an edition this build does not read (a newer worker).
	RefusedEdition = "edition_unknown"
	// RefusedBinding: another run, attempt or snapshot.
	RefusedBinding = "binding_mismatch"
	// RefusedItemCount: no window, or more than the edition holds.
	RefusedItemCount = "item_count"
	// RefusedItem: a window that does not match the snapshot or its rules.
	RefusedItem = "invalid_item"
)

func Decode(body []byte, run, attempt, snapshot string, lookup func(string) (string, bool)) (Document, bool) {
	doc, reason := Check(body, run, attempt, snapshot, lookup)
	return doc, reason == ""
}

// Check is Decode with the reason of a refusal ("" when accepted).
func Check(body []byte, run, attempt, snapshot string, lookup func(string) (string, bool)) (Document, string) {
	var doc Document
	switch {
	case len(body) > MaxBytes:
		return Document{}, RefusedOversize
	case domain.DecodeStrict(body, &doc) != nil:
		return Document{}, RefusedSyntax
	case !slices.Contains(ReadableEditions, doc.SchemaVersion):
		return Document{}, RefusedEdition
	case doc.RunID != run || doc.AttemptID != attempt || doc.Snapshot != snapshot:
		return Document{}, RefusedBinding
	case doc.SchemaVersion != OmittedVersion && doc.Omitted != nil:
		// The field is not part of the earlier editions.
		return Document{}, RefusedSyntax
	case len(doc.Items)+len(doc.Omitted) == 0 || len(doc.Items) > ItemCap(doc.SchemaVersion) ||
		len(doc.Omitted) > MaxItems || doc.SchemaVersion != OmittedVersion && len(doc.Items) == 0:
		return Document{}, RefusedItemCount
	}
	legacy := doc.SchemaVersion == LegacyVersion
	documents := doc.SchemaVersion == DocumentVersion || doc.SchemaVersion == WideVersion || doc.SchemaVersion == OmittedVersion
	seen := map[WindowKey]bool{}
	stored := map[Key]bool{}
	for _, i := range doc.Items {
		sha, ok := lookup(i.Path)
		key := i.WindowKey()
		if legacy {
			key.Start, key.End = 0, 0
		}
		valid := false
		switch i.Kind {
		case "":
			valid = i.ValidDiagnostic(i.Anchor) || !legacy && i.validModel(i.Anchor, i.EndLine)
		case DocumentKind:
			valid = documents && i.ValidDocumentCitation(i.Anchor, i.EndLine)
		}
		if !ok || sha != i.SHA256 || !SafePath(i.Path) || !valid || seen[key] {
			return Document{}, RefusedItem
		}
		seen[key] = true
		stored[i.Key()] = true
	}
	// An omission names a citation of a snapshot file the bundle has no
	// window for, once, with a known reason.
	for _, o := range doc.Omitted {
		sha, ok := lookup(o.Path)
		if !ok || sha != o.SHA256 || !SafePath(o.Path) || o.Anchor < 1 || o.Anchor > maxFile+1 || stored[o.Key()] ||
			o.Reason != OmitCredentialScreen && o.Reason != OmitBundleLimit {
			return Document{}, RefusedItem
		}
		stored[o.Key()] = true
	}
	return doc, ""
}

// Read binds every line to bytes from the fixed snapshot, withholds a whole
// file on a credential match, and never truncates the highlighted line.
func Read(root *os.Root, entry source.Entry, anchor int) (Excerpt, bool) {
	e, why := ReadWhy(root, entry, anchor, true)
	return e, why == ""
}

// ReadWhy is Read with the reason for no window: "" when there is one,
// OmitCredentialScreen when the credential screen withholds the file (or
// its path), otherwise WindowUnreadable. placeholders applies the excerpt
// screen's placeholder exception to the whole-file check; a worker sets it
// only for a controller that reads OmittedVersion, whose Check accepts such
// windows (an earlier controller refuses the whole bundle otherwise).
func ReadWhy(root *os.Root, entry source.Entry, anchor int, placeholders bool) (Excerpt, string) {
	if anchor < 1 || anchor > maxFile+1 {
		return Excerpt{}, WindowUnreadable
	}
	start := max(anchor-3, 1)
	lines, why := readLines(root, entry, start, anchor+5, placeholders)
	if why != "" {
		return Excerpt{}, why
	}
	if anchor-start >= len(lines) {
		return Excerpt{}, WindowUnreadable
	}
	end := start + len(lines) - 1
	for {
		e := Excerpt{StartLine: start, EndLine: end, Text: strings.Join(lines, "\n")}
		if e.ValidDiagnostic(anchor) {
			return e, ""
		}
		switch {
		case start == end:
			return Excerpt{}, WindowUnreadable
		case end-anchor >= anchor-start:
			lines = lines[:len(lines)-1]
			end--
		default:
			lines = lines[1:]
			start++
		}
	}
}

// WindowUnreadable: no window for a reason other than the credential screen
// (a file that is gone, changed, too large or binary, or a line beyond its
// end or the text cap).
const WindowUnreadable = "unreadable"

// ReadRange captures a contiguous, whole-line prefix of a model citation.
func ReadRange(root *os.Root, entry source.Entry, start, end int) (Excerpt, bool) {
	e, why := ReadRangeWhy(root, entry, start, end, true)
	return e, why == ""
}

// ReadRangeWhy is ReadRange with the reason for no window (ReadWhy).
func ReadRangeWhy(root *os.Root, entry source.Entry, start, end int, placeholders bool) (Excerpt, string) {
	if start < 1 || start > maxFile+1 || end < start {
		return Excerpt{}, WindowUnreadable
	}
	lines, why := readLines(root, entry, start, min(end, start+ModelLines-1), placeholders)
	if why != "" {
		return Excerpt{}, why
	}
	var e Excerpt
	for i := range lines {
		text := strings.Join(lines[:i+1], "\n")
		if record.JSONLen(text) > maxText {
			break
		}
		e = Excerpt{StartLine: start, EndLine: start + i, Text: text}
	}
	if !e.validModel(start, end) {
		return Excerpt{}, WindowUnreadable
	}
	return e, ""
}

// ReadDocumentRange retains an approved document citation in full. It can
// omit an invalid window without changing other stored excerpts.
func ReadDocumentRange(root *os.Root, entry source.Entry, start, end int) (Excerpt, bool) {
	return ReadDocumentRangeWith(root, entry, start, end, true)
}

// ReadDocumentRangeWith is ReadDocumentRange with placeholders (ReadWhy).
func ReadDocumentRangeWith(root *os.Root, entry source.Entry, start, end int, placeholders bool) (Excerpt, bool) {
	if start < 1 || start > maxFile+1 || end < start || end-start >= DocumentLines {
		return Excerpt{}, false
	}
	lines, why := readLines(root, entry, start, end, placeholders)
	e := Excerpt{StartLine: start, EndLine: end, Text: strings.Join(lines, "\n")}
	return e, why == "" && len(lines) == end-start+1 && e.ValidDocumentCitation(start, end)
}

// TooLarge reports a file no window is read from for its size: a citation of
// it has none however much room a bundle has left.
func TooLarge(entry source.Entry) bool { return entry.Size != nil && *entry.Size > maxFile }

// readLines returns lines start..end of a verified snapshot file, or why
// there are none: OmitCredentialScreen for a credential path or a file the
// credential screen matches anywhere, which is withheld whole (safeText, or
// excerptText with placeholders), otherwise WindowUnreadable.
func readLines(root *os.Root, entry source.Entry, start, end int, placeholders bool) ([]string, string) {
	if entry.Kind != "file" || entry.ExcludedReason != "" || entry.Size == nil || TooLarge(entry) {
		return nil, WindowUnreadable
	}
	if !SafePath(entry.Path) {
		if domain.ValidateEvidencePath(entry.Path) != nil {
			return nil, WindowUnreadable
		}
		return nil, OmitCredentialScreen
	}
	st, err := root.Lstat(entry.Path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, WindowUnreadable
	}
	f, err := root.Open(entry.Path)
	if err != nil {
		return nil, WindowUnreadable
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || int64(len(b)) != *entry.Size || domain.Digest(b) != entry.SHA256 ||
		!utf8.Valid(b) || bytes.ContainsRune(b, 0) {
		return nil, WindowUnreadable
	}
	if placeholders && !excerptText(b) || !placeholders && !safeText(b) {
		return nil, OmitCredentialScreen
	}
	lines := make([]string, 0, end-start+1)
	scanner := bufio.NewScanner(bytes.NewReader(b))
	scanner.Buffer(make([]byte, 4096), maxFile+1)
	for line := 1; line <= end && scanner.Scan(); line++ {
		if line >= start {
			lines = append(lines, scanner.Text())
		}
	}
	return lines, ""
}

func Encode(doc Document) ([]byte, error) { return json.Marshal(doc) }
