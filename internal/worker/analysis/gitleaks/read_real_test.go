//go:build !windows

package gitleaks

import (
	"encoding/base64"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// keyBlock is a made-up private key block of comment lines, its header and
// body generated at run time (no key text is committed).
func keyBlock(r *rand.Rand) string {
	kind := "RSA " + "PRIV" + "ATE KEY"
	raw := make([]byte, 1200)
	for i := range raw {
		raw[i] = byte(r.IntN(256))
	}
	body := base64.StdEncoding.EncodeToString(raw)
	var b strings.Builder
	b.WriteString("// -----" + "BEGIN " + kind + "-----\n")
	for len(body) > 0 {
		n := min(64, len(body))
		b.WriteString("// " + body[:n] + "\n")
		body = body[n:]
	}
	b.WriteString("// -----" + "END " + kind + "-----\n")
	return b.String()
}

// fillTo appends comment lines without a blank line to b until it is at
// least n bytes, ending with a padding line so that it is exactly n.
func fillTo(b *strings.Builder, n int) {
	const filler = "\t// a comment line that is not a secret\n"
	for n-b.Len() >= 2*len(filler) {
		b.WriteString(filler)
	}
	if rest := n - b.Len(); rest > 0 {
		b.WriteString("//" + strings.Repeat("x", rest-3) + "\n")
	}
}

// lineOf is the 1-based line of byte offset off.
func lineOf(text string, off int) int { return strings.Count(text[:off], "\n") + 1 }

// TC-828 (real tool): in files larger than one piece without blank lines,
// the ordinary scan misses a credential and a private key block across its
// cut at 125,000 bytes; the read check finds both, at their lines, as
// observations of its own execution. A credential the ordinary scan finds
// (past its first cut, a key block across the read check's own piece
// boundary, a value on a last line without a newline) stays one
// observation of the ordinary scan. A text file gitleaks sniffs as an
// archive is not shown read: not processed, the limitation recorded. No
// value is left anywhere, the copy included.
func TestRealGitleaksReadCheckFindsAcrossTheCut(t *testing.T) {
	exe := testGitleaks(t)
	r := rand.New(rand.NewPCG(13, 17))
	across, after, last := contribsysValue(r), contribsysValue(r), contribsysValue(r)
	setenv := func(v string) string { return "\tos.Setenv(\"BUNDLE_GEMS__CONTRIBSYS__COM\", \"" + v + "\")\n" }

	big := acrossCut(across, 125_000)
	big = strings.TrimSuffix(big, "}\n")
	var b strings.Builder
	b.WriteString(big)
	fillTo(&b, 130_000)
	afterAt := b.Len()
	b.WriteString(setenv(after))
	fillTo(&b, 260_000)
	b.WriteString("}\n")
	bigText := b.String()

	blockA, blockB := keyBlock(r), keyBlock(r)
	var k strings.Builder
	k.WriteString("package pkg\n\nfunc keys() {\n")
	fillTo(&k, pieceText-len(blockA)/2)
	blockAAt := k.Len()
	k.WriteString(blockA)
	fillTo(&k, 125_000-len(blockB)/2)
	blockBAt := k.Len()
	k.WriteString(blockB)
	fillTo(&k, 200_000)
	k.WriteString("}\n")
	keyText := k.String()
	if blockAAt >= pieceText || blockAAt+len(blockA) <= pieceText || blockBAt >= 125_000 || blockBAt+len(blockB) <= 125_000 {
		t.Fatal("the key blocks do not cross the cuts")
	}
	tail := "package pkg\n\nfunc tail() {\n" + strings.TrimSuffix(setenv(last), "\n")

	files := map[string][]byte{
		"pkg/big.go":  []byte(bigText),
		"pkg/keys.go": []byte(keyText),
		"pkg/tail.go": []byte(tail),
		"pkg/zip.txt": []byte("PK\x03\x04 " + setenv(after)),
		"README.md":   []byte("# read check\n"),
	}
	a, err := New(Settings{Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	fx := anypacktest.New(t, "", files, domain.Scope{})
	started := time.Now()
	res := packtest.RunTask(t, a, fx.Job, Name, &executor.Executor{})
	t.Logf("task took %s", time.Since(started))
	doc, raw := anypacktest.ReadEnvelope(t, fx.Job, res)
	for _, v := range []string{across, after, last} {
		anypacktest.AssertAbsent(t, v, "envelope", raw)
		anypacktest.AssertTreeAbsent(t, v, fx.Job.Scratch)
		anypacktest.AssertResultAbsent(t, v, res)
	}
	if res.Status != domain.TaskSucceeded || !doc.Parse.OK {
		t.Fatalf("%s/%s %+v %+v", res.Status, res.Reason, doc.Outcome, doc.ToolErrors)
	}
	var got []string
	for _, o := range doc.Observations {
		got = append(got, o.Location.Path+":"+strconv.Itoa(o.Location.StartLine)+":"+o.RuleID+":"+o.RawRef.Execution)
	}
	slices.Sort(got)
	want := []string{
		"pkg/big.go:" + strconv.Itoa(lineOf(bigText, strings.Index(bigText, across))) + ":sidekiq-secret:" + execRead,
		"pkg/big.go:" + strconv.Itoa(lineOf(bigText, afterAt)) + ":sidekiq-secret:" + execScan,
		"pkg/keys.go:" + strconv.Itoa(lineOf(keyText, blockAAt)) + ":private-key:" + execScan,
		"pkg/keys.go:" + strconv.Itoa(lineOf(keyText, blockBAt)) + ":private-key:" + execRead,
		"pkg/tail.go:4:sidekiq-secret:" + execScan,
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("observations\n%v\nwant\n%v", got, want)
	}
	if !slices.Equal(doc.Coverage.ProcessedPaths, []string{"README.md", "pkg/big.go", "pkg/keys.go", "pkg/tail.go"}) || doc.Coverage.Units[UnitNotShownRead] != 1 ||
		!slices.Contains(doc.Limitations, LimFilesNotShownRead) || !slices.Contains(doc.Limitations, LimPiecesRead) {
		t.Fatalf("coverage %+v limitations %v", doc.Coverage, doc.Limitations)
	}
	if _, err := os.Stat(filepath.Join(fx.Job.Scratch, "analyzers", Name, "read")); !os.IsNotExist(err) {
		t.Fatalf("the read copy stayed: %v", err)
	}
	if doc.Outcome.ExitClass != obsdoc.ExitSuccessWithFindings {
		t.Fatalf("outcome %+v", doc.Outcome)
	}
}
