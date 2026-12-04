package review

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// The repository map (docs/REVIEW.md#저장소-지도) is a deterministic list the
// platform computes for an investigation request: the review files of its
// scope with what the request sent of each, the top-level declarations of
// the lines it did not send, and the call bindings between files
// (sourceCalls.from, the bindings the lead resolution and the contract
// comparison use). It is no evidence and is not stored; the record keeps its
// counts. It takes only the room the request leaves.

// Bounds of one map's computation.
const (
	mapMaxFiles     = 4000
	mapMaxReadBytes = 64 << 20
	mapFileSymbols  = 64
	mapFileRelation = 32
	// mapMinBytes is the smallest map worth sending.
	mapMinBytes = 1024
)

// What a request sent of a mapped file.
const (
	mapWhole   = "whole"
	mapPartial = "partial"
	mapAbsent  = "absent"
)

type repoMapInput struct {
	Files       []repoMapFile     `json:"files"`
	Relations   []repoMapRelation `json:"relations,omitempty"`
	HiddenFiles int               `json:"hidden_files,omitempty"`
	Trimmed     bool              `json:"trimmed,omitempty"`
}

type repoMapFile struct {
	Path      string          `json:"path"`
	Module    string          `json:"module"`
	Sent      string          `json:"sent"`
	PathClass string          `json:"path_class,omitempty"`
	Symbols   []repoMapSymbol `json:"symbols,omitempty"`
}

type repoMapSymbol struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

type repoMapRelation struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Symbol string `json:"symbol"`
}

// mapCap is the most bytes a map may take: 1/16 of the request, 2 to 32 KiB.
func mapCap(request int) int { return min(max(request/16, 2<<10), 32<<10) }

// offerMap computes the map of an investigation request whose input is in
// and whose contract is contract, and puts it in the request when it adds a
// file the request does not send whole and the room left holds at least
// mapMinBytes; the record keeps its counts (RepositoryMap). The map
// instruction is attached only with a map.
func (s *roleStage) offerMap(in *investigateInput, contract string, sent []record.Excerpt) error {
	m, bounded, err := s.repositoryMap(sent)
	rec := &record.RepositoryMap{State: record.MapNotNeeded, Bounded: bounded}
	s.rec.RepositoryMap = rec
	switch {
	case err != nil:
		rec.State = record.MapFailed
		return nil
	case m == nil:
		return nil
	}
	rec.Hidden = m.HiddenFiles
	if !slices.ContainsFunc(m.Files, func(f repoMapFile) bool { return f.Sent != mapWhole }) {
		return nil
	}
	pack := s.pack
	sel, err := reviewpack.WithOption(s.pack, reviewpack.MapFile)
	if err != nil {
		return err
	}
	s.pack = sel
	body, err := marshal(*in)
	if err != nil {
		s.pack, rec.State = pack, record.MapFailed
		return nil
	}
	used, _ := s.fits(s.instructions(contract), body, true)
	room := min(mapCap(s.limit().request), s.limit().request-used-len(`,"repository_map":`))
	for range 4 {
		if room < mapMinBytes {
			break
		}
		fitted, trim := trimMap(*m, room)
		x := *in
		x.Scope.RepositoryMap = &fitted
		b, err := marshal(x)
		if err != nil {
			break
		}
		n, ok := s.fits(s.instructions(contract), b, true)
		if ok {
			size := mapBytes(fitted)
			*in = x
			*rec = record.RepositoryMap{State: record.MapSent, Files: len(fitted.Files), Symbols: symbolCount(fitted), Relations: len(fitted.Relations),
				Bytes: size, Hidden: m.HiddenFiles, Trimmed: trim, Bounded: bounded}
			return nil
		}
		room -= n - s.limit().request + 64
	}
	s.pack, rec.State = pack, record.MapNoRoom
	return nil
}

func mapBytes(m repoMapInput) int {
	b, _ := json.Marshal(m)
	return len(b)
}

func symbolCount(m repoMapInput) int {
	n := 0
	for _, f := range m.Files {
		n += len(f.Symbols)
	}
	return n
}

