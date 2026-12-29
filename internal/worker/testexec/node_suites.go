package testexec

import (
	"bytes"
	"fmt"
	"path"
	"strings"
	"text/scanner"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
)

// In the absence of a package manifest, use only explicit node:test files.
// Never let Node enumerate the working copy: it can include generated files
// and suites outside the selected paths.
func standaloneNodePlans(job analysis.Job, packaged int) []testPlan {
	packages := map[string]bool{}
	for _, entry := range job.Snapshot.Manifest.Entries {
		if path.Base(entry.Path) == "package.json" {
			dir := path.Dir(entry.Path)
			if dir == "." {
				return nil
			}
			packages[dir] = true
		}
	}
	candidates := anypack.Files(job, func(file string) bool {
		ext := path.Ext(file)
		switch ext {
		case ".js", ".cjs", ".mjs", ".ts", ".cts", ".mts":
		default:
			return false
		}
		// Node also interprets patterns in positional arguments.
		if !strings.HasSuffix(file, ".test"+ext) || anypack.ThirdPartyDirectory(file) || strings.ContainsAny(file, "*?[]{}()\\") {
			return false
		}
		for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
			if packages[dir] {
				return false
			}
		}
		return true
	}, true)
	var out []testPlan
	size := 0
	for _, e := range candidates {
		if e.Size == nil || *e.Size > 1<<20 {
			continue
		}
		body, err := govet.ReadSnapshotFile(job.Snapshot.SnapshotDir, e.Path)
		if err != nil || !registersNodeTest(body) {
			continue
		}
		arg := "./" + e.Path
		if len(out) == 0 || size+len(arg)+1 > 32<<10 || len(out[len(out)-1].args) >= 128 {
			// A package at the repository root rules out standalone files.
			// Use the free root key, then continue after the npm module keys.
			key := jsUnit
			if len(out) > 0 {
				key = fmt.Sprintf("%s.m%02d", jsUnit, packaged+len(out))
			}
			p := task(key, ".", "Node.js 단위 테스트")
			p.runner, p.standaloneNode = "node-test", true
			out = append(out, p)
			size = 0
		}
		p := &out[len(out)-1]
		p.args = append(p.args, arg)
		size += len(arg) + 1
	}
	return out
}

// A file that merely imports node:test is reported by Node as one passing
// file. Look for a registration too. Scan the shared lexical subset (simple
// imports, require and calls) so comments and quoted examples do not qualify.
func registersNodeTest(body []byte) bool {
	if !bytes.Contains(body, []byte("node:test")) {
		return false
	}
	var lex scanner.Scanner
	lex.Init(bytes.NewReader(body))
	// Single-quoted JavaScript strings can contain multiple characters.
	lex.Error = func(*scanner.Scanner, string) {}
	var first, second, last string
	var imported, called, typeOnly bool
	for tok := lex.Scan(); tok != scanner.EOF; tok = lex.Scan() {
		token := lex.TokenText()
		switch token {
		case "import":
			typeOnly = false
		case "type":
			if last == "import" {
				typeOnly = true
			}
		case "'node:test'", `"node:test"`:
			if last == "from" && !typeOnly || last == "(" && second == "require" {
				imported = true
			}
		case "(":
			direct := (last == "test" || last == "it") && (second != "." || first == ")")
			modifier := (first == "test" || first == "it") && second == "." && (last == "skip" || last == "only" || last == "todo")
			called = called || direct || modifier
		}
		if imported && called {
			return true
		}
		first, second, last = second, last, token
	}
	return false
}
