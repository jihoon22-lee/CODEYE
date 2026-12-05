// Package reviewpack embeds the review instructions: pack.yaml, the common
// core, the language guides and one file per model role.
package reviewpack

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

//go:embed pack.yaml *.md languages/*.md
var files embed.FS

// Roles are the model roles of the review in plan order.
var Roles = []string{"environment", "documents", "investigate", "interpret", "leads", "triage", "verify", "contract"}

var roleFiles = map[string]string{
	"environment": "environment.md",
	"documents":   "documents.md",
	"investigate": "investigate.md",
	"interpret":   "interpret-diagnostics.md",
	"leads":       "leads.md",
	"triage":      "triage.md",
	"verify":      "verify.md",
	"contract":    "contract.md",
}

// languageFiles are the language guides by source ecosystem (the envdoc and
// obsdoc ecosystem names that pack.InScope returns); pack.yaml lists the same
// map.
var languageFiles = map[string]string{
	"cpp":        "languages/cpp.md",
	"go":         "languages/go.md",
	"java":       "languages/java.md",
	"javascript": "languages/javascript.md",
	"python":     "languages/python.md",
	"rust":       "languages/rust.md",
}

// ExplorationFile is the instruction appended only to the requests of an
// exploring call (docs/REVIEW.md#모델-직접-읽기); pack.yaml names it.
const ExplorationFile = "exploration.md"

// WithExploration returns sel with the exploration instruction among its
// files (the digest covers it too) and that instruction's text, whose
// {tool_calls}, {bytes}, {read_lines} and {read_bytes} the caller fills
// with the call's budget.
func WithExploration(sel Selection) (Selection, string, error) {
	return withFile(sel, ExplorationFile)
}

// ChangeFile is the instruction appended only to the requests of a
// pull-request run that carry its change context
// (docs/REVIEW.md#pr-변경-내용); pack.yaml names it.
const ChangeFile = "change.md"

// WithChange returns sel with the change instruction among its files (the
// digest covers it too) and that instruction's text. It composes with
// WithExploration in either order: the digest is over the sorted file list.
func WithChange(sel Selection) (Selection, string, error) {
	return withFile(sel, ChangeFile)
}

// withFile adds one optional instruction file to a selection.
func withFile(sel Selection, file string) (Selection, string, error) {
	text, err := files.ReadFile(file)
	if err != nil {
		return Selection{}, "", err
	}
	if slices.Contains(sel.Files, file) {
		return sel, strings.TrimSpace(string(text)), nil
	}
	names := append(slices.Clone(sel.Files), file)
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		b, err := files.ReadFile(name)
		if err != nil {
			return Selection{}, "", err
		}
		fmt.Fprintf(h, "%s%c", name, 0)
		h.Write(b)
		h.Write([]byte{0})
	}
	sel.Files, sel.Digest = names, hex.EncodeToString(h.Sum(nil))
	return sel, strings.TrimSpace(string(text)), nil
}

// Languages returns the ecosystems that have a language guide, sorted.
func Languages() []string {
	out := make([]string, 0, len(languageFiles))
	for eco := range languageFiles {
		out = append(out, eco)
	}
	sort.Strings(out)
	return out
}

// Selection is the instruction text of one role with the pack identity and
// the digest over pack.yaml and the selected files (sha256 over path NUL
// content NUL in UTF-8 path order).
type Selection struct {
	ID, Version string
	Text        string
	Files       []string
	Digest      string
}

// Identity returns the id and version declared in the embedded pack.yaml.
func Identity() (id, version string, err error) {
	b, err := files.ReadFile("pack.yaml")
	if err != nil {
		return "", "", err
	}
	s := bufio.NewScanner(bytes.NewReader(b))
	for s.Scan() {
		k, v, ok := strings.Cut(s.Text(), ": ")
		switch {
		case !ok:
		case k == "id":
			id = strings.TrimSpace(v)
		case k == "version":
			version = strings.TrimSpace(v)
		}
	}
	if id == "" || version == "" {
		return "", "", errors.New("pack.yaml lacks id or version")
	}
	return id, version, nil
}

// For returns the instructions of one role for a snapshot whose in-scope
// source ecosystems are ecosystems (as pack.InScope returns them; docs/ANALYZERS.md
// §2.8). Only the guides of those ecosystems are selected, after the core,
// role and domain files in ascending ecosystem order; an ecosystem without a
// guide adds nothing, so a snapshot with no supported ecosystem in scope gets
// no language guide. The digest covers pack.yaml and exactly the selected
// files.
func For(role string, ecosystems []string) (Selection, error) {
	f, ok := roleFiles[role]
	if !ok {
		return Selection{}, fmt.Errorf("unknown review role")
	}
	return forFiles(f, ecosystems)
}

// The option instructions (docs/REVIEW.md#조사-분리와-보충-후보); pack.yaml
// names them under options. A request whose option is off selects none.
const (
	// DefectsFile and ContractsFile replace investigate.md in the split
	// whole-run investigation's defect and contract-comparison calls.
	DefectsFile   = "investigate-defects.md"
	ContractsFile = "investigate-contracts.md"
	// PerspectivesFile is the role file of the second defect exchange by
	// perspectives.
	PerspectivesFile = "investigate-perspectives.md"
	// MapFile is attached to the requests that carry the repository map.
	MapFile = "repository-map.md"
	// The supplementary instructions of review_supplements.
	DiagnosticCauseFile    = "diagnostic-cause.md"
	SnapshotAnswersFile    = "snapshot-answers.md"
	LeadsConditionsFile    = "leads-conditions.md"
	ContractComparisonFile = "contract-comparison.md"
)