// trimMap takes off the map's end until it holds at most limit bytes: the
// symbols of the last files first, then the last relations, then the last
// files (and the relations naming them). It counts each step.
func trimMap(m repoMapInput, limit int) (repoMapInput, record.MapTrim) {
	var trim record.MapTrim
	out := repoMapInput{Files: slices.Clone(m.Files), Relations: slices.Clone(m.Relations), HiddenFiles: m.HiddenFiles}
	size := mapBytes(out)
	if size <= limit {
		return out, trim
	}
	out.Trimmed = true
	size = mapBytes(out)
	symBytes := func(f repoMapFile) int {
		if len(f.Symbols) == 0 {
			return 0
		}
		b, _ := json.Marshal(f.Symbols)
		return len(b) + len(`,"symbols":`)
	}
	for i := len(out.Files) - 1; i >= 0 && size > limit; i-- {
		if n := len(out.Files[i].Symbols); n > 0 {
			size -= symBytes(out.Files[i])
			trim.Symbols += n
			out.Files[i].Symbols = nil
		}
	}
	for len(out.Relations) > 0 && size > limit {
		b, _ := json.Marshal(out.Relations[len(out.Relations)-1])
		size -= len(b) + 1
		out.Relations = out.Relations[:len(out.Relations)-1]
		trim.Relations++
	}
	for len(out.Files) > 1 && size > limit {
		b, _ := json.Marshal(out.Files[len(out.Files)-1])
		size -= len(b) + 1
		out.Files = out.Files[:len(out.Files)-1]
		trim.Files++
	}
	// The estimate is checked once by encoding.
	for len(out.Files) > 1 && mapBytes(out) > limit {
		out.Files = out.Files[:len(out.Files)-1]
		trim.Files++
	}
	if len(out.Relations) > 0 {
		kept := map[string]bool{}
		for _, f := range out.Files {
			kept[f.Path] = true
		}
		n := len(out.Relations)
		out.Relations = slices.DeleteFunc(out.Relations, func(r repoMapRelation) bool { return !kept[r.From] || !kept[r.To] })
		trim.Relations += n - len(out.Relations)
	}
	return out, trim
}

