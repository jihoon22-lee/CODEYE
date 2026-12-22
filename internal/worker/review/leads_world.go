package review

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
)

// The closed world of one investigate task's leads
// (docs/REVIEW.md#단서-해석). A check that no other source of the project
// declares or writes a name (the one definition of a C or C++ prototype, an
// ordinary method's binding) reads every source of the language in the
// snapshot: inside or outside the run's scope and a pull request's changed
// files, on a secondary path, in a directory the review does not read as
// code, generated or not. Nothing it reads is sent; a definition found
// there is a hit resolve refuses with the file's own reason.
//
// A plain search for the name as a whole word (and, for a method, the words
// of code that may patch a class) rules out most sources before any is
// tokenized (holdsWord). A
// source the review withholds (by the secrets screen, its path or its
// content) is searched too but never tokenized or sent: holding the name,
// it leaves the question unanswered (lead_secret_withheld), as a source
// that is not UTF-8 text does (lead_read_failed). A source of the language
// the snapshot policy left out for credentials leaves every question of
// the language unanswered (lead_secret_withheld), as do one the snapshot
// holds as a Git LFS pointer only (lead_read_failed), sources of the
// language past maxWorldBytes and a question that would tokenize more than
// maxWorldFiles of them (lead_scan_limit). What the snapshot did not acquire
// is outside the world (worldOutside), as are its build outputs and
// dependency caches, and TypeScript's type declaration files, which emit no
// code (worldSource). The task's leads share what the world read and found,
// and each gets the answer it would get alone. The scan limits
// (maxScanFiles, maxScanBytes) stay with what a lead reads to send.

const (
	// maxWorldBytes bounds the bytes of one language's sources the world
	// reads and searches; maxWorldFiles the sources one question tokenizes
	// (a task asks one question a lead, at most record.MaxLeads).
	maxWorldBytes = 64 << 20
	maxWorldFiles = 200
)

// worldOutside are the reasons a snapshot gives for entries outside the
// closed world: build outputs and dependency caches, a submodule (another
// repository, as a dependency is), a link it did not follow (a target
// inside the snapshot is read under its own path), a special file, and a
// file the repository settings exclude (the project's own statement that
// the file is not part of what is reviewed, docs/DECISIONS.md A114).
var worldOutside = map[string]bool{"generated_or_cache": true, "submodule_not_acquired": true, "link_not_followed": true, "special_file_not_copied": true, reposettings.ViewExcluded: true}

// leadWorld is the closed world of one investigate task.
type leadWorld struct {
	r *leadResolver
	// read reads a source's verified bytes (worldBytes); false when the
	// snapshot gives none.
	read  func(source.Entry) (string, bool, error)
	texts map[string]string
	// opaque holds, for a source a question met, why no question may
	// tokenize it ("" when one may); untokenized the sources the reader
	// could not tokenize.
	opaque      map[string]string
	untokenized map[string]bool
	sets        map[string]*worldSet
	// holding caches the sources of a language holding a word; native and
	// methods each file's answer for a name, patches each file's patching.
	holding map[[2]string]map[string]bool
	native  map[[2]string]nativeFile
	methods map[[2]string]methodFile
	patches map[string]bool
	// classes caches whether a Python source of the world declares a class
	// of a name (pythonClass), metaclasses whether one declares a metaclass
	// of a name (pythonMetaclass).
	classes, metaclasses map[string]bool
}

// worldSet is the sources of one language the world read, in manifest
// order, or why it cannot answer for the language.
type worldSet struct {
	paths  []string
	reason string
}

// nativeFile is a C or C++ source's definitions of a name (nativeExternals);
// ok is false when the source cannot be tokenized.
type nativeFile struct {
	defs []nativeDecl
	ok   bool
}

// methodFile is what a JavaScript, TypeScript or Python source holds for a
// method's name: its sites (the brackets or class blocks that may give
// instances a member of the name, jsMemberSites, pyMemberSites) and whether
// it writes such a member.
type methodFile struct {
	owners []int
	writes bool
}

