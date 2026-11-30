package review

import (
	"go/scanner"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The lead readers read the project's own source, which may hold anything:
// no input may panic them, and a location they find lies in its file. The
// fuzz targets run them on mutated fixture trees (go test runs the seeds;
// go test -fuzz explores further); TestLeadReadersReadEveryPrefix runs them
// on every prefix of every fixture file.

// leadFile is one file of a lead reader's input; a refused file is withheld
// from the lead's scan.
type leadFile struct {
	path, text string
	refused    bool
}

// leadFixture is a tree of the lead tests, its anchor file and the symbol
// its lead names.
type leadFixture struct {
	tree     map[string]string
	anchor   string
	symbol   string
	withheld []string
}

// files lists the fixture's files, the anchor first.
func (x leadFixture) files() []leadFile {
	out := []leadFile{{path: x.anchor, text: x.tree[x.anchor], refused: slices.Contains(x.withheld, x.anchor)}}
	for _, p := range slices.Sorted(maps.Keys(x.tree)) {
		if p != x.anchor {
			out = append(out, leadFile{path: p, text: x.tree[p], refused: slices.Contains(x.withheld, p)})
		}
	}
	return out
}

// leadFixtures are the trees of the lead binding, reason and dry-run tests.
func leadFixtures() []leadFixture {
	var out []leadFixture
	for _, cases := range [][]bindCase{pythonScopingCases(), scriptScopingCases(), returnAnnotationCases(), specifierCases(),
		regexLiteralCases(), jsxCases(), methodCases(), rustScopingCases(), rustMethodCases(), nativeLookupCases()} {
		for _, c := range cases {
			out = append(out, leadFixture{c.tree, c.path, c.symbol, c.withheld})
		}
	}
	for _, c := range reasonCases() {
		out = append(out, leadFixture{c.tree, c.path, c.symbol, c.withheld})
	}
	for _, c := range prototypeCases() {
		out = append(out, leadFixture{tree: c.tree(), anchor: "native/app.c", symbol: "rate", withheld: c.withheld})
	}
	for _, c := range dryRunLeadCases(3) {
		out = append(out, leadFixture{tree: c.tree, anchor: c.anchor, symbol: "share"})
	}
	return append(out, leadFixture{tree: rustTree(rustWholeFile), anchor: "src/lib.rs", symbol: "price"})
}

// leadSeedFixtures are leadFixtures and the per-language call projects.
func leadSeedFixtures() []leadFixture {
	out := leadFixtures()
	projects := testCallProjects()
	for _, lang := range slices.Sorted(maps.Keys(projects)) {
		p := projects[lang]
		m := leadCallName.FindAllStringSubmatch(p.call, -1)
		out = append(out, leadFixture{tree: p.tree, anchor: p.caller, symbol: m[len(m)-1][1]})
	}
	return out
}

// leadSeedTexts are the fixture files of the languages langs, each once.
func leadSeedTexts(langs ...string) []string {
	var out []string
	for _, x := range leadSeedFixtures() {
		for _, f := range x.files() {
			if slices.Contains(langs, leadDefinitionLanguage(f.path)) && !slices.Contains(out, f.text) {
				out = append(out, f.text)
			}
		}
	}
	return out
}

// A fuzz input holds a tree as its files joined by "\x00", each one
// "path\x01text" with "!" before a withheld file's path; the first file is
// the anchor.
func encodeLeadFiles(files []leadFile) string {
	parts := make([]string, 0, len(files))
	for _, f := range files {
		p := f.path
		if f.refused {
			p = "!" + p
		}
		parts = append(parts, p+"\x01"+f.text)
	}
	return strings.Join(parts, "\x00")
}

// decodeLeadFiles reads encodeLeadFiles' form: at most eight files of clean
// relative paths, 64 KiB in all; false for anything else.
func decodeLeadFiles(s string) ([]leadFile, bool) {
	if len(s) > 1<<16 {
		return nil, false
	}
	var out []leadFile
	for part := range strings.SplitSeq(s, "\x00") {
		p, text, ok := strings.Cut(part, "\x01")
		refused := strings.HasPrefix(p, "!")
		p = strings.TrimPrefix(p, "!")
		if !ok || len(out) == 8 || p == "" || p == "." || len(p) > 128 || !utf8.ValidString(p) || path.Clean(p) != p || path.IsAbs(p) ||
			p == ".." || strings.HasPrefix(p, "../") || slices.ContainsFunc(out, func(f leadFile) bool { return f.path == p }) {
			return nil, false
		}
		out = append(out, leadFile{path: p, text: text, refused: refused})
	}
	return out, len(out) > 0
}

// leadCallName finds a name a call may use: an identifier before "(" or
// before type arguments and "(".
var leadCallName = regexp.MustCompile(`([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:(?:::)?<[^<>(){};]*>\s*)?\(`)

// leadReaderDepth is how much runLeadReaders reads: thorough reads up to
// nine names of the anchor (symbol and the names it calls), a whole-file and
// a one-line anchor, a scan below and at its limit; else symbol alone, the
// whole file, below the limit.
type leadReaderDepth bool

const (
	leadReadersThorough leadReaderDepth = true
	leadReadersLight    leadReaderDepth = false
)

// runLeadReaders runs the lead readers over files (the anchor first): each
// file's scan and declaration readers, then the definition and reason
// finders of the anchor, the scan served from memory. It fails on a token
// tree that breaks the scan's invariants or a location outside its file.
func runLeadReaders(t testing.TB, files []leadFile, symbol string, depth leadReaderDepth) {
	t.Helper()
	for _, f := range files {
		checkLeadFileReaders(t, f)
	}
	runLeadFinders(t, files, symbol, depth)
}

// runLeadFinders runs the definition and reason finders of files' anchor.
func runLeadFinders(t testing.TB, files []leadFile, symbol string, depth leadReaderDepth) {
	t.Helper()
	anchor := files[0]
	lang := leadDefinitionLanguage(anchor.path)
	if lang == "" || anchor.refused {
		return
	}
	entries := map[string]source.Entry{}
	lines := map[string]int{}
	for _, f := range files {
		size := int64(len(f.text))
		entries[f.path] = source.Entry{Path: f.path, Kind: "file", Size: &size, SHA256: "fuzz"}
		lines[f.path] = strings.Count(f.text, "\n") + 1
	}
	withheld := map[string]bool{}
	for _, f := range files {
		if f.refused {
			withheld[f.path] = true
		}
	}
	// The closed world reads the same files, a refused one withheld by the
	// screen (searched, never tokenized).
	r := &leadResolver{s: &roleStage{ctx: t.Context(), screen: secretScreen{state: screenApplied, withheld: withheld}}, catalog: newSourceCallCatalog(entries),
		sentPaths: map[string]bool{}}
	r.worldRead = func(e source.Entry) (string, bool, error) {
		for _, f := range files {
			if f.path == e.Path {
				return f.text, true, nil
			}
		}
		return "", false, nil
	}
	scan := func(limited bool) *leadScan {
		l := r.scan()
		for _, f := range files {
			if f.refused {
				l.readable[f.path], l.refused[f.path] = false, record.LeadWithheld
				continue
			}
			l.texts[f.path], l.readable[f.path] = f.text, true
		}
		l.limited = limited
		return l
	}
	names := []string{symbol}
	excerpts := func(string) []record.Excerpt {
		return []record.Excerpt{{Path: anchor.path, Start: 1, End: lines[anchor.path], Text: anchor.text}}
	}
	limits := []bool{false}
	if depth == leadReadersThorough {
		for _, m := range leadCallName.FindAllStringSubmatch(anchor.text, -1) {
			if len(names) < 9 && !slices.Contains(names, m[1]) {
				names = append(names, m[1])
			}
		}
		whole := excerpts("")
		excerpts = func(name string) []record.Excerpt {
			for n, line := range strings.Split(anchor.text, "\n") {
				if strings.Contains(line, name+"(") {
					return append(whole, record.Excerpt{Path: anchor.path, Start: n + 1, End: n + 1, Text: line})
				}
			}
			return whole
		}
		limits = []bool{false, true}
	}
	for _, name := range names {
		// The record checks take only such symbols (checkLeads).
		if !record.ValidEvidenceSymbol(name) {
			continue
		}
		for _, x := range excerpts(name) {
			for _, limited := range limits {
				// Go and Java definitions are the shared readers'; their
				// reasons are this layer's.
				if lang != "go" && lang != "java" {
					hits, _, err := r.definitions(scan(limited), name, x)
					if err != nil {
						t.Fatalf("definitions of %q: %v", name, err)
					}
					for _, h := range hits {
						checkLeadLocation(t, lines, h.loc)
						if h.extent.start != 0 {
							checkLeadLocation(t, lines, h.extent)
						}
					}
				}
				r.definitionMissing(scan(limited), x, name)
			}
		}
	}
}

// checkLeadLocation fails unless loc names lines of a file of the input.
func checkLeadLocation(t testing.TB, lines map[string]int, loc sourceCallLocation) {
	t.Helper()
	n, ok := lines[loc.path]
	if !ok || loc.start < 1 || loc.end < loc.start || loc.end > n {
		t.Fatalf("location %+v outside the input (%d lines)", loc, n)
	}
}

// checkLeadTokens fails unless tokens keep the invariants the readers index
// by: lines in order and inside the text, every bracket's close and parent
// pointing at its partner, depths following the parents. nil (the scan gave
// up) passes.
func checkLeadTokens(t testing.TB, text string, tokens []callToken) {
	t.Helper()
	lines := strings.Count(text, "\n") + 1
	opener := func(k int) bool {
		return !tokens[k].quoted && (tokens[k].text == "(" || tokens[k].text == "[" || tokens[k].text == "{")
	}
	closer := func(k int) bool {
		return !tokens[k].quoted && (tokens[k].text == ")" || tokens[k].text == "]" || tokens[k].text == "}")
	}
	for i, tok := range tokens {
		bad := ""
		switch {
		case tok.line < 1 || tok.endLine < tok.line || tok.endLine > lines || i > 0 && tok.line < tokens[i-1].endLine:
			bad = "lines"
		case tok.parent < -1 || tok.parent >= i || tok.parent == -1 && tok.depth != 0:
			bad = "parent"
		case tok.parent >= 0 && (!opener(tok.parent) || tokens[tok.parent].close < i || tok.depth != tokens[tok.parent].depth+1):
			bad = "parent's bracket"
		case opener(i) && (tok.close <= i || tok.close >= len(tokens) || !closer(tok.close) || tokens[tok.close].parent != i):
			bad = "close"
		case !opener(i) && tok.close != 0:
			bad = "close of no bracket"
		case closer(i) && (tok.parent < 0 || tokens[tok.parent].close != i):
			bad = "closer"
		case (tok.name || tok.quoted) && record.ValidEvidenceSymbol(tok.text) && !holdsWord(text, tok.text):
			// The closed world searches for a name before it tokenizes.
			bad = "missed by the word search"
		}
		if bad != "" {
			t.Fatalf("token %d %+v: %s (%d lines)", i, tok, bad, lines)
		}
	}
}

// leadTokenNames are the distinct names of tokens, the first limit of them.
func leadTokenNames(tokens []callToken, limit int) []string {
	var out []string
	for _, tok := range tokens {
		if tok.name && !tok.quoted && len(out) < limit && !slices.Contains(out, tok.text) {
			out = append(out, tok.text)
		}
	}
	return out
}

// checkLeadFileReaders runs the scan and the declaration readers of f's
// language over every name of f (the first sixteen), and fails on an index
// outside the tokens or a declaration outside the file.
func checkLeadFileReaders(t testing.TB, f leadFile) {
	t.Helper()
	lines := strings.Count(f.text, "\n") + 1
	all := record.Excerpt{Path: f.path, Start: 1, End: lines}
	declaration := func(d scriptDeclaration) {
		if d.start < 1 || d.end < d.start || d.end > lines || d.boundStart < d.start || d.boundStart > d.end || d.bound != 0 && (d.bound < d.boundStart || d.bound > d.end) {
			t.Fatalf("declaration %+v outside %s (%d lines)", d, f.path, lines)
		}
	}
	span := func(what string, first, last, n int) {
		if first < 0 || last < first || last >= n {
			t.Fatalf("%s %d-%d outside %d tokens of %s", what, first, last, n, f.path)
		}
	}
	switch lang := leadDefinitionLanguage(f.path); lang {
	case "python", "javascript":
		tokens := leadTokens(f.path, f.text)
		checkLeadTokens(t, f.text, tokens)
		python, typeScript := lang == "python", typeScriptPath(f.path)
		// The closed world reads for a class's patch only the sources holding a
		// word of one.
		patches, words := jsPatches, jsPatchWords
		var blocks []pyBlock
		if python {
			words, blocks = pyPatchWords, pythonBlocks(tokens)
			patches = func(tokens []callToken) bool {
				p, names, bases := pyPatches(tokens)
				return p || len(names) > 0 || len(bases) > 0
			}
		} else {
			jsAssigns(tokens)
		}
		if patches(tokens) && !slices.ContainsFunc(words, func(w string) bool { return holdsWord(f.text, w) }) {
			t.Fatalf("%s patches a class without a word of a patch", f.path)
		}
		var imports []scriptBinding
		if python {
			imports = pythonImports(tokens)
		} else {
			imports = javascriptImports(tokens)
		}
		for _, b := range imports {
			span("import binding", b.token, b.token, len(tokens))
		}
		for _, name := range leadTokenNames(tokens, 16) {
			if python {
				pyMemberSites(tokens, blocks, name)
			} else {
				jsMemberSites(tokens, name)
			}
			s := scriptScopesOf(tokens, name, python, typeScript, imports)
			s.moduleBindings()
			for _, o := range s.occurrences {
				s.shadowed(o.at)
				if python {
					pythonClassScope(s, o.at)
					if d, ok := pythonFunctionDeclaration(tokens, s.blocks, o.at); ok {
						declaration(d)
					}
					continue
				}
				bodiless(tokens, o.at)
				exportedDeclaration(tokens, o.at)
				if d, ok := jsFunctionDeclaration(tokens, o.at, typeScript); ok {
					declaration(d)
				}
			}
			if e := scriptExported(tokens, name, python, typeScript); e.found {
				declaration(e.decl)
			}
			exportClause(tokens, name)
		}
		for i := range tokens {
			scriptCall(tokens, i, python, typeScript)
		}
	case "rust":
		tokens := leadTokens(f.path, f.text)
		checkLeadTokens(t, f.text, tokens)
		rf := newRustFile(tokens)
		for _, fn := range rf.fns {
			span("fn", fn.first, fn.last, len(tokens))
		}
		for _, name := range leadTokenNames(tokens, 16) {
			for _, c := range rf.calls(all, name) {
				if out := rf.bind(c, name); out.hit != nil {
					span("bound fn", out.hit.first, out.hit.last, len(tokens))
				}
			}
			rf.valueItems(-1, name)
		}
	case "c", "cpp":
		masked, ok := nativeText(f.text)
		if ok && (len(masked) != len(f.text) || strings.Count(masked, "\n") != lines-1) {
			t.Fatalf("masked text of %s moved bytes or lines", f.path)
		}
		directives, cond := nativeDirectives(f.text)
		if len(cond) != lines+1 || slices.ContainsFunc(directives, func(d nativeDirective) bool { return d.line < 1 || d.line > lines }) {
			t.Fatalf("directives of %s outside its %d lines: %d marks, %+v", f.path, lines, len(cond), directives)
		}
		nativeIncludes(directives)
		u := newNativeUnit(f.path, f.text)
		if u == nil {
			return
		}
		checkLeadTokens(t, masked, u.tokens)
		for _, tok := range u.tokens {
			// The closed world searches the text as written.
			if tok.name && record.ValidEvidenceSymbol(tok.text) && !holdsWord(f.text, tok.text) {
				t.Fatalf("token %+v of %s missed by the word search", tok, f.path)
			}
		}
		for _, name := range leadTokenNames(u.tokens, 16) {
			for _, d := range u.decls(name) {
				span("declaration", d.first, d.last, len(u.tokens))
			}
			for _, i := range u.calls(all, name) {
				if _, fn, body, ok := u.callScope(i); ok && body >= 0 {
					u.shadowed(fn, body, name)
				}
			}
			u.macro(name)
			u.using(name)
		}
		for i := range u.tokens {
			switch {
			case tokenIs(u.tokens, i, "("):
				nativeSignature(u.tokens, i)
			case tokenIs(u.tokens, i, "{"):
				u.block(i)
				u.declScope(i)
			}
		}
	}
}

// leadFuzzTree decodes a fuzz tree whose anchor is in one of langs.
func leadFuzzTree(tree string, langs ...string) ([]leadFile, bool) {
	files, ok := decodeLeadFiles(tree)
	if !ok || !slices.Contains(langs, leadDefinitionLanguage(files[0].path)) {
		return nil, false
	}
	return files, true
}

// addLeadSeeds seeds f with the fixture trees whose anchor is in langs.
func addLeadSeeds(f *testing.F, langs ...string) {
	for _, x := range leadSeedFixtures() {
		if slices.Contains(langs, leadDefinitionLanguage(x.anchor)) {
			f.Add(encodeLeadFiles(x.files()), x.symbol)
		}
	}
}

// The JavaScript and TypeScript scan (a "/" read as division or as a
// regular expression literal, template expressions read as code, in a TSX
// file JSX markup read as opaque text and its expressions as code) and its
// import reader.
func FuzzLeadScriptTokens(f *testing.F) {
	for _, text := range leadSeedTexts("javascript") {
		f.Add(text)
	}
	for _, c := range slashCases() {
		f.Add(c.text)
	}
	for _, c := range jsxTokenCases() {
		f.Add(c.text)
	}
	for _, form := range angleForms() {
		f.Add(strings.Repeat(form.line, 3))
	}
	f.Fuzz(func(t *testing.T, text string) {
		for _, p := range []string{"app/fuzz.ts", "app/fuzz.tsx"} {
			tokens := leadTokens(p, text)
			checkLeadTokens(t, text, tokens)
			for _, b := range javascriptImports(tokens) {
				if b.token < 0 || b.token >= len(tokens) {
					t.Fatalf("import binding %+v outside %d tokens", b, len(tokens))
				}
			}
		}
	})
}

// The C and C++ scan (comments, strings, characters and directives
// blanked) and its directive reader.
func FuzzLeadNativeTokens(f *testing.F) {
	for _, text := range leadSeedTexts("c", "cpp") {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		checkLeadFileReaders(t, leadFile{path: "native/fuzz.c", text: text})
	})
}