// repositoryMap computes the map of a request that sent sent: nil without a
// review file in its scope. bounded says the computation stopped at one of
// its bounds.
func (s *roleStage) repositoryMap(sent []record.Excerpt) (*repoMapInput, bool, error) {
	rule := s.h.secondary()
	g := codeGroupsFor(s.j.Snapshot.Manifest, s.j.Scope, rule, changedPaths(s.j), true)
	var modules []string
	if s.slice != nil {
		modules = s.slice.Modules
	}
	var files []source.Entry
	module := map[string]string{}
	bounded := false
	for _, key := range g.order {
		id := moduleID(key)
		if modules != nil && !slices.Contains(modules, id) {
			continue
		}
		for _, e := range g.files[key] {
			// A pull-request run maps the changed files only.
			if g.tier != nil && g.tierOf(e.Path) != tierChanged {
				continue
			}
			if len(files) == mapMaxFiles {
				bounded = true
				break
			}
			files = append(files, e)
			module[e.Path] = id
		}
	}
	if len(files) == 0 {
		return nil, bounded, nil
	}
	ranges := map[string][][2]int{}
	for _, e := range sent {
		if e.Kind != record.KindRemoved {
			ranges[e.Path] = append(ranges[e.Path], [2]int{e.Start, e.End})
		}
	}
	var readBytes int64
	texts := map[string]string{}
	hidden := map[string]bool{}
	read := func(e source.Entry) (string, bool, error) {
		if err := s.ctx.Err(); err != nil {
			return "", false, err
		}
		if t, ok := texts[e.Path]; ok {
			return t, true, nil
		}
		if hidden[e.Path] || module[e.Path] == "" && !callPathMetadata(e.Path) {
			return "", false, nil
		}
		if s.secretFiles()[e.Path] || s.screen.unread[e.Path] || record.Sensitive([]byte(e.Path)) {
			hidden[e.Path] = true
			return "", false, nil
		}
		if e.Size == nil || readBytes+*e.Size > mapMaxReadBytes {
			bounded = true
			return "", false, nil
		}
		readBytes += *e.Size
		text, reason, err := s.reviewSource(e)
		if err != nil {
			return "", false, err
		}
		if reason != "" {
			hidden[e.Path] = true
			return "", false, nil
		}
		texts[e.Path] = text
		return text, true, nil
	}
	m := &repoMapInput{Files: []repoMapFile{}}
	index := s.callCatalog().calls(read)
	tierOf := map[string]int{}
	var relations []repoMapRelation
	perFile := map[string]int{}
	for _, e := range files {
		text, ok, err := read(e)
		if err != nil {
			return nil, bounded, err
		}
		if !ok || g.secondary[e.Path] != "" || record.SourceKind(e.Path) != "code" || record.GeneratedHeader([]byte(text)) {
			continue
		}
		calls, err := index.from(e.Path, ".")
		if err != nil {
			return nil, bounded, err
		}
		for _, c := range calls {
			if c.callee.path == e.Path || module[c.callee.path] == "" || hidden[c.callee.path] || !mapName(c.symbol) {
				continue
			}
			r := repoMapRelation{From: e.Path, To: c.callee.path, Symbol: c.symbol}
			if slices.Contains(relations, r) {
				continue
			}
			if perFile[e.Path] >= mapFileRelation {
				// A file's relations past its bound are left out.
				bounded = true
				continue
			}
			relations = append(relations, r)
			perFile[e.Path]++
		}
	}
	for _, r := range relations {
		if len(ranges[r.From]) > 0 {
			setTier(tierOf, r.To, 0)
		}
		if len(ranges[r.To]) > 0 {
			setTier(tierOf, r.From, 1)
		}
	}
	sentModules := map[string]bool{}
	for p := range ranges {
		if id := module[p]; id != "" {
			sentModules[id] = true
		}
	}
	type entry struct {
		file repoMapFile
		tier int
		at   int
	}
	var entries []entry
	for i, e := range files {
		if hidden[e.Path] {
			continue
		}
		text, ok := texts[e.Path]
		if !ok {
			if _, _, err := read(e); err != nil {
				return nil, bounded, err
			}
			if hidden[e.Path] {
				continue
			}
			text, ok = texts[e.Path]
		}
		f := repoMapFile{Path: e.Path, Module: module[e.Path], Sent: mapAbsent}
		class := g.secondary[e.Path]
		if class == "" && record.SourceKind(e.Path) == "test" {
			class = "test"
		}
		f.PathClass = class
		lines := 0
		if ok {
			lines = strings.Count(text, "\n") + 1
		}
		if rs := ranges[e.Path]; len(rs) > 0 {
			f.Sent = mapPartial
			if ok && covers(rs, lines) {
				f.Sent = mapWhole
			}
		}
		if ok && f.Sent != mapWhole && class == "" && !record.GeneratedHeader([]byte(text)) {
			for _, sym := range declarations(e.Path, text) {
				if len(f.Symbols) == mapFileSymbols {
					bounded = true
					break
				}
				if !inRanges(ranges[e.Path], sym.Line) {
					f.Symbols = append(f.Symbols, sym)
				}
			}
		}
		t := 3
		switch {
		case class != "":
			t = 4
		case f.Sent != mapAbsent || sentModules[f.Module]:
			t = 2
		}
		if x, set := tierOf[e.Path]; set && class == "" {
			t = min(t, x)
		}
		entries = append(entries, entry{f, t, i})
	}
	m.HiddenFiles = len(hidden)
	slices.SortStableFunc(entries, func(a, b entry) int { return a.tier - b.tier })
	for _, x := range entries {
		m.Files = append(m.Files, x.file)
	}
	m.Relations = relations
	return m, bounded, nil
}

func setTier(t map[string]int, p string, tier int) {
	if x, ok := t[p]; !ok || tier < x {
		t[p] = tier
	}
}

// covers reports whether ranges cover lines 1..n.
func covers(ranges [][2]int, n int) bool {
	rs := slices.Clone(ranges)
	slices.SortFunc(rs, func(a, b [2]int) int { return a[0] - b[0] })
	next := 1
	for _, r := range rs {
		if r[0] > next {
			return false
		}
		next = max(next, r[1]+1)
	}
	return next > n
}

