// Package sourceview decides which files of a snapshot a model may read and
// reads them: the gates every source text passes on its way to a model, the
// files the secrets analysis keeps from it, and the values that analysis
// found (docs/REVIEW.md#모델-입력의-비밀값-선별).
package sourceview

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/secretlines"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// MaxFileBytes bounds a snapshot file a model reads, and one whose secrets are
// taken (SecretValues). A read hands out a few lines, but it verifies the whole
// file, checks it for secrets and holds its lines, so the bound is on what that
// takes: manuals and specifications of several megabytes are read, dumps are not.
const MaxFileBytes = 8 << 20

// generatedDirs are directory names that hold build output, installed
// dependencies or copied third-party code in the non-Go ecosystems. The
// snapshot already drops node_modules and __pycache__ everywhere and
// build/dist/target/venv at its top (source.exclusion); these catch the
// nested ones (a crate's own target, packages/x/dist, a C/C++ build tree).
// Go is exempt: Go packages named build or dist are ordinary source.
var generatedDirs = []string{"build", "dist", "target", "coverage", "htmlcov", "site-packages", "venv", "__pycache__", "third_party"}

// DataPath reports a non-Go path below a directory that is not the
// project's own source: the analyzer packs' data directories (hidden,
// testdata, vendor, node_modules: anypack.DataDir, the rule of
// pack.SourceFiles) or one of generatedDirs.
func DataPath(p string) bool {
	segs := strings.Split(p, "/")
	return slices.ContainsFunc(segs[:len(segs)-1], func(seg string) bool {
		return anypack.DataDir(seg) || slices.Contains(generatedDirs, strings.ToLower(seg))
	})
}

// ExcludedSource reports non-Go source that DataPath leaves out.
func ExcludedSource(p string) bool {
	eco := record.SourceEcosystem(p)
	return eco != "" && eco != "go" && DataPath(p)
}

// NotProjectSource reports a source file ExcludedSource leaves out
// because it lies below a build-output or installed-dependency directory:
// one of generatedDirs other than third_party (vendored code, the project's
// own copy) or node_modules. Like ExcludedSource it never holds for Go nor
// for a file of no source ecosystem. A model's read refuses these
// (record.ToolNotProjectSource); the rest of what ExcludedSource leaves out
// (hidden, testdata, vendor and third_party directories) it may read.
func NotProjectSource(p string) bool {
	if !ExcludedSource(p) {
		return false
	}
	segs := strings.Split(p, "/")
	return slices.ContainsFunc(segs[:len(segs)-1], func(seg string) bool {
		seg = strings.ToLower(seg)
		return seg == "node_modules" || (seg != "third_party" && slices.Contains(generatedDirs, seg))
	})
}

// Minified reports a minified script by its name.
func Minified(p string) bool {
	lower := strings.ToLower(p)
	return strings.HasSuffix(lower, ".min.js") || strings.HasSuffix(lower, ".min.mjs") || strings.HasSuffix(lower, ".min.cjs")
}

// PathRefusal applies the gates that need no content and returns the
// refusal code of the first that fails, or "". withheld are the files kept
// from the model; outside, when set, is the caller's own boundary (the
// run's scope, a pull request's files) and answers with a code.
func PathRefusal(e source.Entry, withheld map[string]bool, outside func(p string) string) string {
	switch {
	case e.Kind == "symlink":
		return explore.RefuseSymlink
	case e.Kind != "file":
		return explore.RefuseNotInSnapshot
	case e.ExcludedReason != "":
		return explore.RefuseExcluded
	case e.SHA256 == "" || e.Size == nil || domain.ValidateEvidencePath(e.Path) != nil:
		return explore.RefuseUnreadable
	case withheld[e.Path] || record.Sensitive([]byte(e.Path)):
		return explore.RefuseWithheld
	case NotProjectSource(e.Path):
		return explore.RefuseNotProject
	}
	if outside != nil {
		if code := outside(e.Path); code != "" {
			return code
		}
	}
	switch {
	case *e.Size > MaxFileBytes:
		return explore.RefuseTooLarge
	case Minified(e.Path):
		return explore.RefuseGenerated
	}
	return ""
}

// IsText reports bytes a model can read as source: UTF-8 without a NUL.
func IsText(b []byte) bool { return utf8.Valid(b) && bytes.IndexByte(b, 0) < 0 }

// screened applies the gates on a file's verified bytes: the refusal code, or
// the numbers of the lines hidden for a secret. reported are the secrets the
// analysis found in it, known replaces the values it found anywhere.
func screened(b []byte, reported []secretlines.Report, known *strings.Replacer) (map[int]bool, string) {
	if !IsText(b) {
		return nil, explore.RefuseUnreadable
	}
	hidden, ok := secretlines.Hide(string(b), reported, known)
	switch {
	case !ok:
		return nil, explore.RefuseWithheld
	case record.GeneratedHeader(b):
		return nil, explore.RefuseGenerated
	}
	return hidden, ""
}

// ReadVerified reads a snapshot blob of at most limit bytes and checks it
// against its manifest entry.
func ReadVerified(root *os.Root, e source.Entry, limit int64) ([]byte, error) {
	f, err := root.Open(e.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if int64(len(b)) != *e.Size || hex.EncodeToString(sum[:]) != e.SHA256 {
		return nil, errors.New("snapshot_integrity_failed")
	}
	return b, nil
}