// The Python scoping and declaration readers and the Python definition and
// reason finders.
func FuzzLeadPythonDefinitions(f *testing.F) {
	addLeadSeeds(f, "python")
	// An indented def whose body sits at its column: the first return
	// after it is no longer its own.
	f.Add(encodeLeadFiles([]leadFile{{path: "app/jobs.py", text: " def A:\n return 0"}}), "A")
	f.Fuzz(func(t *testing.T, tree, symbol string) {
		if files, ok := leadFuzzTree(tree, "python"); ok {
			runLeadReaders(t, files, symbol, leadReadersThorough)
		}
	})
}

// The JavaScript and TypeScript scoping, declaration and export readers and
// their definition and reason finders.
func FuzzLeadScriptDefinitions(f *testing.F) {
	addLeadSeeds(f, "javascript")
	f.Fuzz(func(t *testing.T, tree, symbol string) {
		if files, ok := leadFuzzTree(tree, "javascript"); ok {
			runLeadReaders(t, files, symbol, leadReadersThorough)
		}
	})
}

// The Rust item, use and pattern readers and the Rust definition and reason
// finders.
func FuzzLeadRustDefinitions(f *testing.F) {
	addLeadSeeds(f, "rust")
	f.Fuzz(func(t *testing.T, tree, symbol string) {
		if files, ok := leadFuzzTree(tree, "rust"); ok {
			runLeadReaders(t, files, symbol, leadReadersThorough)
		}
	})
}