func inRanges(ranges [][2]int, line int) bool {
	return slices.ContainsFunc(ranges, func(r [2]int) bool { return r[0] <= line && line <= r[1] })
}

// mapName reports a name the map may show: an identifier that is no
// sensitive value.
// A method is Type.Method.
func mapName(name string) bool {
	if name == "" || len(name) > 128 || record.Sensitive([]byte(name)) {
		return false
	}
	for part := range strings.SplitSeq(name, ".") {
		if !record.ValidEvidenceSymbol(part) {
			return false
		}
	}
	return strings.Count(name, ".") <= 1
}

// The fixed keyword table of the declaration heads the map reads outside Go,
// at the start of a line (a top-level declaration). It names a declaration;
// it does not bind a name to its definition.
var declarationHeads = map[string][]struct {
	re   *regexp.Regexp
	kind string
}{
	"python": {
		{regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z_]\w*)`), "function"},
		{regexp.MustCompile(`^class\s+([A-Za-z_]\w*)`), "class"},
	},
	"javascript": {
		{regexp.MustCompile(`^(?:export\s+(?:default\s+)?)?(?:async\s+)?function\*?\s+([A-Za-z_$][\w$]*)`), "function"},
		{regexp.MustCompile(`^(?:export\s+(?:default\s+)?)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`), "class"},
		{regexp.MustCompile(`^(?:export\s+)?(?:const|let)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s+)?(?:function\b|\([^)]*\)\s*(?::[^=]+)?=>|[A-Za-z_$][\w$]*\s*=>)`), "function"},
	},
	"java": {
		{regexp.MustCompile(`^(?:(?:public|protected|private|abstract|final|static|sealed|non-sealed|strictfp)\s+)*(?:class|interface|enum|record|@interface)\s+([A-Za-z_]\w*)`), "type"},
	},
	"rust": {
		{regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:const\s+)?(?:async\s+)?(?:unsafe\s+)?(?:extern\s+"[^"]*"\s+)?fn\s+([A-Za-z_]\w*)`), "function"},
		{regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|union)\s+([A-Za-z_]\w*)`), "type"},
	},
	"cpp": {
		{regexp.MustCompile(`^(?:[A-Za-z_][\w:<>,\s\*&]*?[\s\*&])([A-Za-z_][\w:~]*)\s*\([^;]*$`), "function"},
	},
}

// declarations are the top-level declarations of a code file in line
// order: Go by its parser, the other languages by declarationHeads.
func declarations(p, text string) []repoMapSymbol {
	var out []repoMapSymbol
	add := func(name, kind string, line int) {
		if mapName(name) {
			out = append(out, repoMapSymbol{Name: name, Kind: kind, Line: line})
		}
	}
	if path.Ext(p) == ".go" {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, text, parser.SkipObjectResolution)
		if err != nil {
			return nil
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				name, kind := d.Name.Name, "function"
				if d.Recv != nil && len(d.Recv.List) == 1 {
					if recv := receiverName(d.Recv.List[0].Type); recv != "" {
						name, kind = recv+"."+name, "method"
					}
				}
				add(name, kind, fset.Position(d.Pos()).Line)
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, sp := range d.Specs {
					if ts, ok := sp.(*ast.TypeSpec); ok {
						add(ts.Name.Name, "type", fset.Position(ts.Pos()).Line)
					}
				}
			}
		}
		return out
	}
	lang := record.SourceEcosystem(p)
	heads, ok := declarationHeads[lang]
	if !ok {
		return nil
	}
	for i, line := range strings.Split(text, "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		if lang == "cpp" && (strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "return") || strings.HasPrefix(line, "else")) {
			continue
		}
		for _, h := range heads {
			if m := h.re.FindStringSubmatch(line); m != nil {
				name := m[1]
				if lang == "cpp" {
					name = name[strings.LastIndex(name, ":")+1:]
				}
				add(name, h.kind, i+1)
				break
			}
		}
	}
	return out
}

func receiverName(x ast.Expr) string {
	switch t := x.(type) {
	case *ast.StarExpr:
		return receiverName(t.X)
	case *ast.IndexExpr:
		return receiverName(t.X)
	case *ast.IndexListExpr:
		return receiverName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}