// closedWorld is the resolver's world, made at its first question.
func (r *leadResolver) closedWorld() *leadWorld {
	if r.world == nil {
		read := r.worldRead
		if read == nil {
			read = r.s.worldBytes
		}
		r.world = &leadWorld{r: r, read: read, texts: map[string]string{}, opaque: map[string]string{}, untokenized: map[string]bool{},
			sets: map[string]*worldSet{}, holding: map[[2]string]map[string]bool{}, native: map[[2]string]nativeFile{}, methods: map[[2]string]methodFile{},
			patches: map[string]bool{}, classes: map[string]bool{}, metaclasses: map[string]bool{}}
	}
	return r.world
}

// worldBytes reads the verified bytes of a source of the closed world, up to
// maxWorldBytes; false when the snapshot gives none for it. The world
// screens what it read itself (leadWorld.opaqueReason).
func (s *roleStage) worldBytes(e source.Entry) (string, bool, error) {
	if *e.Size > maxWorldBytes || domain.ValidateEvidencePath(e.Path) != nil {
		return "", false, nil
	}
	root, err := os.OpenRoot(s.j.Snapshot.SnapshotDir)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	b, err := sourceview.ReadVerified(root, e, maxWorldBytes)
	if err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

// worldSource reports a source of the world's language lang: C files for
// c, C and C++ files for cpp (nativeSource), else the files lang's lead
// resolver reads (javascript for JavaScript and TypeScript, python). A
// TypeScript type declaration file (.d.ts, .d.mts, .d.cts) emits no code,
// so it is none.
func worldSource(p, lang string) bool {
	switch lang {
	case "c", "cpp":
		return nativeSource(p, lang)
	case "javascript":
		if typeDeclarationPath(p) {
			return false
		}
	}
	return leadDefinitionLanguage(p) == lang
}

// sources reads the sources of lang. Which sources the world cannot read
// or pass the byte bound is decided before any is read.
func (w *leadWorld) sources(lang string) (*worldSet, error) {
	if s, ok := w.sets[lang]; ok {
		return s, nil
	}
	s := &worldSet{}
	var read []source.Entry
	var total int64
	withheld, unread := false, false
	for _, p := range w.r.catalog.ordered {
		e := w.r.catalog.files[p]
		switch {
		case !worldSource(p, lang) || e.Kind == "directory" || worldOutside[e.ExcludedReason]:
		case e.ExcludedReason == "credential_directory" || e.ExcludedReason == "secret_file_policy":
			withheld = true
		case e.Kind != "file" || e.Size == nil || e.SHA256 == "" || e.ExcludedReason != "":
			unread = true
		default:
			total += *e.Size
			read = append(read, e)
		}
	}
	switch {
	case withheld:
		s.reason = record.LeadWithheld
	case unread:
		s.reason = record.LeadReadFailed
	case total > maxWorldBytes:
		s.reason = record.LeadScanLimit
	}
	for _, e := range read {
		if s.reason != "" {
			break
		}
		if err := w.r.s.ctx.Err(); err != nil {
			return nil, err
		}
		if _, ok := w.texts[e.Path]; !ok {
			text, ok, err := w.read(e)
			switch {
			case err != nil:
				return nil, err
			case !ok:
				s.reason = record.LeadReadFailed
				continue
			}
			w.texts[e.Path] = text
		}
		s.paths = append(s.paths, e.Path)
	}
	if s.reason != "" {
		s.paths = nil
	}
	w.sets[lang] = s
	return s, nil
}

// holdingName is the set of sources of lang whose bytes hold word
// (holdsWord), else the reason the world cannot answer for lang.
func (w *leadWorld) holdingName(lang, word string) (map[string]bool, string, error) {
	s, err := w.sources(lang)
	if err != nil {
		return nil, "", err
	}
	if s.reason != "" {
		return nil, s.reason, nil
	}
	key := [2]string{lang, word}
	found, ok := w.holding[key]
	if !ok {
		found = map[string]bool{}
		for _, p := range s.paths {
			if holdsWord(w.texts[p], word) {
				found[p] = true
			}
		}
		w.holding[key] = found
	}
	return found, "", nil
}

// holdsWord reports text holding word where a token of it may stand: no
// ASCII letter or underscore just before it and no ASCII letter, digit or
// underscore just after it where word begins or ends with one (a longer
// name holds it there; a digit before it may end a number, as in 0x1).
// Every token the lead readers take for word is such an occurrence.
func holdsWord(text, word string) bool {
	for i := 0; i <= len(text); {
		k := strings.Index(text[i:], word)
		if k < 0 {
			return false
		}
		k += i
		end := k + len(word)
		before := k == 0 || !isIdentByte(word[0]) || !isIdentByte(text[k-1]) || text[k-1] >= '0' && text[k-1] <= '9'
		if before && (end == len(text) || !isIdentByte(word[len(word)-1]) || !isIdentByte(text[end])) {
			return true
		}
		i = k + 1
	}
	return false
}

// opaqueReason is why no question may tokenize the world's source p, or
// "": lead_secret_withheld when the review withholds it (the secrets
// screen, its path, its content), lead_read_failed when it is not UTF-8
// text. It is decided only for a source a question needs.
func (w *leadWorld) opaqueReason(p string) string {
	if why, ok := w.opaque[p]; ok {
		return why
	}
	b := []byte(w.texts[p])
	var why string
	switch {
	case w.r.s.secretFiles()[p] || record.Sensitive([]byte(p)) || w.r.s.sensitiveBlob(w.r.catalog.files[p], b):
		why = record.LeadWithheld
	case !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0:
		why = record.LeadReadFailed
	}
	w.opaque[p] = why
	return why
}

// opaqueAmong is why a question needing the world's sources paths cannot
// tokenize one of them (lead_secret_withheld before lead_read_failed), or
// "".
func (w *leadWorld) opaqueAmong(paths []string) string {
	reason := ""
	for _, p := range paths {
		switch w.opaqueReason(p) {
		case record.LeadWithheld:
			return record.LeadWithheld
		case record.LeadReadFailed:
			reason = record.LeadReadFailed
		}
	}
	return reason
}

// header is the text of the project header p a C or C++ translation unit
// includes, read for the unit's declarations and never sent, generated or
// not, inside or outside the run's scope and a pull request's change: false
// when the snapshot gives no bytes for it or no question may tokenize it
// (opaqueReason).
func (w *leadWorld) header(p string) (string, bool, error) {
	e, ok := w.r.catalog.files[p]
	if !ok || e.Kind != "file" || e.Size == nil || e.SHA256 == "" || e.ExcludedReason != "" {
		return "", false, nil
	}
	if _, ok := w.texts[p]; !ok {
		if err := w.r.s.ctx.Err(); err != nil {
			return "", false, err
		}
		text, ok, err := w.read(e)
		if err != nil || !ok {
			return "", false, err
		}
		w.texts[p] = text
	}
	if w.opaqueReason(p) != "" {
		return "", false, nil
	}
	return w.text(p), true, nil
}

// text is the world's source p as the lead's scan reads it.
func (w *leadWorld) text(p string) string {
	return strings.TrimSuffix(w.texts[p], "\n")
}

// nativeDefinitions are the definitions of name at namespace scope (not
// static, not conditional, no variable) the world's C or C++ source p
// holds; false when p cannot be tokenized.
func (w *leadWorld) nativeDefinitions(p, name string) ([]nativeDecl, bool) {
	key := [2]string{p, name}
	if f, ok := w.native[key]; ok {
		return f.defs, f.ok
	}
	var f nativeFile
	if u := newNativeUnit(p, w.text(p)); u != nil {
		f.ok = true
		for _, d := range u.decls(name) {
			if d.body && !d.static && !d.value && !d.conditional {
				f.defs = append(f.defs, d)
			}
		}
	}
	w.native[key] = f
	return f.defs, f.ok
}

// methodAnswer is whether the world leaves the member name of the class
// whose body (JavaScript, its "{") or block (Python, its name token) is
// owner in the anchor's file p the only member of the name an instance may
// have: "" when it does, else lead_ambiguous (a write of a member of the
// name, a source that may patch a class, or in a source whose
// declarations count a member of the name another class declares; with
// owner -1 every one counts), lead_definition_not_found (a source holding
// the name or a patching word the reader cannot tokenize) or the reason
// the world cannot answer. declarations nil counts none.
func (w *leadWorld) methodAnswer(lang, p, name string, owner int, declarations func(string) bool) (string, error) {
	named, reason, err := w.holdingName(lang, name)
	if err != nil || reason != "" {
		return reason, err
	}
	words := jsPatchWords
	if lang == "python" {
		words = pyPatchWords
	}
	patching := map[string]bool{}
	for _, word := range words {
		found, _, err := w.holdingName(lang, word)
		if err != nil {
			return "", err
		}
		for q := range found {
			patching[q] = true
		}
	}
	var candidates []string
	for _, q := range w.sets[lang].paths {
		if named[q] || patching[q] {
			candidates = append(candidates, q)
		}
	}
	if len(candidates) > maxWorldFiles {
		return record.LeadScanLimit, nil
	}
	if why := w.opaqueAmong(candidates); why != "" {
		return why, nil
	}
	for _, q := range candidates {
		patches, ok, err := w.patching(lang, q)
		switch {
		case err != nil:
			return "", err
		case !ok:
			return record.LeadDefinitionMissing, nil
		case patches:
			return record.LeadAmbiguous, nil
		case !named[q]:
			continue
		}
		f, ok := w.method(lang, q, name)
		switch {
		case !ok:
			return record.LeadDefinitionMissing, nil
		case f.writes, declarations != nil && declarations(q) && slices.ContainsFunc(f.owners, func(o int) bool { return q != p || o != owner }):
			return record.LeadAmbiguous, nil
		}
	}
	return "", nil
}

// mangledAnswer is whether the world leaves the Python class whose block's
// name token is owner in p the only class declaring the member symbol (a
// name __m Python mangles) among the classes whose name, leading
// underscores stripped, is class: each mangles it to the same _class__m. ""
// when it does, else lead_ambiguous, lead_definition_not_found (a source
// holding symbol the reader cannot tokenize) or the reason the world cannot
// answer.
func (w *leadWorld) mangledAnswer(p, symbol, class string, owner int) (string, error) {
	named, reason, err := w.holdingName("python", symbol)
	if err != nil || reason != "" {
		return reason, err
	}
	var candidates []string
	for _, q := range w.sets["python"].paths {
		if named[q] {
			candidates = append(candidates, q)
		}
	}
	if len(candidates) > maxWorldFiles {
		return record.LeadScanLimit, nil
	}
	if why := w.opaqueAmong(candidates); why != "" {
		return why, nil
	}
	for _, q := range candidates {
		f, ok := w.method("python", q, symbol)
		if !ok {
			return record.LeadDefinitionMissing, nil
		}
		tokens := w.tokens(q)
		for _, o := range f.owners {
			if strings.TrimLeft(tokens[o].text, "_") == class && (q != p || o != owner) {
				return record.LeadAmbiguous, nil
			}
		}
	}
	return "", nil
}

// tokens is the world's source p tokenized, or nil when the reader cannot
// tokenize it.
func (w *leadWorld) tokens(p string) []callToken {
	if w.untokenized[p] {
		return nil
	}
	tokens := leadTokens(p, w.text(p))
	if tokens == nil {
		w.untokenized[p] = true
	}
	return tokens
}

// patching reports a source of lang that may patch a class (jsPatches,
// pyPatches, a receiver of a Python setattr the world declares as a class:
// pythonClass, or as an instance of a metaclass: pythonMetaclass); false ok
// when it cannot be tokenized.
func (w *leadWorld) patching(lang, p string) (patches, ok bool, err error) {
	if v, seen := w.patches[p]; seen {
		return v, true, nil
	}
	tokens := w.tokens(p)
	if tokens == nil {
		return false, false, nil
	}
	if lang == "python" {
		var names, bases []string
		patches, names, bases = pyPatches(tokens)
		for _, name := range names {
			if patches {
				break
			}
			if patches, err = w.pythonClass(name); err != nil {
				return false, false, err
			}
		}
		for _, base := range bases {
			if patches {
				break
			}
			if patches, err = w.pythonMetaclass(base); err != nil {
				return false, false, err
			}
		}
	} else {
		patches = jsPatches(tokens)
	}
	w.patches[p] = patches
	return patches, true, nil
}

// pythonClass reports a class statement of name in a Python source of the
// world, or a source holding the name the world cannot read for one
// (withheld, not text, not tokenized, past maxWorldFiles): it may be one.
func (w *leadWorld) pythonClass(name string) (bool, error) {
	if v, ok := w.classes[name]; ok {
		return v, nil
	}
	found, reason, err := w.holdingName("python", name)
	if err != nil {
		return false, err
	}
	class := reason != "" || len(found) > maxWorldFiles
	for _, q := range w.sets["python"].paths {
		if class {
			break
		}
		if !found[q] {
			continue
		}
		tokens := w.tokens(q)
		if w.opaqueReason(q) != "" || tokens == nil {
			class = true
			break
		}
		for k := range tokens {
			if tokenIs(tokens, k, "class") && tokenIs(tokens, k+1, name) && statementStart(tokens, k) {
				class = true
				break
			}
		}
	}
	w.classes[name] = class
	return class, nil
}

// pythonMetaclass reports a class statement of name in a Python source of
// the world that is a metaclass (pyMetaclass, its bases outside its file
// read the same way), or a source holding the name the world cannot read
// for one: it may be one.
func (w *leadWorld) pythonMetaclass(name string) (bool, error) {
	if v, ok := w.metaclasses[name]; ok {
		return v, nil
	}
	// No class derives from itself: a name read again while it is read
	// adds nothing.
	w.metaclasses[name] = false
	found, reason, err := w.holdingName("python", name)
	if err != nil {
		return false, err
	}
	meta := reason != "" || len(found) > maxWorldFiles
	outside := func(base string) bool {
		if err != nil {
			return true
		}
		var m bool
		m, err = w.pythonMetaclass(base)
		return m
	}
	for _, q := range w.sets["python"].paths {
		if meta || err != nil {
			break
		}
		if !found[q] {
			continue
		}
		tokens := w.tokens(q)
		if w.opaqueReason(q) != "" || tokens == nil {
			meta = true
			break
		}
		blocks := pythonBlocks(tokens)
		for _, b := range blocks {
			if b.kind == "class" && tokens[b.name].text == name && pyMetaclass(tokens, blocks, b, outside) {
				meta = true
				break
			}
		}
	}
	if err != nil {
		return false, err
	}
	w.metaclasses[name] = meta
	return meta, nil
}

// method reads what the world's source p of lang holds for the method name;
// false when it cannot be tokenized.
func (w *leadWorld) method(lang, p, name string) (methodFile, bool) {
	key := [2]string{p, name}
	if f, ok := w.methods[key]; ok {
		return f, true
	}
	tokens := w.tokens(p)
	if tokens == nil {
		return methodFile{}, false
	}
	var f methodFile
	if lang == "python" {
		f.owners, f.writes = pyMemberSites(tokens, pythonBlocks(tokens), name)
	} else {
		f.owners, f.writes = jsMemberSites(tokens, name)
	}
	w.methods[key] = f
	return f, true
}