// The C and C++ declaration, scope and include readers and their definition
// and reason finders (translation unit, external definitions).
func FuzzLeadNativeDefinitions(f *testing.F) {
	addLeadSeeds(f, "c", "cpp")
	f.Fuzz(func(t *testing.T, tree, symbol string) {
		if files, ok := leadFuzzTree(tree, "c", "cpp"); ok {
			runLeadReaders(t, files, symbol, leadReadersThorough)
		}
	})
}

// The Go and Java reason finders (the visibility of a refused file).
func FuzzLeadGoJavaReasons(f *testing.F) {
	addLeadSeeds(f, "go", "java")
	f.Fuzz(func(t *testing.T, tree, symbol string) {
		if files, ok := leadFuzzTree(tree, "go", "java"); ok {
			runLeadReaders(t, files, symbol, leadReadersThorough)
		}
	})
}

// Full lead resolution of a small tree, its windows included: no input may
// panic it, and every target lies in its file, bound to its blob, within the
// window limits, in a file the lead may send and outside the excerpts the
// request sent. Whether the lead may send a file is checked twice: by the
// input's own account (not withheld, inside the run's scope, in a
// pull-request run among the changed files) and by the resolver's (not on a
// secondary path either). A definition target not marked partial is checked
// apart from the readers that chose it: its lines cut no bracket pair or
// string and end on a line of code (leadWindowCut), so a declaration window
// cut short shows. The input names the anchor's tree and symbol; sent names
// lines of a second file the request also sent, bounds the run's scope and
// pull request (newLeadFuzzRun).
func FuzzLeadResolution(f *testing.F) {
	for i, x := range leadFixtures() {
		files := x.files()
		f.Add(encodeLeadFiles(files), x.symbol, uint16(0), uint16(0))
		if len(files) > 1 {
			f.Add(encodeLeadFiles(files), x.symbol, uint16(1<<6|8), uint16(0)) // lines 2 to 10 of the second file
			// The anchor as the scope, or its directory; a pull request
			// changing the anchor and the second file, or every other file.
			f.Add(encodeLeadFiles(files), x.symbol, uint16(0), []uint16{1, 1 | 8, 2 | 1<<8, 2 | 4 | 0x7f<<8}[i%4])
		}
	}
	f.Fuzz(func(t *testing.T, tree, symbol string, sent, bounds uint16) {
		files, ok := decodeLeadFiles(tree)
		if !ok || leadDefinitionLanguage(files[0].path) == "" || files[0].refused || !record.ValidEvidenceSymbol(symbol) {
			return
		}
		runLeadResolution(t, files, symbol, sent, bounds)
	})
}