// OptionFiles are the option instructions, sorted.
var OptionFiles = []string{ContractComparisonFile, DiagnosticCauseFile, ContractsFile, DefectsFile, PerspectivesFile, LeadsConditionsFile, MapFile, SnapshotAnswersFile}

// ForInvestigation is For("investigate", ecosystems) with the role file
// replaced by file, one of DefectsFile, ContractsFile and PerspectivesFile:
// the instructions of one exchange of the whole-run investigation.
func ForInvestigation(file string, ecosystems []string) (Selection, error) {
	if file != DefectsFile && file != ContractsFile && file != PerspectivesFile {
		return Selection{}, fmt.Errorf("not an investigation instruction")
	}
	return forFiles(file, ecosystems)
}

// ReplaceInvestigation returns sel, a selection of the investigate role
// (with any optional files), with its role file replaced by file, one of
// DefectsFile, ContractsFile, PerspectivesFile and the role's own
// investigate.md: the files and the text keep everything else.
func ReplaceInvestigation(sel Selection, file string) (Selection, error) {
	if file != DefectsFile && file != ContractsFile && file != PerspectivesFile && file != roleFiles["investigate"] {
		return Selection{}, fmt.Errorf("not an investigation instruction")
	}
	at := slices.IndexFunc(sel.Files, func(f string) bool {
		return f == roleFiles["investigate"] || f == DefectsFile || f == ContractsFile || f == PerspectivesFile
	})
	if at < 0 {
		return Selection{}, fmt.Errorf("not an investigation selection")
	}
	if sel.Files[at] == file {
		return sel, nil
	}
	old, err := files.ReadFile(sel.Files[at])
	if err != nil {
		return Selection{}, err
	}
	repl, err := files.ReadFile(file)
	if err != nil {
		return Selection{}, err
	}
	if !strings.Contains(sel.Text, string(old)) {
		return Selection{}, fmt.Errorf("investigation text not found")
	}
	names := slices.Clone(sel.Files)
	names[at] = file
	sort.Strings(names)
	digest, err := digestOf(names)
	if err != nil {
		return Selection{}, err
	}
	sel.Files, sel.Digest, sel.Text = names, digest, strings.Replace(sel.Text, string(old), string(repl), 1)
	return sel, nil
}

// WithoutOption returns sel without an option instruction WithOption added
// (its file and its text); a selection without it is returned unchanged.
func WithoutOption(sel Selection, file string) (Selection, error) {
	at := slices.Index(sel.Files, file)
	if at < 0 {
		return sel, nil
	}
	text, err := files.ReadFile(file)
	if err != nil {
		return Selection{}, err
	}
	added := "\n\n" + strings.TrimSpace(string(text)) + "\n"
	if !strings.Contains(sel.Text, added) {
		return Selection{}, fmt.Errorf("option text not found")
	}
	names := slices.Delete(slices.Clone(sel.Files), at, at+1)
	digest, err := digestOf(names)
	if err != nil {
		return Selection{}, err
	}
	sel.Files, sel.Digest, sel.Text = names, digest, strings.Replace(sel.Text, added, "", 1)
	return sel, nil
}

// digestOf is the selection digest over names (sorted, pack.yaml among
// them): sha256 over path NUL content NUL.
func digestOf(names []string) (string, error) {
	h := sha256.New()
	for _, name := range names {
		b, err := files.ReadFile(name)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s%c", name, 0)
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// WithOption returns sel with one option instruction among its files (the
// digest covers it) and its text appended to the selection's text. Adding a
// file the selection holds already returns it unchanged.
func WithOption(sel Selection, file string) (Selection, error) {
	if !slices.Contains(OptionFiles, file) || file == DefectsFile || file == ContractsFile || file == PerspectivesFile {
		return Selection{}, fmt.Errorf("not an attachable option instruction")
	}
	if slices.Contains(sel.Files, file) {
		return sel, nil
	}
	out, text, err := withFile(sel, file)
	if err != nil {
		return Selection{}, err
	}
	out.Text = sel.Text + "\n\n" + text + "\n"
	return out, nil
}

// forFiles selects the core, the role file f, the domains and the guides
// of ecosystems.
func forFiles(f string, ecosystems []string) (Selection, error) {
	id, version, err := Identity()
	if err != nil {
		return Selection{}, err
	}
	ordered := []string{"00-core.md", f, "domains.md"}
	for _, eco := range Languages() {
		if slices.Contains(ecosystems, eco) {
			ordered = append(ordered, languageFiles[eco])
		}
	}
	names := append([]string{"pack.yaml"}, ordered...)
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		b, err := files.ReadFile(name)
		if err != nil {
			return Selection{}, err
		}
		fmt.Fprintf(h, "%s%c", name, 0)
		h.Write(b)
		h.Write([]byte{0})
	}
	var paragraphs []string
	for _, name := range ordered {
		b, err := files.ReadFile(name)
		if err != nil {
			return Selection{}, err
		}
		paragraphs = append(paragraphs, string(b))
	}
	return Selection{ID: id, Version: version, Files: names, Digest: hex.EncodeToString(h.Sum(nil)), Text: strings.Join(paragraphs, "\n\n")}, nil
}
