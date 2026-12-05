package toolfind

import "strings"

// OpenCodeCopy is the state of the service's own copy of the OpenCode
// executable (docs/OPERATIONS.md#opencode-판-고정), shown by `codeye tools`
// and `codeye doctor --config`. It names files and releases only.
type OpenCodeCopy struct {
	// Status: none (no copy taken yet: calls run the source), in_use, unused
	// (a copy exists or was attempted but calls run the source, with the
	// opencode_copy_unused limitation; Reason says why).
	Status string `json:"status"`
	// SourcePath is the configured or found executable; SourceVersion its
	// release now ("" when it no longer answers or is gone).
	SourcePath    string `json:"source_path"`
	SourceVersion string `json:"source_version,omitempty"`
	// CopyPath, CopyVersion and CopySHA256 describe the copy when one was
	// taken; CopySourceVersion is the source's release when it was taken.
	CopyPath    string `json:"copy_path,omitempty"`
	CopyVersion string `json:"copy_version,omitempty"`
	CopySHA256  string `json:"copy_sha256,omitempty"`
	// SourceChanged: the source is no longer the executable copied (another
	// SHA-256, or gone). The service keeps its copy until
	// `codeye up --refresh-opencode`.
	SourceChanged bool   `json:"source_changed"`
	Reason        string `json:"reason,omitempty"`
}

// OpenCodeCopy statuses.
const (
	OpenCodeCopyNone   = "none"
	OpenCodeCopyInUse  = "in_use"
	OpenCodeCopyUnused = "unused"
)

// Text is the one-line form of `codeye tools` and `codeye doctor`.
func (c *OpenCodeCopy) Text() string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("opencode copy " + c.Status + ": source " + c.SourcePath)
	if c.SourceVersion != "" {
		b.WriteString(" (" + c.SourceVersion + ")")
	}
	if c.CopyPath != "" {
		b.WriteString(", copy " + c.CopyPath + " (" + c.CopyVersion + ")")
	}
	switch {
	case c.SourceChanged:
		b.WriteString("; the source changed since the copy was taken - the service keeps its copy; `codeye up --refresh-opencode` copies the new one")
	case c.Status == OpenCodeCopyNone:
		b.WriteString("; `codeye up` or `codeye start` takes a copy")
	}
	if c.Reason != "" {
		b.WriteString("; " + c.Reason)
	}
	if c.Status == OpenCodeCopyUnused {
		b.WriteString("; calls run the source with opencode_copy_unused - `codeye up --refresh-opencode` takes a new copy")
	}
	return b.String()
}