// leadFuzzRun is the run of one FuzzLeadResolution input and the input's
// own account of the files its leads may send: those not withheld, inside
// scope (nil: the whole project) and, in a pull-request run, in changed.
type leadFuzzRun struct {
	s        *roleStage
	withheld map[string]bool
	scope    []string
	changed  map[string]bool
}

// newLeadFuzzRun reads the bounds of the run over files from bounds: with
// bit 0 the scope is the anchor (its directory with bit 3) and file k (1 to
// 4) where bit 3+k is set; with bit 1 the run is a pull request changing the
// anchor (unless bit 2 is set) and file k (1 to 7) where bit 7+k is set.
func newLeadFuzzRun(files []leadFile, bounds uint16) (domain.Scope, *domain.PullRequestJob, leadFuzzRun) {
	run := leadFuzzRun{withheld: map[string]bool{}}
	for _, f := range files {
		if f.refused {
			run.withheld[f.path] = true
		}
	}
	scope := domain.Scope{Kind: "full"}
	if bounds&1 != 0 {
		run.scope = []string{files[0].path}
		if dir := path.Dir(files[0].path); bounds&8 != 0 && dir != "." {
			run.scope[0] = dir
		}
		for k := 1; k < min(len(files), 5); k++ {
			if bounds>>(3+k)&1 != 0 {
				run.scope = append(run.scope, files[k].path)
			}
		}
		scope = domain.Scope{Kind: "paths", Paths: run.scope}
	}
	var pr *domain.PullRequestJob
	if bounds&2 != 0 {
		pr = &domain.PullRequestJob{Changed: []string{}}
		run.changed = map[string]bool{}
		for k, f := range files {
			if k == 0 && bounds&4 == 0 || k > 0 && bounds>>(7+k)&1 != 0 {
				pr.Changed = append(pr.Changed, f.path)
				run.changed[f.path] = true
			}
		}
		slices.Sort(pr.Changed)
	}
	return scope, pr, run
}

// refuses is why the input's own account keeps the lead from sending p, ""
// when it doesn't.
func (run leadFuzzRun) refuses(p string) string {
	switch {
	case run.withheld[p]:
		return "withheld"
	case run.scope != nil && !slices.ContainsFunc(run.scope, func(q string) bool { return p == q || strings.HasPrefix(p, q+"/") }):
		return "outside the scope"
	case run.changed != nil && !run.changed[p]:
		return "unchanged"
	}
	return ""
}

// runLeadResolution resolves a definition and a callers lead of symbol
// anchored in files[0] at each of its first four lines calling symbol (else
// at the whole file), the request having sent the lines around the anchor,
// and a callers lead anchored at the first definition found, and checks
// their targets.
func runLeadResolution(t *testing.T, files []leadFile, symbol string, sent, bounds uint16) {
	root := t.TempDir()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f.path))
		if os.MkdirAll(filepath.Dir(p), 0o700) != nil || os.WriteFile(p, []byte(f.text), 0o600) != nil {
			return // a tree no directory holds (a file and a directory of one name)
		}
	}
	snapshot, err := source.AcquireLocal(t.Context(), root, ".", t.TempDir(), source.DefaultLimits())
	if err != nil {
		return
	}
	scope, pr, run := newLeadFuzzRun(files, bounds)
	s := leadStage(t, analysis.Job{RunID: domain.NewID(), AttemptID: domain.NewID(), Epoch: 1, Profile: "deep-review", Snapshot: snapshot,
		Scratch: t.TempDir(), Scope: scope, PullRequest: pr, AllowModelReview: true})
	if len(run.withheld) > 0 {
		s.screen = secretScreen{state: screenApplied, withheld: run.withheld}
	}
	run.s = s
	excerpt := func(p string, start, end int) (record.Excerpt, bool) {
		e, ok := s.entries()[p]
		if !ok {
			return record.Excerpt{}, false
		}
		lines, ok, err := s.sourceLines(e, nil)
		if err != nil || !ok || len(lines) == 0 {
			return record.Excerpt{}, false
		}
		start = min(max(start, 1), len(lines))
		end = min(max(end, start), len(lines))
		return record.Excerpt{ID: record.ExcerptID(s.j.Snapshot.Digest, p, e.SHA256, start, end), Path: p, SHA256: e.SHA256, Start: start, End: end,
			Kind: windowKind(p), Origin: "context", Text: strings.Join(lines[start-1:end], "\n")}, true
	}
	whole, ok := excerpt(files[0].path, 1, 1<<20)
	if !ok {
		return
	}
	var extra []record.Excerpt
	if sent != 0 && len(files) > 1 {
		start := 1 + int(sent>>6&63)
		if x, ok := excerpt(files[1+int(sent>>12)%(len(files)-1)].path, start, start+int(sent&63)); ok {
			extra = append(extra, x)
		}
	}
	var anchors []int
	for n, line := range strings.Split(whole.Text, "\n") {
		if strings.Contains(line, symbol+"(") && len(anchors) < 4 {
			anchors = append(anchors, n+1)
		}
	}
	if len(anchors) == 0 {
		anchors = []int{0}
	}
	for _, n := range anchors {
		window, anchor := whole, whole
		if n > 0 {
			window, _ = excerpt(files[0].path, n-1, n+1)
			anchor = record.Narrow(window, s.j.Snapshot.Digest, n, n)
		}
		carried := append([]record.Excerpt{window}, extra...)
		hits := resolveFuzzLead(t, run, record.LeadNeedDefinition, symbol, anchor, carried)
		resolveFuzzLead(t, run, record.LeadNeedCallers, symbol, anchor, carried)
		// The callers of the definition found, anchored at its declaration.
		if len(hits) > 0 {
			d := hits[0].declaration()
			if x, ok := excerpt(d.path, d.start, d.end); ok {
				resolveFuzzLead(t, run, record.LeadNeedCallers, symbol, x, append([]record.Excerpt{x}, extra...))
			}
		}
	}
}

// resolveFuzzLead resolves a lead of symbol at anchor, the request having
// sent carried, checks its targets and returns a definition lead's hits.
func resolveFuzzLead(t *testing.T, run leadFuzzRun, need, symbol string, anchor record.Excerpt, carried []record.Excerpt) []leadHit {
	s := run.s
	l := record.Lead{ID: "lead_1", Need: need, Symbol: symbol, EvidenceID: anchor.ID, Suspicion: "호출한 함수가 오류를 돌려주는지 확인해야 한다."}
	out, err := s.resolveLeads([]record.Lead{l}, map[string]record.Excerpt{anchor.ID: anchor}, carried)
	if err != nil {
		t.Fatal(err)
	}
	var hits []leadHit
	if need == record.LeadNeedDefinition {
		r := s.newLeadResolver(carried)
		if hits, _, err = r.definitions(r.scan(), symbol, anchor); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range out[0].Targets {
		checkLeadTarget(t, run, carried, target)
	}
	return hits
}

// checkLeadTarget fails unless target is a window of its file's blob within
// the limits, in a file the lead may send, none of whose lines the request
// sent, and, as a definition target not marked partial, a window that cuts
// no code.
func checkLeadTarget(t *testing.T, run leadFuzzRun, carried []record.Excerpt, target record.LeadTarget) {
	t.Helper()
	s := run.s
	e, ok := s.entries()[target.Path]
	if !ok || target.SHA256 != e.SHA256 || target.ID != record.ExcerptID(s.j.Snapshot.Digest, target.Path, e.SHA256, target.Start, target.End) {
		t.Fatalf("target %+v not bound to its blob", target)
	}
	if why := run.refuses(target.Path); why != "" {
		t.Fatalf("target %+v in a file the lead may not send (%s)", target, why)
	}
	if why := s.newLeadResolver(carried).blocked(target.Path); why != "" {
		t.Fatalf("target %+v in a file the lead may not send (%s)", target, why)
	}
	lines, ok, err := s.sourceLines(e, nil)
	if err != nil || !ok || target.Start < 1 || target.End < target.Start || target.End > len(lines) || target.End-target.Start+1 > record.MaxLeadWindowLines ||
		record.JSONLen(strings.Join(lines[target.Start-1:target.End], "\n")) > maxWindowBytes {
		t.Fatalf("target %+v outside its %d lines or the window limits", target, len(lines))
	}
	if slices.ContainsFunc(carried, func(x record.Excerpt) bool {
		return x.Path == target.Path && x.Start <= target.End && target.Start <= x.End
	}) {
		t.Fatalf("target %+v holds lines the request sent", target)
	}
	if target.Origin == "context" && !target.Partial {
		if why := leadWindowCut(target.Path, strings.Join(lines, "\n"), target.Start, target.End); why != "" {
			t.Fatalf("target %+v is not partial but %s", target, why)
		}
	}
}

// leadSpan is a token of leadWindowCut: its lines and whether it opens or
// closes a bracket.
type leadSpan struct {
	line, endLine int
	open, close   bool
}

// leadSpans tokenizes text, a file at p, for leadWindowCut: Go with the
// standard scanner, Java with the shared scan, the other lead languages
// with the lead scan; false when the text cannot be read so.
func leadSpans(p, text string) ([]leadSpan, bool) {
	var out []leadSpan
	if leadDefinitionLanguage(p) == "go" {
		fset := token.NewFileSet()
		var sc scanner.Scanner
		failed := false
		sc.Init(fset.AddFile(p, -1, len(text)), []byte(text), func(token.Position, string) { failed = true }, 0)
		for {
			pos, tok, lit := sc.Scan()
			if tok == token.EOF || failed {
				break
			}
			if tok == token.SEMICOLON && lit == "\n" {
				continue // an inserted semicolon: no code of its own
			}
			line := fset.Position(pos).Line
			end := line
			if tok == token.STRING || tok == token.CHAR {
				end += strings.Count(lit, "\n")
			}
			out = append(out, leadSpan{line: line, endLine: end, open: tok == token.LPAREN || tok == token.LBRACK || tok == token.LBRACE,
				close: tok == token.RPAREN || tok == token.RBRACK || tok == token.RBRACE})
		}
		return out, !failed
	}
	var tokens []callToken
	switch leadDefinitionLanguage(p) {
	case "java":
		tokens = lexicalCallTokens(text, false, false, false, callMaxTokens)
	case "c", "cpp":
		tokens, _ = leadTokenScan("c", false, text)
	default:
		tokens = leadTokens(p, text)
	}
	if tokens == nil {
		return nil, false
	}
	for _, tok := range tokens {
		code := !tok.quoted && !tok.stringLiteral
		out = append(out, leadSpan{line: tok.line, endLine: tok.endLine, open: code && strings.Contains("([{", tok.text) && len(tok.text) == 1,
			close: code && strings.Contains(")]}", tok.text) && len(tok.text) == 1})
	}
	return out, true
}

// leadWindowCut is how lines start to end of text, a file at p, cut its
// code, "" when they don't: a bracket opened in them closes in them; one
// closed in them opened in them or, on their first line, before it (code a
// declaration follows); no token crosses their first or last line; and
// their last line holds a token or, in C and C++, a preprocessor line. The
// check reads the brackets apart from the lead's own pairing; a text it
// cannot tokenize, or whose brackets do not pair, passes.
func leadWindowCut(p, text string, start, end int) string {
	spans, ok := leadSpans(p, text)
	if !ok {
		return ""
	}
	partner := make([]int, len(spans))
	var stack []int
	for i, sp := range spans {
		switch {
		case sp.open:
			stack = append(stack, i)
		case sp.close:
			if len(stack) == 0 {
				return ""
			}
			partner[i], partner[stack[len(stack)-1]] = stack[len(stack)-1], i
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) > 0 {
		return ""
	}
	last := false
	for i, sp := range spans {
		switch {
		case sp.line < start && sp.endLine >= start || sp.line <= end && sp.endLine > end:
			return "a token crosses its first or last line"
		case sp.line < start || sp.line > end:
			continue
		case sp.open && spans[partner[i]].line > end:
			return "a bracket it opens closes after it"
		case sp.close && spans[partner[i]].line < start && sp.line != start:
			return "a bracket it closes opened before it"
		}
		last = last || sp.endLine == end
	}
	if !last && !nativeDirectiveLine(p, text, end) {
		return "its last line holds no code"
	}
	return ""
}

// nativeDirectiveLine reports whether line n of text, a file at p, is a C
// or C++ preprocessor line or a continuation of one.
func nativeDirectiveLine(p, text string, n int) bool {
	if lang := leadDefinitionLanguage(p); lang != "c" && lang != "cpp" {
		return false
	}
	lines := strings.Split(text, "\n")
	for k := n - 1; k >= 0 && k < len(lines); k-- {
		if strings.HasPrefix(strings.TrimSpace(lines[k]), "#") {
			return true
		}
		if k == 0 || !strings.HasSuffix(strings.TrimRight(lines[k-1], " \t\r"), "\\") {
			return false
		}
	}
	return false
}

// FuzzLeadResolution's check of a whole window tells a declaration cut
// short (the brackets of a call over lines, a raw string, a Python body)
// from one whole, and reads a C macro line and a closer that ends code
// before the declaration as whole.
func TestLeadWindowCutTellsACutDeclaration(t *testing.T) {
	for _, c := range []struct {
		path, text string
		start, end int
		cut        bool
	}{
		{"app/run.ts", "const mk = () => create<A, B>(\n  1,\n  2,\n);\n", 1, 1, true},
		{"app/run.ts", "const mk = () => create<A, B>(\n  1,\n  2,\n);\n", 1, 4, false},
		{"app/run.ts", "const mk = () => create<A, B>(\n  1,\n  2,\n);\n\n", 1, 5, true},
		{"app/run.go", "package app\n\nfunc mk() string {\n\treturn `a\nb`\n}\n", 3, 4, true},
		{"app/run.go", "package app\n\nfunc mk() string {\n\treturn `a\nb`\n}\n", 3, 6, false},
		{"app/run.py", "def mk(x):\n    return f(\n        x)\n", 1, 2, true},
		{"app/run.py", "def mk(x):\n    return f(\n        x)\n", 1, 3, false},
		{"native/app.c", "#define mk(x) \\\n  ((x) + 1)\nint f(void) { return mk(1); }\n", 1, 2, false},
		{"native/app.c", "int g(void) { if (1) {\n} int mk(void) {\n  return 1;\n}\n}\n", 2, 4, false},
		{"native/app.c", "int g(void) {\n  return 1;\n}\n", 2, 3, true},
	} {
		if got := leadWindowCut(c.path, c.text, c.start, c.end); (got != "") != c.cut {
			t.Errorf("%s lines %d-%d of %q: cut %q, want cut %v", c.path, c.start, c.end, c.text, got, c.cut)
		}
	}
}

// Every prefix of every fixture file, the rest of its tree whole, passes
// through the file's readers and the anchor's finders.
func TestLeadReadersReadEveryPrefix(t *testing.T) {
	checked := map[string]bool{}
	for _, x := range leadFixtures() {
		files := x.files()
		for k, f := range files {
			if leadDefinitionLanguage(f.path) == "" {
				continue
			}
			// The file readers depend on the file alone: each text once.
			key := path.Ext(f.path) + "\x00" + f.text
			read := !checked[key]
			checked[key] = true
			cut := slices.Clone(files)
			for n := range len(f.text) + 1 {
				cut[k].text = f.text[:n]
				if read {
					checkLeadFileReaders(t, cut[k])
				}
				runLeadFinders(t, cut, x.symbol, leadReadersLight)
			}
		}
	}
}
