package review

import (
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Method calls of definition leads in Python, JavaScript and TypeScript
// files (docs/REVIEW.md#단서-해석): a call of the lead's name through this,
// self or a class's name binds to a method a class body declares only when
// nothing else can answer it at run time.
//
// A method no other class can override binds to its class's declaration: a
// JavaScript private method (this.#m), a TypeScript private one, a Python
// name-mangled one (self.__m), and a static method called through the name
// of a class the anchor's file declares or imports by name (Class.m; in
// Python a staticmethod or classmethod). An ordinary method (this.m,
// self.m) binds in a closed world only (leadWorld.methodAnswer): its class
// body declares the name once, as a method; no source of the language
// writes a member of the name through any receiver or patches a class
// (jsPatches, pyPatches); and no other class declares a member of the name.
// TypeScript's declarations that emit no code (a type declaration file, a
// declare block, an abstract or declare member without a body: jsAmbient,
// jsAmbientMember) are none of these. An instance's own members of computed
// names (this[k] = ..., setattr(self, k, v)) may shadow it at run time; the
// resolver follows the declaration there, as an editor does. The receiver
// must be the instance:
// in JavaScript this in a method of the class, through arrow functions only;
// in Python self as the first parameter of a plain method directly in the
// class body, bound nowhere else. A method the class does not declare (an
// inherited one) stays unresolved, as does one the reader cannot take
// whole: a field, an accessor, a decorated method.

// methodCall is a call of a lead's name through a receiver on the anchor
// lines: at is the name's token, receiver the receiver's (this, self or a
// class's name), private reports this.#name.
type methodCall struct {
	at, receiver int
	private      bool
}

// methodCalls lists the calls of symbol through a receiver name on the
// anchor lines: receiver "." name "(" (in JavaScript "." "#" name for a
// private name, in TypeScript type arguments before "(" too). A receiver
// that is itself a member (a.b.m()) or an optional chain is no such call.
func methodCalls(tokens []callToken, anchor record.Excerpt, symbol string, python, typeScript bool) []methodCall {
	var out []methodCall
	for i, t := range tokens {
		if !t.name || t.quoted || t.text != symbol || t.line < anchor.Start || anchor.End < t.line {
			continue
		}
		open := i + 1
		if typeScript && tokenIs(tokens, open, "<") {
			open = typeArguments(tokens, open)
		}
		if !tokenIs(tokens, open, "(") {
			continue
		}
		dot, private := i-1, false
		if !python && tokenIs(tokens, dot, "#") {
			dot, private = dot-1, true
		}
		if !tokenIs(tokens, dot, ".") || !tokenName(tokens, dot-1) || tokens[dot-1].quoted || tokenIs(tokens, dot-2, ".") || tokenIs(tokens, dot-2, "?") {
			continue
		}
		out = append(out, methodCall{at: i, receiver: dot - 1, private: private})
	}
	return out
}

// scriptMethods resolves the calls of symbol through a receiver on the
// anchor lines (methodCalls): their hits, whether there was such a call,
// and why one bound nothing when that says more than that no definition was
// found (lead_ambiguous before any other reason). rebinds reports a Python
// file whose names may be rebound at run time (pythonLeadRebinds): no call
// through a class's name binds there.
func (r *leadResolver) scriptMethods(scan *leadScan, anchor record.Excerpt, tokens []callToken, symbol string, python, typeScript, rebinds bool, imports []scriptBinding) (hits []leadHit, called bool, reason string, err error) {
	calls := methodCalls(tokens, anchor, symbol, python, typeScript)
	var blocks []pyBlock
	if python && len(calls) > 0 {
		blocks = pythonBlocks(tokens)
	}
	for _, c := range calls {
		var h leadHit
		var found bool
		var why string
		switch {
		case python && tokenIs(tokens, c.receiver, "self"):
			h, found, why, err = r.pythonSelfCall(anchor.Path, tokens, blocks, c, symbol)
		case python && !rebinds:
			h, found, why, err = r.classCall(scan, anchor.Path, tokens, blocks, c, symbol, true, false, imports)
		case python:
		case tokenIs(tokens, c.receiver, "this"):
			h, found, why, err = r.thisCall(anchor.Path, tokens, c, symbol, typeScript)
		case !c.private:
			h, found, why, err = r.classCall(scan, anchor.Path, tokens, nil, c, symbol, false, typeScript, imports)
		}
		if err != nil {
			return nil, true, "", err
		}
		if found && !slices.ContainsFunc(hits, func(o leadHit) bool { return o.declaration() == h.declaration() }) {
			hits = append(hits, h)
		}
		if why == record.LeadAmbiguous || reason == "" {
			reason = why
		}
	}
	return hits, len(calls) > 0, reason, nil
}

// thisCall binds a JavaScript or TypeScript call through this: to the class
// body's private method (#name) or TypeScript private method when nothing
// in the file writes it, else to its ordinary method in a closed world.
func (r *leadResolver) thisCall(p string, tokens []callToken, c methodCall, symbol string, typeScript bool) (leadHit, bool, string, error) {
	body, ok := jsThisClass(tokens, c.receiver)
	if !ok {
		return leadHit{}, false, "", nil
	}
	m, why := jsClassMethod(tokens, body, symbol, c.private, false, typeScript)
	if m.name < 0 {
		return leadHit{}, false, why, nil
	}
	declarations := everySource
	switch {
	case c.private:
		// No code outside the class body reaches a private name.
		return declarationHit(p, jsMethodDeclaration(tokens, m)), true, "", nil
	case typeScript && m.tsPrivate:
		// TypeScript rejects another declaration of the name in a class it
		// checks (a JavaScript source it does not), but code may write it.
		declarations = func(q string) bool { return !typeScriptPath(q) }
	}
	why, err := r.closedWorld().methodAnswer("javascript", p, symbol, body, declarations)
	if err != nil || why != "" {
		return leadHit{}, false, why, err
	}
	return declarationHit(p, jsMethodDeclaration(tokens, m)), true, "", nil
}

// everySource counts the declarations of every source (methodAnswer).
func everySource(string) bool { return true }

// pythonSelfCall binds a Python call through self: to the class's
// name-mangled method (__name) when nothing in the file writes it, else to
// its ordinary method in a closed world.
func (r *leadResolver) pythonSelfCall(p string, tokens []callToken, blocks []pyBlock, c methodCall, symbol string) (leadHit, bool, string, error) {
	cls := pySelfClass(tokens, blocks, c.receiver)
	if cls < 0 {
		return leadHit{}, false, "", nil
	}
	def, why := pyClassMethod(tokens, blocks, cls, symbol, false)
	if def < 0 {
		return leadHit{}, false, why, nil
	}
	name, owner := symbol, blocks[cls].name
	if class := strings.TrimLeft(tokens[owner].text, "_"); class != "" && strings.HasPrefix(symbol, "__") && !strings.HasSuffix(symbol, "__") {
		// Name mangling makes it the class's own (_Class__name): the class's
		// code reaches it, and code anywhere spelling the mangled name, and
		// so does another class of the same name past leading underscores
		// declaring __name (a subclass class Client(base.Client)).
		if _, writes := pyMemberSites(tokens, blocks, symbol); writes {
			return leadHit{}, false, record.LeadAmbiguous, nil
		}
		if why, err := r.closedWorld().mangledAnswer(p, symbol, class, owner); err != nil || why != "" {
			return leadHit{}, false, why, err
		}
		name, owner = "_"+class+symbol, -1
	}
	why, err := r.closedWorld().methodAnswer("python", p, name, owner, everySource)
	if err != nil || why != "" {
		return leadHit{}, false, why, err
	}
	d, ok := pythonFunctionDeclaration(tokens, blocks, blocks[def].name)
	if !ok {
		return leadHit{}, false, "", nil
	}
	return declarationHit(p, d), true, "", nil
}

// classCall binds a call through a class's name (Class.m) to the class's
// static method (JavaScript static, Python staticmethod or classmethod):
// the class declared at module level in the anchor's file or in the module
// an import of the name binds (its declaration there), when neither file
// writes a member of the name or may patch classes.
func (r *leadResolver) classCall(scan *leadScan, p string, tokens []callToken, blocks []pyBlock, c methodCall, symbol string, python, typeScript bool, imports []scriptBinding) (leadHit, bool, string, error) {
	name := tokens[c.receiver].text
	if name == "super" || name == "cls" || name == "this" {
		return leadHit{}, false, "", nil
	}
	s := scriptScopesOf(tokens, name, python, typeScript, imports)
	bindings, assigned := s.moduleBindings()
	if s.shadowed(c.receiver) || assigned || len(bindings) != 1 {
		return leadHit{}, false, "", nil
	}
	file, ftokens, fblocks, at := p, tokens, blocks, bindings[0].at
	if bindings[0].decl == "import" {
		k := slices.IndexFunc(imports, func(x scriptBinding) bool { return x.token == at })
		if k < 0 || imports[k].typeOnly || imports[k].imported == "" || imports[k].imported == "*" {
			return leadHit{}, false, "", nil
		}
		if python {
			file = leadPythonModule(r.catalog.files, p, imports[k].module)
		} else {
			file = leadScriptModule(r.catalog.files, p, imports[k].module)
		}
		if file == "" {
			return leadHit{}, false, "", nil
		}
		text, ok, err := scan.index.text(file)
		if err != nil || !ok {
			return leadHit{}, false, scan.refused[file], err
		}
		if ftokens = leadTokens(file, text); ftokens == nil || python && pythonLeadRebinds(ftokens) {
			return leadHit{}, false, "", nil
		}
		if python {
			fblocks = pythonBlocks(ftokens)
		}
		if at = scriptClassDeclaration(ftokens, imports[k].imported, python, typeScriptPath(file)); at < 0 {
			return leadHit{}, false, "", nil
		}
	} else if !scriptModuleClass(tokens, at, python) {
		return leadHit{}, false, "", nil
	}
	// Neither file may copy or define members on anything but a fresh
	// object or write a computed member of this (the class in a static
	// member), and no source of the language may write a member of the name
	// or patch a class.
	lang := "python"
	if !python {
		lang = "javascript"
		if jsAssigns(tokens) || jsAssigns(ftokens) {
			return leadHit{}, false, record.LeadAmbiguous, nil
		}
	}
	if why, err := r.closedWorld().methodAnswer(lang, p, symbol, -1, nil); err != nil || why != "" {
		return leadHit{}, false, why, err
	}
	if python {
		cls := slices.IndexFunc(fblocks, func(b pyBlock) bool { return b.kind == "class" && b.name == at })
		if cls < 0 {
			return leadHit{}, false, "", nil
		}
		def, why := pyClassMethod(ftokens, fblocks, cls, symbol, true)
		if def < 0 {
			return leadHit{}, false, why, nil
		}
		d, ok := pythonFunctionDeclaration(ftokens, fblocks, fblocks[def].name)
		if !ok {
			return leadHit{}, false, "", nil
		}
		return declarationHit(file, d), true, "", nil
	}
	body := jsClassBodyOf(ftokens, at)
	if body < 0 {
		return leadHit{}, false, "", nil
	}
	m, why := jsClassMethod(ftokens, body, symbol, false, true, typeScriptPath(file))
	if m.name < 0 {
		return leadHit{}, false, why, nil
	}
	return declarationHit(file, jsMethodDeclaration(ftokens, m)), true, "", nil
}

// scriptModuleClass reports a module-level class declaration whose name is
// token at.
func scriptModuleClass(tokens []callToken, at int, python bool) bool {
	if !tokenIs(tokens, at-1, "class") {
		return false
	}
	if python {
		return tokens[at-1].column == 0
	}
	return tokens[at].depth == 0
}

// scriptClassDeclaration is the name token of the module-level class a
// module exports as name (an exported class declaration, a declaration an
// export clause names, export default class for "default"; in Python its one
// module-level class of the name), -1 when it exports none or binds the
// name more than once.
func scriptClassDeclaration(tokens []callToken, name string, python, typeScript bool) int {
	local, exported := name, python
	if !python {
		if name == "default" {
			for i := range tokens {
				if tokens[i].depth == 0 && tokenIs(tokens, i, "export") && tokenIs(tokens, i+1, "default") && tokenIs(tokens, i+2, "class") && tokenName(tokens, i+3) {
					local, exported = tokens[i+3].text, true
					break
				}
			}
		} else if l, ok := exportClause(tokens, name); ok {
			local, exported = l, true
		}
	}
	var imports []scriptBinding
	if python {
		imports = pythonImports(tokens)
	} else {
		imports = javascriptImports(tokens)
	}
	s := scriptScopesOf(tokens, local, python, typeScript, imports)
	bindings, assigned := s.moduleBindings()
	if assigned || len(bindings) != 1 || !scriptModuleClass(tokens, bindings[0].at, python) {
		return -1
	}
	at := bindings[0].at
	if !exported {
		k := at - 2
		for tokenIs(tokens, k, "abstract") || tokenIs(tokens, k, "declare") {
			k--
		}
		if !tokenIs(tokens, k, "export") {
			return -1
		}
	}
	return at
}

// jsClassBodyOf is the "{" of the body of the class whose name is token at,
// -1 when the reader does not find it.
func jsClassBodyOf(tokens []callToken, at int) int {
	for k := at + 1; k < len(tokens) && tokens[k].depth >= tokens[at].depth; k++ {
		switch {
		case tokenIs(tokens, k, "{") && tokens[k].depth == tokens[at].depth:
			if classBody(tokens, k) {
				return k
			}
			return -1
		case tokenIs(tokens, k, ";"):
			return -1
		case tokens[k].close > k:
			k = tokens[k].close
		}
	}
	return -1
}

// jsThisClass is the class body whose instance this (token at) is: the
// innermost function holding it, past arrow functions, must be a method,
// an accessor or the constructor of that class body, and not static. A
// function declaration or expression, an object's method, a static member,
// code directly in a class body (a field's initializer, a computed key, a
// static block) and code outside any function give this another value.
func jsThisClass(tokens []callToken, at int) (int, bool) {
	for b := tokens[at].parent; b >= 0; b = tokens[b].parent {
		if !tokenIs(tokens, b, "{") {
			continue
		}
		if classLike(tokens, b) {
			return -1, false
		}
		if !functionBrace(tokens, b) {
			continue
		}
		if tokenIs(tokens, b-1, ">") && tokenIs(tokens, b-2, "=") {
			continue // an arrow function: this is the one around it
		}
		open := jsParamsOf(tokens, b)
		if open < 0 {
			return -1, false
		}
		name := open - 1
		if tokenIs(tokens, name, ">") {
			name = genericsStart(tokens, name) - 1
		}
		owner := -1
		if name >= 0 {
			owner = tokens[name].parent
		}
		if !tokenName(tokens, name) || tokens[name].quoted || tokenIs(tokens, name, "function") || tokenIs(tokens, name-1, "function") ||
			tokenIs(tokens, name-1, "*") && tokenIs(tokens, name-2, "function") || owner < 0 || !tokenIs(tokens, owner, "{") || !classBody(tokens, owner) ||
			!methodName(tokens, name) || jsHead(tokens, name, owner).static {
			return -1, false
		}
		return owner, true
	}
	return -1, false
}

// jsParamsOf is the "(" of the parameter list whose function body opens at
// brace b, directly after its ")" or past a return annotation; -1 when none.
func jsParamsOf(tokens []callToken, b int) int {
	for k := b - 1; k >= 0 && b-k < 200; k-- {
		closer := tokenIs(tokens, k, ")") || tokenIs(tokens, k, "]") || tokenIs(tokens, k, "}")
		if closer && tokens[tokens[k].parent].depth != tokens[b].depth || !closer && tokens[k].depth != tokens[b].depth {
			return -1
		}
		switch {
		case tokenIs(tokens, k, ")"):
			open := tokens[k].parent
			if paramList(tokens, open) && !tokenIs(tokens, open-1, "catch") && functionBody(tokens, k) == b {
				return open
			}
			k = open
		case closer:
			k = tokens[k].parent
		case tokenIs(tokens, k, ";") || tokenIs(tokens, k, "{") || tokenIs(tokens, k, "=") && !tokenIs(tokens, k+1, ">"):
			return -1
		}
	}
	return -1
}

// classLike reports a "{" that may open a class body: a class keyword
// before it, past what a class's name, type parameters and extends or
// implements clauses may hold (names, strings, operators, groups, an object
// type in TypeScript: extends Job<{ id: number }>, T extends { id: number }).
// It errs towards a class.
func classLike(tokens []callToken, open int) bool {
	depth := tokens[open].depth
	for k := open - 1; k >= 0 && open-k < 400; k-- {
		t := tokens[k]
		switch {
		case !t.quoted && t.parent >= 0 && (t.text == ")" || t.text == "]" || t.text == "}" && jsObjectType(tokens, t.parent)):
			k = t.parent
		case t.depth != depth, tokenIs(tokens, k, ";"), tokenIs(tokens, k, "{"), tokenIs(tokens, k, "}"):
			return false
		case tokenIs(tokens, k, "class"):
			return true
		}
	}
	return false
}

// jsObjectType reports a "{" at open that may open a TypeScript object type
// in a class's head: after "<", ",", "|", "&", "=" or extends. A block or a
// class body stands after none of them.
func jsObjectType(tokens []callToken, open int) bool {
	return slices.ContainsFunc([]string{"<", ",", "|", "&", "=", "extends"}, func(w string) bool { return tokenIs(tokens, open-1, w) })
}

// jsMemberHead is what stands before a class member's name: its first
// token (a decorator or modifier, else the name), and whether it is static,
// an accessor (get, set), TypeScript private, ambient (abstract or declare
// followed on its line: TypeScript reads either on a line of its own as a
// member's name) or decorated.
type jsMemberHead struct {
	first                                           int
	static, accessor, tsPrivate, ambient, decorated bool
}

// jsHead reads the head of the member of the class body opening at body
// whose name is token k (after "#" for a private name).
func jsHead(tokens []callToken, k, body int) jsMemberHead {
	h := jsMemberHead{first: k}
	i := k - 1
	if tokenIs(tokens, i, "#") {
		h.first, i = i, i-1
	}
	for ; i > body && tokens[i].parent == body && !tokens[i].quoted && slices.Contains(classModifiers, tokens[i].text); i-- {
		switch tokens[i].text {
		case "static":
			h.static = true
		case "get", "set":
			h.accessor = h.accessor || i == h.first-1
		case "private":
			h.tsPrivate = true
		case "abstract", "declare":
			h.ambient = h.ambient || tokens[i+1].line == tokens[i].endLine
		}
		h.first = i
	}
	for i > body {
		e := i
		if tokenIs(tokens, e, ")") && tokens[e].parent > body {
			e = tokens[e].parent - 1
		}
		n := e
		for n > body && tokens[n].parent == body && (tokenName(tokens, n) || tokenIs(tokens, n, ".")) {
			n--
		}
		if n == e || !tokenIs(tokens, n, "@") || tokens[n].parent != body {
			break
		}
		h.decorated, h.first, i = true, n, n-1
	}
	return h
}

// jsMethod is a class body's method: its name token (-1 for none), its
// first token, its body's "{" and whether it is TypeScript private.
type jsMethod struct {
	name, first, body int
	tsPrivate         bool
}

// jsClassMethod is the one method named name (#name when private) the class
// body opening at body declares on the instance side, or with static on
// the static side: at a member's place, with a body, not an accessor and
// not decorated. TypeScript signatures (overloads, abstract or ambient
// members) declare nothing at run time. Its name is -1 when the class body
// declares no such method (an inherited one stays unresolved) or declares
// the name otherwise (a field, an accessor, a decorated method, a string or
// computed key, a TypeScript constructor parameter property): the reason
// is lead_ambiguous for such a declaration beside a method.
func jsClassMethod(tokens []callToken, body int, name string, private, static, typeScript bool) (jsMethod, string) {
	none := jsMethod{name: -1}
	var methods []jsMethod
	other := false
	for k := body + 1; k < tokens[body].close; k++ {
		t := tokens[k]
		if t.parent != body {
			continue
		}
		switch {
		case t.quoted && t.text == name && !private && memberPosition(tokens, k, body):
			other = true
		case tokenIs(tokens, k, "[") && memberPosition(tokens, k, body) && !jsOtherKey(tokens, k, name):
			other = true
		case t.name && !t.quoted && t.text == name && !tokenIs(tokens, k-1, ".") && tokenIs(tokens, k-1, "#") == private:
			h := jsHead(tokens, k, body)
			if h.static != static || !memberPosition(tokens, h.first, body) && h.first != body+1 {
				continue
			}
			open := skipGenerics(tokens, k+1)
			var b int = -1
			if methodName(tokens, k) && tokenIs(tokens, open, "(") {
				b = functionBody(tokens, tokens[open].close)
			}
			switch {
			case !methodName(tokens, k), h.accessor, h.decorated:
				other = true
			case b < 0:
				// A signature: nothing at run time in TypeScript.
				other = other || !typeScript
			default:
				methods = append(methods, jsMethod{name: k, first: h.first, body: b, tsPrivate: h.tsPrivate})
			}
		}
	}
	if !static && !private && jsParameterPropertyIn(tokens, body, name) {
		other = true
	}
	switch {
	case len(methods) > 1, len(methods) == 1 && other:
		return none, record.LeadAmbiguous
	case len(methods) == 0, other:
		return none, ""
	}
	return methods[0], ""
}

// jsOtherKey reports a computed key "[...]" opening at open that names
// another string than name (jsKey), or a Symbol property.
func jsOtherKey(tokens []callToken, open int, name string) bool {
	close := tokens[open].close
	if v, ok := jsKey(tokens, open); ok {
		return v != name
	}
	switch {
	case close == open+4 && tokenIs(tokens, open+1, "Symbol") && tokenIs(tokens, open+2, ".") && tokenName(tokens, open+3):
		return true
	}
	return false
}

// parameterModifiers make a TypeScript constructor parameter a property of
// each instance.
var parameterModifiers = []string{"public", "private", "protected", "readonly", "override"}

// jsParameterProperty is the class body whose instances a TypeScript
// constructor parameter property named by token i belongs to
// (constructor(private name: T)); -1 when token i names none.
func jsParameterProperty(tokens []callToken, i int) int {
	p := tokens[i].parent
	if p < 1 || !tokenIs(tokens, p, "(") || !tokenIs(tokens, p-1, "constructor") || !slices.Contains(parameterModifiers, tokens[i-1].text) || tokens[i-1].quoted {
		return -1
	}
	return tokens[p-1].parent
}

// jsParameterPropertyIn reports a constructor parameter property named name
// of the class body opening at body.
func jsParameterPropertyIn(tokens []callToken, body int, name string) bool {
	for k := body + 1; k < tokens[body].close; k++ {
		if tokens[k].name && !tokens[k].quoted && tokens[k].text == name && jsParameterProperty(tokens, k) == body {
			return true
		}
	}
	return false
}

// jsMethodDeclaration is the declaration of a class body's method m: from
// its first modifier to its body's "}", bounded to its first return.
func jsMethodDeclaration(tokens []callToken, m jsMethod) scriptDeclaration {
	d := scriptDeclaration{start: tokens[m.first].line, end: tokens[tokens[m.body].close].endLine}
	d.boundStart, d.bound = d.start, scriptFirstReturn(tokens, m.body, d.start, false)
	return d
}

// jsMemberSites lists what in a JavaScript or TypeScript source may give a
// class's instances a member of name, by the bracket each stands in: a name
// token of the name directly in a class body (a member's name, static or
// not, or a word of an initializer), a string of the name (leadString: a
// string, a template without substitutions, in parentheses or not) or a
// computed key that may be the name at a member's place, and a TypeScript constructor
// parameter property of the name. writes reports an assignment or update
// of a member of the name (.m =, .m += , ++x.m, x["m"] =, a target of a
// destructuring assignment or a for head, delete x.m) or a key of the name
// in what a call of Object or Reflect copies or defines. It errs towards a site: the
// check refuses on one. A write of a computed member of this, or a merge
// into it, outside a class body's code (jsClassThis) writes too: a call may
// give this a prototype there (install.call(Job.prototype)), and any member,
// the name's too. TypeScript's ambient declarations (jsAmbient) and
// members that declare nothing at run time (jsAmbientMember) are none.
func jsMemberSites(tokens []callToken, name string) (owners []int, writes bool) {
	ambient, chains := jsAmbient(tokens), newJsChains()
	classes := map[int]bool{}
	inClass := func(b int) bool {
		if b < 0 || !tokenIs(tokens, b, "{") {
			return false
		}
		v, ok := classes[b]
		if !ok {
			v = classLike(tokens, b)
			classes[b] = v
		}
		return v
	}
	for i, t := range tokens {
		if ambient != nil && ambient[i] {
			continue
		}
		p := t.parent
		switch {
		case t.name && !t.quoted && t.text == name:
			switch {
			case tokenIs(tokens, i-1, "."):
				writes = writes || jsWritten(tokens, i, chains)
			case tokenIs(tokens, i-1, "#"):
				// A private name: no other class's member.
			case inClass(p):
				if !jsAmbientMember(tokens, i, p) {
					owners = append(owners, p)
				}
			case jsParameterProperty(tokens, i) >= 0:
				owners = append(owners, jsParameterProperty(tokens, i))
			default:
				writes = writes || jsReflected(tokens, i)
			}
		case t.stringLiteral && jsStringOf(tokens, i, name):
			// A string of the name ('m', `m`, ('m')); from-1 is the "[" of a
			// computed member or key holding just it.
			_, from, to, _, _ := leadString(tokens, i, false)
			key := tokenIs(tokens, from-1, "[") && tokens[from-1].close == to+1
			switch {
			case key && jsWritten(tokens, to+1, chains):
				writes = true
			case inClass(p) && memberPosition(tokens, i, p):
				if !jsAmbientMember(tokens, i, p) {
					owners = append(owners, p)
				}
			case key && inClass(tokens[from-1].parent) && memberPosition(tokens, from-1, tokens[from-1].parent):
				if !jsAmbientMember(tokens, from-1, tokens[from-1].parent) {
					owners = append(owners, tokens[from-1].parent)
				}
			default:
				writes = writes || jsReflected(tokens, i)
			}
		case tokenIs(tokens, i, "[") && inClass(p) && memberPosition(tokens, i, p) && !jsOtherKey(tokens, i, name) && !jsAmbientMember(tokens, i, p):
			owners = append(owners, p)
		case t.name && !t.quoted && t.text == "this" && jsThisWritten(tokens, i, chains):
			writes = writes || !jsClassThis(tokens, i)
		}
	}
	return owners, writes
}

// jsAmbientMember reports a member of the class body opening at body whose
// key is token k (a name, a string, a computed key's "[") that declares
// nothing at run time: an abstract or declare modifier (jsHead) on a field
// or on a method without a body. TypeScript emits neither such a field (an
// initializer there is an error) nor a method without a body; a method's
// body it emits even after abstract (an error too).
func jsAmbientMember(tokens []callToken, k, body int) bool {
	h := jsHead(tokens, k, body)
	if !h.ambient {
		return false
	}
	next := k + 1
	if tokenIs(tokens, k, "[") {
		next = tokens[k].close + 1
	}
	if tokenIs(tokens, next, "?") || tokenIs(tokens, next, "!") {
		next++
	}
	if open := skipGenerics(tokens, next); tokenIs(tokens, open, "(") {
		return functionBody(tokens, tokens[open].close) < 0
	}
	return true
}

// maxAmbientHead bounds the tokens jsAmbientBody reads from a declared
// class's name to its body, a bracket group counting as one.
const maxAmbientHead = 200

// jsAmbient marks the tokens of TypeScript's ambient declarations, which
// emit no code: a declare class (abstract or not), module, namespace or
// global, from declare to its body's "}" (export declare too). nil when the
// source has none.
func jsAmbient(tokens []callToken) []bool {
	var mask []bool
	for i := range tokens {
		if mask != nil && mask[i] {
			continue
		}
		body := jsAmbientBody(tokens, i)
		if body < 0 {
			continue
		}
		if mask == nil {
			mask = make([]bool, len(tokens))
		}
		for k := i; k <= tokens[body].close; k++ {
			mask[k] = true
		}
	}
	return mask
}

// jsAmbientBody is the "{" of the body of an ambient declaration whose
// declare is token i, -1 when none begins there. declare must be followed
// on its line (TypeScript reads it on a line of its own as a name) and not
// stand in a class body: global, then "{"; module or namespace, a string or
// a dotted name, then "{" (declare module "m" without one declares no
// body); class or abstract class, its name, then the first "{" at its level
// before a ";", within maxAmbientHead tokens. A "{" of a type in a class's
// head taken for the body marks less: the check errs towards a site.
func jsAmbientBody(tokens []callToken, i int) int {
	if !tokenIs(tokens, i, "declare") || !tokens[i].name || i+1 >= len(tokens) || tokens[i+1].line != tokens[i].endLine ||
		tokenIs(tokens, i-1, ".") || tokens[i].parent >= 0 && classLike(tokens, tokens[i].parent) {
		return -1
	}
	k := i + 1
	switch {
	case tokenIs(tokens, k, "global"):
		k++
	case tokenIs(tokens, k, "module"), tokenIs(tokens, k, "namespace"):
		k++
		if k < len(tokens) && tokens[k].quoted {
			k++
			break
		}
		for tokenName(tokens, k) && !tokens[k].quoted && tokenIs(tokens, k+1, ".") {
			k += 2
		}
		if !tokenName(tokens, k) || tokens[k].quoted {
			return -1
		}
		k++
	case tokenIs(tokens, k, "class"), tokenIs(tokens, k, "abstract") && tokenIs(tokens, k+1, "class") && tokens[k+1].line == tokens[k].endLine:
		if tokenIs(tokens, k, "abstract") {
			k++
		}
		k++
		if !tokenName(tokens, k) || tokens[k].quoted {
			return -1
		}
		depth := tokens[i].depth
		for steps := 0; k < len(tokens) && steps < maxAmbientHead; k, steps = k+1, steps+1 {
			switch {
			case tokens[k].depth < depth, tokenIs(tokens, k, ";"):
				return -1
			case tokenIs(tokens, k, "{"):
				return k
			case tokens[k].close > k:
				k = tokens[k].close
			}
		}
		return -1
	default:
		return -1
	}
	if tokenIs(tokens, k, "{") {
		return k
	}
	return -1
}

// jsWritten reports a member expression ending at token k (a name after
// "." or the "]" of a key) that is assigned or updated, a target of a
// destructuring assignment or a for head, or deleted (chains holds the
// chain starts of the source read so far).
func jsWritten(tokens []callToken, k int, chains *jsChains) bool {
	return assignsAfter(tokens, k) || increments(tokens, k) || jsTarget(tokens, k) || jsDeleted(tokens, k, chains)
}

// jsChains memoizes the start of each member chain of one source a reader
// walked (jsChains.start): a chain of many members of a name is walked once.
// steps counts the tokens walked.
type jsChains struct {
	starts map[int]int
	steps  int
}

func newJsChains() *jsChains {
	return &jsChains{starts: map[int]int{}}
}

// start is the first token of the chain of names, this, calls and keys
// joined by "." that ends at token k (a name after "." or a closer), -1 when
// a closer opens nowhere.
func (c *jsChains) start(tokens []callToken, k int) int {
	var path []int
	at := k
	for {
		if s, ok := c.starts[at]; ok {
			at = s
			break
		}
		c.steps++
		path = append(path, at)
		if tokenIs(tokens, at, "]") || tokenIs(tokens, at, ")") {
			open := tokens[at].parent
			if open < 0 {
				at = -1
				break
			}
			at = open
			if tokenIs(tokens, open-1, "]") || tokenIs(tokens, open-1, ")") || tokenName(tokens, open-1) && !tokenIs(tokens, open-1, "delete") {
				// A call's callee or a key's object.
				at = open - 1
				continue
			}
			break
		}
		if !tokenIs(tokens, at-1, ".") {
			break
		}
		at -= 2
	}
	for _, p := range path {
		c.starts[p] = at
	}
	return at
}

// jsTarget reports a member expression ending at token k that is the target
// of a destructuring assignment or a for head.
func jsTarget(tokens []callToken, k int) bool {
	p := tokens[k].parent
	if p < 0 {
		return false
	}
	if tokenIs(tokens, p, "(") && tokenIs(tokens, p-1, "for") && (tokenIs(tokens, k+1, "of") || tokenIs(tokens, k+1, "in")) {
		return true
	}
	if !tokenIs(tokens, p, "[") && !tokenIs(tokens, p, "{") || !tokenIs(tokens, k+1, ",") && k+1 != tokens[p].close && !(tokenIs(tokens, k+1, "=") && !tokenIs(tokens, k+2, "=")) {
		return false
	}
	owner, ok := patternOwner(tokens, p)
	return ok && owner == ""
}

// jsDeleted reports a member expression ending at token k (a name after
// "." or the "]" of a key) that delete removes: delete stands before the
// chain of names, this, calls and keys joined by "." that ends there.
func jsDeleted(tokens []callToken, k int, chains *jsChains) bool {
	at := chains.start(tokens, k)
	return at >= 0 && tokenIs(tokens, at-1, "delete")
}

// jsReflected reports a token inside the arguments of a call of Object's or
// Reflect's assign, create, defineProperty, defineProperties, set or
// setPrototypeOf: a key of the name there may become a member.
func jsReflected(tokens []callToken, i int) bool {
	for p := tokens[i].parent; p >= 0; p = tokens[p].parent {
		if tokenIs(tokens, p, "(") && tokenIs(tokens, p-2, ".") && (tokenIs(tokens, p-3, "Object") || tokenIs(tokens, p-3, "Reflect")) &&
			slices.Contains([]string{"assign", "create", "defineProperty", "defineProperties", "set", "setPrototypeOf"}, tokens[p-1].text) {
			return true
		}
	}
	return false
}

// jsPatchWords are the words of a JavaScript or TypeScript source that may
// patch a class (jsPatches): a source holding none does not.
var jsPatchWords = []string{"prototype", "__proto__", "setPrototypeOf", "getPrototypeOf"}

// jsPatches reports a JavaScript or TypeScript source that may patch a
// class so that no member of a name shows what runs: an assignment to a
// prototype (X.prototype = ...); a write of a computed member of one whose
// key is no string (X.prototype[k] = ..., delete X.prototype[k]);
// Object.assign, Object.defineProperty or defineProperties,
// Reflect.defineProperty or Reflect.set on a prototype (X.prototype,
// this.constructor.prototype); setPrototypeOf; __proto__; a prototype or
// getPrototypeOf(...) whose value goes on (jsEscapes: an argument, as of
// extend(Job.prototype, ...) or install.call(Job.prototype), a variable's
// value), or a computed member of getPrototypeOf(...) written. An instance's own
// members of computed names (this[k] = ..., Object.assign(this, ...) in a
// class's method) may shadow a method too; the resolver follows the
// declaration there, as an editor does. TypeScript's ambient declarations (jsAmbient) patch nothing.
func jsPatches(tokens []callToken) bool {
	ambient, chains := jsAmbient(tokens), newJsChains()
	for i, t := range tokens {
		switch {
		case ambient != nil && ambient[i]:
		case t.text == "__proto__":
			return true
		case t.stringLiteral && jsStringOf(tokens, i, "prototype"):
			// A prototype read by a string key (X['prototype']).
			_, from, to, _, _ := leadString(tokens, i, false)
			if tokenIs(tokens, from-1, "[") && tokens[from-1].close == to+1 && jsMemberOf(tokens, from-1) && jsPrototypeGoesOn(tokens, to+1, chains) {
				return true
			}
		case t.quoted || !t.name:
			continue
		case t.text == "setPrototypeOf":
			return true
		case t.text == "prototype" && tokenIs(tokens, i-1, "."):
			if jsPrototypeGoesOn(tokens, i, chains) {
				return true
			}
		case t.text == "prototype" && jsDestructured(tokens, i):
			// const { prototype } = Job: the prototype in a variable.
			return true
		case t.text == "getPrototypeOf" && tokenIs(tokens, i+1, "("):
			end := tokens[i+1].close
			if tokenIs(tokens, end+1, "[") && !jsStringKey(tokens, end+1) && jsWritten(tokens, tokens[end+1].close, chains) || jsEscapes(tokens, end) {
				return true
			}
		case tokenIs(tokens, i+1, "(") && tokenIs(tokens, i-1, ".") && jsPrototypeArgument(tokens, i+1) &&
			(t.text == "assign" && tokenIs(tokens, i-2, "Object") || t.text == "defineProperty" || t.text == "defineProperties" || t.text == "set" && tokenIs(tokens, i-2, "Reflect")):
			return true
		}
	}
	return false
}

// jsPrototypeGoesOn reports a prototype ending at token end (X.prototype,
// X['prototype']) assigned, a computed member of it whose key is no string
// written, or its value going on (jsEscapes).
func jsPrototypeGoesOn(tokens []callToken, end int, chains *jsChains) bool {
	return assignsAfter(tokens, end) || tokenIs(tokens, end+1, "[") && !jsStringKey(tokens, end+1) && jsWritten(tokens, tokens[end+1].close, chains) || jsEscapes(tokens, end)
}

// jsMemberOf reports a "[" at open that reads a member of the expression
// before it (a name, a call's or a key's result), not an array literal.
func jsMemberOf(tokens []callToken, open int) bool {
	prev := open - 1
	return tokenIs(tokens, prev, ")") || tokenIs(tokens, prev, "]") || tokenName(tokens, prev) && !tokens[prev].quoted && !slices.Contains(regexKeywords, tokens[prev].text)
}

// jsDestructured reports a name token at that an object pattern binds as a
// property (const { prototype } = X, ({ prototype: p } = X)).
func jsDestructured(tokens []callToken, at int) bool {
	p := tokens[at].parent
	if p < 0 || !tokenIs(tokens, p, "{") || !(tokenIs(tokens, at-1, "{") || tokenIs(tokens, at-1, ",")) {
		return false
	}
	if !tokenIs(tokens, at+1, ",") && !tokenIs(tokens, at+1, ":") && !tokenIs(tokens, at+1, "=") && at+1 != tokens[p].close {
		return false
	}
	after := tokens[p].close + 1
	return tokenIs(tokens, after, "=") && !tokenIs(tokens, after+1, "=") && !tokenIs(tokens, after+1, ">")
}

// jsEscapes reports an expression ending at token end (a prototype, a call
// of getPrototypeOf) whose value goes on: a call's argument, a variable's
// value, a return, a member of a literal, this of a method called on it
// (X.prototype.configure(o), X.prototype[k](o)). Its members read
// (X.prototype.m, X.prototype.m.call(o)), a comparison or typeof keep it.
func jsEscapes(tokens []callToken, end int) bool {
	next := end + 1
	switch {
	case next >= len(tokens):
		return false
	case tokenIs(tokens, next, ".") && tokenName(tokens, next+1) && tokenIs(tokens, next+2, "("),
		tokenIs(tokens, next, "[") && tokenIs(tokens, tokens[next].close+1, "("):
		return true
	case tokenIs(tokens, next, ".") || tokenIs(tokens, next, "[") || tokenIs(tokens, next, "(") || tokenIs(tokens, next, "?"):
		return false
	case tokenIs(tokens, next, "=") || tokenIs(tokens, next, "!") && tokenIs(tokens, next+1, "="):
		// An assignment (a patch already) or a comparison.
		return false
	}
	// The chain's start: names joined by ".", calls and keys.
	start := end
	for {
		switch {
		case tokenIs(tokens, start, ")") || tokenIs(tokens, start, "]"):
			start = tokens[start].parent
			if tokenName(tokens, start-1) && !tokens[start-1].quoted || tokenIs(tokens, start-1, ")") || tokenIs(tokens, start-1, "]") {
				start-- // a call's callee or a key's object
				continue
			}
		case tokenIs(tokens, start-1, ".") && (tokenName(tokens, start-2) || tokenIs(tokens, start-2, ")") || tokenIs(tokens, start-2, "]")):
			start -= 2
			continue
		}
		break
	}
	prev := start - 1
	switch {
	case tokenIs(tokens, prev, "=") && (tokenIs(tokens, prev-1, "=") || tokenIs(tokens, prev-1, "!")):
		return false
	case slices.ContainsFunc([]string{"typeof", "instanceof", "keyof", "void", "delete"}, func(w string) bool { return tokenIs(tokens, prev, w) }):
		return false
	}
	return true
}

// jsMergedInto reports tokens from to to that are the whole first argument
// of Object.assign, defineProperty or defineProperties, or of Reflect's set
// or defineProperty, but for a TypeScript cast after them (this as any).
func jsMergedInto(tokens []callToken, from, to int) bool {
	open := tokens[from].parent
	if open < 3 || open+1 != from || !tokenIs(tokens, open, "(") || !tokenIs(tokens, open-2, ".") ||
		jsFirstArgumentEnd(tokens, open) != to+1 && !tokenIs(tokens, to+1, "as") && !tokenIs(tokens, to+1, "satisfies") {
		return false
	}
	switch tokens[open-3].text {
	case "Object":
		return tokenIs(tokens, open-1, "assign") || tokenIs(tokens, open-1, "defineProperty") || tokenIs(tokens, open-1, "defineProperties")
	case "Reflect":
		return tokenIs(tokens, open-1, "set") || tokenIs(tokens, open-1, "defineProperty")
	}
	return false
}

// jsThisExpression is the first and last token of the expression around
// this (token at) that is this seen through TypeScript's non-null
// assertions, casts and parentheses: this!, (this), (this as T),
// (this satisfies T), (<T>this), nested.
func jsThisExpression(tokens []callToken, at int) (from, to int) {
	from, to = at, at
	for {
		for tokenIs(tokens, to+1, "!") && !tokenIs(tokens, to+2, "=") {
			to++
		}
		open := tokens[from].parent
		if open < 0 || !tokenIs(tokens, open, "(") || tokens[open].close <= to {
			return from, to
		}
		// A call's parentheses hold an argument, not this.
		if prev := open - 1; tokenIs(tokens, prev, ")") || tokenIs(tokens, prev, "]") ||
			tokenName(tokens, prev) && !tokens[prev].quoted && !slices.Contains(regexKeywords, tokens[prev].text) {
			return from, to
		}
		switch first := open + 1; {
		case first == from:
		case tokenIs(tokens, first, "<") && typeArguments(tokens, first) == from:
		default:
			return from, to
		}
		if close := tokens[open].close; to+1 != close && !tokenIs(tokens, to+1, "as") && !tokenIs(tokens, to+1, "satisfies") {
			return from, to
		}
		from, to = open, tokens[open].close
	}
}

// jsThisComputed reports a write of a computed member of this (token at),
// seen through casts (jsThisExpression), whose key is no string.
func jsThisComputed(tokens []callToken, at int, chains *jsChains) bool {
	_, to := jsThisExpression(tokens, at)
	return tokenIs(tokens, to+1, "[") && !jsStringKey(tokens, to+1) && jsWritten(tokens, tokens[to+1].close, chains)
}

// jsThisWritten reports a write of a computed member of this (token at)
// whose key is no string, or a merge into this (jsMergedInto), this seen
// through casts (jsThisExpression).
func jsThisWritten(tokens []callToken, at int, chains *jsChains) bool {
	from, to := jsThisExpression(tokens, at)
	return jsThisComputed(tokens, at, chains) || jsMergedInto(tokens, from, to)
}

// jsClassThis reports this (token at) in a class body's code: past arrow
// functions, the innermost function holding it is a method, an accessor or
// the constructor of a class body (a static one too, where this is the
// class), or no function stands between it and a class body (a field's
// initializer, a static block). Elsewhere (a function declaration or
// expression, an object's method, module code) a call may give this a
// prototype or a class (install.call(Job.prototype)).
func jsClassThis(tokens []callToken, at int) bool {
	for b := tokens[at].parent; b >= 0; b = tokens[b].parent {
		switch {
		case !tokenIs(tokens, b, "{"):
			continue
		case classBody(tokens, b):
			return true
		case !functionBrace(tokens, b), tokenIs(tokens, b-1, ">") && tokenIs(tokens, b-2, "="):
			continue
		}
		open := jsParamsOf(tokens, b)
		if open < 0 {
			return false
		}
		name := open - 1
		if tokenIs(tokens, name, ">") {
			name = genericsStart(tokens, name) - 1
		}
		if !tokenName(tokens, name) || tokens[name].quoted || tokenIs(tokens, name, "function") || tokenIs(tokens, name-1, "function") ||
			tokenIs(tokens, name-1, "*") && tokenIs(tokens, name-2, "function") {
			return false
		}
		owner := tokens[name].parent
		return owner >= 0 && tokenIs(tokens, owner, "{") && classBody(tokens, owner) && methodName(tokens, name)
	}
	return false
}

// jsAssigns reports a call of Object's or Reflect's assign,
// defineProperty, defineProperties, set or setPrototypeOf on anything but a
// fresh object (jsFreshArgument), or a write of a computed member of this
// whose key is no string, this seen through TypeScript's casts
// (jsThisExpression): in a static member this is the class, so a class's
// own members may change through either.
func jsAssigns(tokens []callToken) bool {
	chains := newJsChains()
	for i, t := range tokens {
		switch {
		case !t.name || t.quoted:
		case t.text == "this" && jsThisComputed(tokens, i, chains):
			return true
		case tokenIs(tokens, i+1, "(") && tokenIs(tokens, i-1, ".") && (tokenIs(tokens, i-2, "Object") || tokenIs(tokens, i-2, "Reflect")) &&
			slices.Contains([]string{"assign", "defineProperty", "defineProperties", "set", "setPrototypeOf"}, t.text) && !jsFreshArgument(tokens, i+1):
			return true
		}
	}
	return false
}

// jsFreshArgument reports a call opening at open whose whole first argument
// makes a new object: an object or array literal, or new X(...) (X a name
// or a dotted one, with type arguments in TypeScript). Members copied or
// defined there change no class.
func jsFreshArgument(tokens []callToken, open int) bool {
	from, end := open+1, jsFirstArgumentEnd(tokens, open)
	switch {
	case from >= end:
		return false
	case tokenIs(tokens, from, "{"), tokenIs(tokens, from, "["):
		return tokens[from].close == end-1
	case !tokenIs(tokens, from, "new"):
		return false
	}
	k := from + 1
	for tokenName(tokens, k) && !tokens[k].quoted && tokenIs(tokens, k+1, ".") {
		k += 2
	}
	if !tokenName(tokens, k) || tokens[k].quoted {
		return false
	}
	k++
	if tokenIs(tokens, k, "<") {
		if k = typeArguments(tokens, k); k < 0 {
			return false
		}
	}
	return k == end || tokenIs(tokens, k, "(") && tokens[k].close == end-1
}

// jsFirstArgumentEnd is the token after the first argument of the call
// opening at open: its "," or the call's ")".
func jsFirstArgumentEnd(tokens []callToken, open int) int {
	end := open + 1
	for end < tokens[open].close && !(tokenIs(tokens, end, ",") && tokens[end].parent == open) {
		if tokens[end].close > end {
			end = tokens[end].close
		}
		end++
	}
	return end
}

// jsStringKey reports a computed member "[...]" opening at open whose key
// is one string (jsKey).
func jsStringKey(tokens []callToken, open int) bool {
	_, ok := jsKey(tokens, open)
	return ok
}

// jsKey is the value of the key of a computed member "[...]" opening at
// open when the key is one string (leadString: a string, a template without
// substitutions, in parentheses or not).
func jsKey(tokens []callToken, open int) (string, bool) {
	v, from, to, _, ok := leadString(tokens, open+1, false)
	return v, ok && from == open+1 && to == tokens[open].close-1
}

// jsStringOf reports a string at token i whose value is name (leadString).
func jsStringOf(tokens []callToken, i int, name string) bool {
	v, _, _, _, ok := leadString(tokens, i, false)
	return ok && v == name
}

// jsPrototypeArgument reports a call opening at open whose first argument
// ends in a prototype (X.prototype, this.constructor.prototype).
func jsPrototypeArgument(tokens []callToken, open int) bool {
	last := jsFirstArgumentEnd(tokens, open) - 1
	return last > open+1 && tokenIs(tokens, last, "prototype") && tokenIs(tokens, last-1, ".")
}

// pySelfClass is the class block whose instance self (token at) is: the one
// binding of self around it must be the first parameter of a def directly
// in that class's body, the def neither a staticmethod nor a classmethod;
// -1 when self is something else.
func pySelfClass(tokens []callToken, blocks []pyBlock, at int) int {
	return pySelfClassOf(tokens, blocks, scriptScopesOf(tokens, "self", true, false, nil), at)
}

// pySelfClassOf is pySelfClass with s the scopes of self in the file.
func pySelfClassOf(tokens []callToken, blocks []pyBlock, s scriptScopes, at int) int {
	var around []scriptOccurrence
	for _, o := range s.occurrences {
		if o.kind == occBinding && (o.module || o.from <= at && at <= o.to) {
			around = append(around, o)
		}
	}
	if len(around) != 1 || around[0].module {
		return -1
	}
	p := around[0].at
	open := tokens[p].parent
	if open < 2 || !tokenIs(tokens, open, "(") || open+1 != p || !tokenIs(tokens, open-2, "def") {
		return -1
	}
	def := slices.IndexFunc(blocks, func(b pyBlock) bool { return b.kind == "def" && b.name == open-1 })
	if !pyPlainMethod(tokens, blocks, def) {
		return -1
	}
	return innermostBlock(blocks, blocks[def].first, false)
}

// pyClassLevelMethods are the defs Python calls with the class, not an
// instance: __new__ is a static method, the others implicit classmethods.
var pyClassLevelMethods = []string{"__new__", "__init_subclass__", "__class_getitem__"}

// pyPlainMethod reports a def block directly in a class body whose first
// parameter is an instance: not one of pyClassLevelMethods, not a
// staticmethod or classmethod (by its decorator, a name the file binds to
// either, cm = classmethod, or an assignment of the class body,
// configure = classmethod(configure)), and not in a metaclass
// (pyMetaclass), whose instances are classes.
func pyPlainMethod(tokens []callToken, blocks []pyBlock, def int) bool {
	if def < 0 || blocks[def].kind != "def" {
		return false
	}
	cls := innermostBlock(blocks, blocks[def].first, false)
	if cls < 0 || blocks[cls].kind != "class" {
		return false
	}
	name := tokens[blocks[def].name].text
	if slices.Contains(pyClassLevelMethods, name) || pyMetaclass(tokens, blocks, blocks[cls], nil) {
		return false
	}
	for _, d := range pyDecorators(tokens, blocks[def]) {
		if pyMethodWrapper(d) || pyWrapperAlias(tokens, d) {
			return false
		}
	}
	for k := blocks[cls].colon + 1; k <= blocks[cls].last && k < len(tokens); k++ {
		if tokenIs(tokens, k, name) && statementStart(tokens, k) && tokenIs(tokens, k+1, "=") && pyMethodWrapper(tokens[min(k+2, len(tokens)-1)].text) {
			return false
		}
	}
	return true
}

// pyMethodWrapper reports staticmethod or classmethod.
func pyMethodWrapper(name string) bool {
	return name == "staticmethod" || name == "classmethod"
}

// pyWrapperAlias reports a name the file binds to staticmethod or
// classmethod (cm = classmethod).
func pyWrapperAlias(tokens []callToken, name string) bool {
	for k := range tokens {
		if tokenIs(tokens, k, name) && statementStart(tokens, k) && tokenIs(tokens, k+1, "=") && k+2 < len(tokens) && !tokens[k+2].quoted && pyMethodWrapper(tokens[k+2].text) {
			return true
		}
	}
	return false
}

// pyMetaclass reports a class block whose bases hold type, a name ending
// in Meta (abc.ABCMeta, EnumMeta) or a class of the file that is one
// (pyBaseWalk): a metaclass, whose instances are classes. A base the file
// does not declare is one when outside reports its name (nil: never).
func pyMetaclass(tokens []callToken, blocks []pyBlock, b pyBlock, outside func(string) bool) bool {
	meta := false
	pyBaseWalk(tokens, blocks, b, func(name string, declared bool) bool {
		meta = name == "type" || strings.HasSuffix(name, "Meta") || !declared && outside != nil && outside(name)
		return !meta
	})
	return meta
}

// pyBase is a base of a class statement: its name (the last part of a
// dotted name) and whether it is dotted.
type pyBase struct {
	name   string
	dotted bool
}

// pyBases lists the bases of class block b. A keyword's value
// (metaclass=ABCMeta) is no base.
func pyBases(tokens []callToken, b pyBlock) []pyBase {
	open := b.name + 1
	if !tokenIs(tokens, open, "(") {
		return nil
	}
	var out []pyBase
	for k := open + 1; k < tokens[open].close; k++ {
		if tokens[k].parent != open || !tokenName(tokens, k) || tokens[k].quoted || tokenIs(tokens, k+1, ".") || tokenIs(tokens, k+1, "=") {
			continue
		}
		s := k
		for tokenIs(tokens, s-1, ".") && tokenName(tokens, s-2) {
			s -= 2
		}
		if s-1 == open || tokenIs(tokens, s-1, ",") {
			out = append(out, pyBase{name: tokens[k].text, dotted: s < k})
		}
	}
	return out
}

// pyBaseWalk calls visit with each base of class block b and whether the
// file declares it as a class at module level (a single name), then with
// the bases of each class so declared, each class once, until visit
// returns false.
func pyBaseWalk(tokens []callToken, blocks []pyBlock, b pyBlock, visit func(name string, declared bool) bool) {
	seen := map[int]bool{b.name: true}
	for queue := []pyBlock{b}; len(queue) > 0; queue = queue[1:] {
		for _, base := range pyBases(tokens, queue[0]) {
			var declared []pyBlock
			for _, d := range blocks {
				if !base.dotted && d.kind == "class" && tokens[d.name].text == base.name && innermostBlock(blocks, d.first, false) < 0 {
					declared = append(declared, d)
				}
			}
			if !visit(base.name, len(declared) > 0) {
				return
			}
			for _, d := range declared {
				if !seen[d.name] {
					seen[d.name] = true
					queue = append(queue, d)
				}
			}
		}
	}
}

// pyReceivers reads the receivers of one Python source's calls of
// setattr's kind (pyClassReceiver), each name's bindings, each first
// parameter's def and each def's kind read once: a source of many such
// calls through one self is read in time linear in its calls. plainReads
// and scopeReads count the defs and names read.
type pyReceivers struct {
	tokens     []callToken
	blocks     []pyBlock
	bindings   map[string][]scriptOccurrence
	firsts     map[int]int
	plains     map[int]bool
	bases      map[int][]string
	plainReads int
	scopeReads int
}

func newPyReceivers(tokens []callToken, blocks []pyBlock) *pyReceivers {
	return &pyReceivers{tokens: tokens, blocks: blocks, bindings: map[string][]scriptOccurrence{}, firsts: map[int]int{}, plains: map[int]bool{},
		bases: map[int][]string{}}
}

// plain is pyPlainMethod of def block def, read once.
func (r *pyReceivers) plain(def int) bool {
	v, ok := r.plains[def]
	if !ok {
		r.plainReads++
		v = pyPlainMethod(r.tokens, r.blocks, def)
		r.plains[def] = v
	}
	return v
}

// pyClassReceiver reads the expression from token from to before token end
// (a call's argument, an attribute's receiver), parentheses around it
// aside. class is visibly a class: cls; the first parameter of a def in a
// class body Python calls with the class (classParameter); type(...);
// ... .__class__; super() in a def that is no plain method. name is a name
// it cannot tell, a class when the world declares one of the name
// (leadWorld.pythonClass): a single name, or the last part of a dotted
// one (job.Job). bases are the bases outside the file of the class whose
// instance a single name is (instanceBases): a class when the world
// declares one of them a metaclass. Anything else (a local, a parameter,
// self of a plain method, an attribute) it reads as an instance.
func (r *pyReceivers) pyClassReceiver(from, end int) (class bool, name string, bases []string) {
	tokens := r.tokens
	for end-from >= 3 && tokenIs(tokens, from, "(") && tokens[from].close == end-1 {
		from, end = from+1, end-1
	}
	switch {
	case end-from == 1 && tokenName(tokens, from) && !tokens[from].quoted:
		if tokens[from].text == "cls" || r.classParameter(from) {
			return true, "", nil
		}
		return false, tokens[from].text, r.instanceBases(from)
	case end-from >= 2 && tokenIs(tokens, end-1, "__class__") && tokenIs(tokens, end-2, "."):
		return true, "", nil
	case tokenIs(tokens, from+1, "(") && tokens[from+1].close == end-1:
		switch {
		case tokenIs(tokens, from, "type"):
			return true, "", nil
		case tokenIs(tokens, from, "super") && from+2 == end-1:
			return !r.plain(innermostBlock(r.blocks, from, false)), "", nil
		}
	case pyDottedName(tokens, from, end):
		return false, tokens[end-1].text, nil
	}
	return false, "", nil
}

// pyDottedName reports tokens from to before end as a dotted name (a.b,
// a.b.c).
func pyDottedName(tokens []callToken, from, end int) bool {
	if end-from < 3 || (end-from)%2 == 0 {
		return false
	}
	for k := from; k < end; k++ {
		if (k-from)%2 == 0 && (!tokenName(tokens, k) || tokens[k].quoted) || (k-from)%2 == 1 && !tokenIs(tokens, k, ".") {
			return false
		}
	}
	return true
}

// firstParameterOf is the def block directly in a class body whose first
// parameter binds name token at where it stands, -1 when there is none.
func (r *pyReceivers) firstParameterOf(at int) int {
	tokens, name := r.tokens, r.tokens[at].text
	bindings, ok := r.bindings[name]
	if !ok {
		r.scopeReads++
		for _, o := range scriptScopesOf(tokens, name, true, false, nil).occurrences {
			if o.kind == occBinding && !o.module {
				bindings = append(bindings, o)
			}
		}
		r.bindings[name] = bindings
	}
	p := -1
	for _, o := range bindings {
		if o.from <= at && at <= o.to {
			if p >= 0 {
				return -1
			}
			p = o.at
		}
	}
	if p < 0 {
		return -1
	}
	if def, ok := r.firsts[p]; ok {
		return def
	}
	def := pyFirstParameterDef(tokens, r.blocks, p)
	r.firsts[p] = def
	return def
}

// pyFirstParameterDef is the def block directly in a class body whose first
// parameter is binding token p, -1 when there is none.
func pyFirstParameterDef(tokens []callToken, blocks []pyBlock, p int) int {
	open := tokens[p].parent
	if open < 2 || !tokenIs(tokens, open, "(") || open+1 != p || !tokenIs(tokens, open-2, "def") {
		return -1
	}
	def := slices.IndexFunc(blocks, func(b pyBlock) bool { return b.kind == "def" && b.name == open-1 })
	if def < 0 {
		return -1
	}
	if cls := innermostBlock(blocks, blocks[def].first, false); cls < 0 || blocks[cls].kind != "class" {
		return -1
	}
	return def
}

// classParameter reports a name token at bound, where it stands, to the
// first parameter of a def directly in a class body that Python calls with
// the class: no plain method (pyPlainMethod) and not a staticmethod.
func (r *pyReceivers) classParameter(at int) bool {
	def := r.firstParameterOf(at)
	return def >= 0 && !r.plain(def) && !slices.Contains(pyDecorators(r.tokens, r.blocks[def]), "staticmethod")
}

// instanceBases are the bases the file does not declare (object aside) of
// the class, and of the classes it derives from in the file (pyBaseWalk),
// whose plain method binds name token at, where it stands, as its first
// parameter: the parameter is a class when the world declares one of them
// a metaclass (leadWorld.pythonMetaclass).
func (r *pyReceivers) instanceBases(at int) []string {
	def := r.firstParameterOf(at)
	if def < 0 || !r.plain(def) {
		return nil
	}
	if out, ok := r.bases[def]; ok {
		return out
	}
	out := []string{}
	pyBaseWalk(r.tokens, r.blocks, r.blocks[innermostBlock(r.blocks, r.blocks[def].first, false)], func(name string, declared bool) bool {
		if !declared && name != "object" && !slices.Contains(out, name) {
			out = append(out, name)
		}
		return true
	})
	r.bases[def] = out
	return out
}

// pyFirstArgumentEnd is the token after the first argument of the call
// opening at open: its "," or the call's ")".
func pyFirstArgumentEnd(tokens []callToken, open int) int {
	end := open + 1
	for end < tokens[open].close && !(tokenIs(tokens, end, ",") && tokens[end].parent == open) {
		if tokens[end].close > end {
			end = tokens[end].close
		}
		end++
	}
	return end
}

// pyDecorators are the names of the decorators of block b (the last part
// of a dotted name).
func pyDecorators(tokens []callToken, b pyBlock) []string {
	var out []string
	for k := b.first; k < b.name; k++ {
		if !tokenIs(tokens, k, "@") || !statementStart(tokens, k) {
			continue
		}
		n := k + 1
		for tokenName(tokens, n) && tokenIs(tokens, n+1, ".") {
			n += 2
		}
		if tokenName(tokens, n) {
			out = append(out, tokens[n].text)
		} else {
			out = append(out, "")
		}
	}
	return out
}

// pyClassMethod is the def block of the one binding of name directly in
// the class block cls: a def without decorators or, with static, one whose
// only decorator is staticmethod or classmethod; -1 when the class binds the
// name otherwise (an assignment, an annotation alone, another decorator) or
// not at all, the reason lead_ambiguous for more than one binding of it or
// for a def a compound statement of the body holds (pyNested).
func pyClassMethod(tokens []callToken, blocks []pyBlock, cls int, name string, static bool) (int, string) {
	owners, _ := pyMemberSites(tokens, blocks, name)
	n := 0
	for _, o := range owners {
		if o == blocks[cls].name {
			n++
		}
	}
	def := slices.IndexFunc(blocks, func(b pyBlock) bool {
		return b.kind == "def" && tokens[b.name].text == name && innermostBlock(blocks, b.first, false) == cls
	})
	switch {
	case n > 1, def >= 0 && pyNested(tokens, blocks, def, cls):
		return -1, record.LeadAmbiguous
	case n == 0 || def < 0:
		return -1, ""
	}
	decorators := pyDecorators(tokens, blocks[def])
	if static && (len(decorators) != 1 || decorators[0] != "staticmethod" && decorators[0] != "classmethod") || !static && len(decorators) > 0 {
		return -1, ""
	}
	return def, ""
}

// pyNested reports a def block d directly in the class block cls that a
// compound statement of the class body holds (if, try, with, for, while,
// match): its first token stands right of the body's first statement. The
// class may then bind the name or not, so the def is no one binding.
func pyNested(tokens []callToken, blocks []pyBlock, d, cls int) bool {
	c := blocks[cls]
	for k := c.colon + 1; k <= c.last; k++ {
		if statementStart(tokens, k) {
			return tokens[k].line > tokens[c.colon].line && tokens[blocks[d].first].column > tokens[k].column
		}
	}
	return false
}

// pyMemberSites lists what in a Python source may give a class's instances
// an attribute of name, by the class block it stands in (its name token): a
// binding of the name in a class body (a def, an assignment, an annotation
// alone, an import, a nested class, a loop target). writes reports an
// assignment, deletion, setattr or delattr of an attribute of the name
// (x.m = ..., x.m += ..., a, x.m = ..., for x.m in, del x.m, setattr(x,
// "m", v), object.__setattr__(x, "m", v)), a key or keyword of the name
// written to an attribute dictionary (pyDictWrite: x.__dict__["m"] = v,
// vars(x).update(m=v), x.__dict__ |= {"m": v}) or a definition the reader
// cannot follow (a three-argument type()). A string of the name is any
// string expression of that value (leadString: a triple-quoted string,
// r"m", ("m"), "hel" "per" joined).
func pyMemberSites(tokens []callToken, blocks []pyBlock, name string) (owners []int, writes bool) {
	class := func(i int) int {
		if b := innermostBlock(blocks, i, false); b >= 0 && blocks[b].kind == "class" {
			return blocks[b].name
		}
		return -1
	}
	var st *pyStatements
	s := scriptScopesOf(tokens, name, true, false, pythonImports(tokens))
	for _, o := range s.occurrences {
		if o.kind == occBinding {
			if c := class(o.at); c >= 0 {
				owners = append(owners, c)
			}
		}
	}
	for i, t := range tokens {
		if v, from, _, _, ok := leadString(tokens, i, true); ok {
			// A string of the name ('m', '''m''', ('m'), 'm' 'n' joined).
			if v == name && (pyCallArgument(tokens, from, "setattr", "delattr", "__setattr__", "__delattr__", "type") || pyDictWrite(tokens, from)) {
				writes = true
			}
			continue
		}
		switch {
		case !t.name:
		case t.text == name && tokenIs(tokens, i-1, "."):
			if st == nil {
				st = newPyStatements(tokens)
			}
			writes = writes || assignsAfter(tokens, i) || st.targetAttribute(tokens, i)
		case t.text == name && tokenIs(tokens, i+1, "=") && !tokenIs(tokens, i+2, "=") && pyDictWrite(tokens, i):
			// A keyword argument (vars(x).update(m=v)).
			writes = true
		case t.text == name && statementStart(tokens, i) && tokenIs(tokens, i+1, ":") && !slices.ContainsFunc(s.occurrences, func(o scriptOccurrence) bool { return o.at == i && o.kind == occBinding }):
			// An annotation alone (name: T) declares a dataclass's field.
			if c := class(i); c >= 0 {
				owners = append(owners, c)
			}
		case t.text == "type" && tokenIs(tokens, i+1, "(") && !tokenIs(tokens, i-1, ".") && pyArguments(tokens, i+1) >= 3:
			writes = true
		}
	}
	return owners, writes
}

// pyDictWrite reports a token inside a key of an attribute dictionary
// (x.__dict__[...], vars(x)[...]), inside the arguments of its update,
// setdefault or __setitem__ or inside the dictionary merged into it or
// assigned to it (x.__dict__ |= {...}, x.__dict__ |= dict(...),
// x.__dict__ = {...}): a string or keyword of a name there may write an
// attribute of the name. It errs towards a write.
func pyDictWrite(tokens []callToken, i int) bool {
	// assigned reports an attribute dictionary merged or assigned the
	// expression starting at token k.
	assigned := func(k int) bool {
		return tokenIs(tokens, k-1, "=") && (tokenIs(tokens, k-2, "|") && pyAttributeDict(tokens, k-3) || pyAttributeDict(tokens, k-2))
	}
	for p := tokens[i].parent; p >= 0; p = tokens[p].parent {
		switch {
		case tokenIs(tokens, p, "[") && pyAttributeDict(tokens, p-1):
			return true
		case tokenIs(tokens, p, "{") && assigned(p), tokenIs(tokens, p, "(") && tokenIs(tokens, p-1, "dict") && !tokenIs(tokens, p-2, ".") && assigned(p-1):
			return true
		case tokenIs(tokens, p, "(") && tokenIs(tokens, p-2, ".") && (tokenIs(tokens, p-1, "update") || tokenIs(tokens, p-1, "setdefault") || tokenIs(tokens, p-1, "__setitem__")) &&
			pyAttributeDict(tokens, p-3):
			return true
		}
	}
	return false
}

// pyAttributeDict reports an expression ending at token k that is an
// object's attribute dictionary: x.__dict__ or vars(x).
func pyAttributeDict(tokens []callToken, k int) bool {
	switch {
	case tokenIs(tokens, k, "__dict__"):
		return tokenIs(tokens, k-1, ".")
	case tokenIs(tokens, k, ")"):
		open := tokens[k].parent
		return tokenIs(tokens, open-1, "vars") && !tokenIs(tokens, open-2, ".")
	}
	return false
}

// targetAttribute reports an attribute ending at token i that a
// statement binds: after del, as or a for before its in, or in the targets
// before a statement's "=" (a, x.m = ...).
func (st *pyStatements) targetAttribute(tokens []callToken, i int) bool {
	start := st.start[i]
	receiver := i - 2
	if receiver >= 0 {
		receiver = st.chain[receiver]
	}
	switch {
	case tokenIs(tokens, start, "del"), tokenIs(tokens, receiver-1, "as"):
		return true
	case tokenIs(tokens, start, "for"):
		k, ok := st.in[start]
		return ok && k > i
	}
	// Climb the displays holding the attribute ((a, x.m) = ...).
	at := i
	for p := tokens[at].parent; p >= 0 && (tokenIs(tokens, p, "(") || tokenIs(tokens, p, "[")) && !(pythonOperand(tokens, p-1) && !statementStart(tokens, p)); p = tokens[p].parent {
		st.steps++
		at = p
	}
	if tokens[at].depth != 0 {
		return false
	}
	k, ok := st.assign[start]
	return ok && k > i
}

// pyStatements holds what the readers of one Python source's attributes ask
// of each token's logical line, read once: its first token (logicalStart),
// its last "=" of an assignment at depth 0 and last "in" at its first
// token's depth, and each name's chain start (the first name of a.b.c). A
// line of many attributes is read once. steps counts the tokens read.
type pyStatements struct {
	start, chain []int
	assign, in   map[int]int
	// targets holds each line's last "=" of an assignment, augmented
	// assignment included (pythonTarget).
	targets map[int]int
	steps   int
}

func newPyStatements(tokens []callToken) *pyStatements {
	st := &pyStatements{start: make([]int, len(tokens)), chain: make([]int, len(tokens)), assign: map[int]int{}, in: map[int]int{}, targets: map[int]int{}}
	at := 0
	for k, t := range tokens {
		st.steps++
		if statementStart(tokens, k) {
			at = k
		}
		st.start[k] = at
		st.chain[k] = k
		if k >= 2 && t.name && tokenIs(tokens, k-1, ".") && tokenName(tokens, k-2) {
			st.chain[k] = st.chain[k-2]
		}
		if k > 0 && t.depth == 0 && tokenIs(tokens, k, "=") && !tokenIs(tokens, k+1, "=") && !strings.Contains("=<>!:", tokens[k-1].text) {
			st.assign[at] = k
		}
		if tokenIs(tokens, k, "in") && t.depth == tokens[at].depth {
			st.in[at] = k
		}
		if k > 0 && t.depth == 0 && tokenIs(tokens, k, "=") && !tokenIs(tokens, k+1, "=") && !tokenIs(tokens, k-1, "=") && !tokenIs(tokens, k-1, "!") &&
			!(tokenIs(tokens, k-1, "<") && !tokenIs(tokens, k-2, "<")) && !(tokenIs(tokens, k-1, ">") && !tokenIs(tokens, k-2, ">")) {
			st.targets[at] = k
		}
	}
	return st
}

// pyCallArgument reports a token that is an argument of a call of one of
// names.
func pyCallArgument(tokens []callToken, i int, names ...string) bool {
	p := tokens[i].parent
	return p >= 1 && tokenIs(tokens, p, "(") && tokenName(tokens, p-1) && slices.Contains(names, tokens[p-1].text)
}

// pyArguments counts the arguments of the call whose "(" is token open.
func pyArguments(tokens []callToken, open int) int {
	close := tokens[open].close
	if close <= open+1 {
		return 0
	}
	n := 1
	for k := open + 1; k < close; k++ {
		if tokenIs(tokens, k, ",") && tokens[k].parent == open && k+1 < close {
			n++
		}
	}
	return n
}

// pyPatchWords are the words of a Python source that may patch a class
// (pyPatches): a source holding none does not.
var pyPatchWords = []string{"setattr", "delattr", "__setattr__", "__delattr__", "__getattribute__", "__class__", "metaclass"}

// pyPatches reports a Python source that may patch a class so that no
// attribute of a name shows what runs: setattr or delattr, or a call of
// __setattr__ or __delattr__ (object.__setattr__(x, k, v),
// type.__setattr__(C, k, v), x.__setattr__(k, v)), that names no string
// (or is not called) on what is visibly a class (pyClassReceiver; names
// lists the single names of receivers that are a class when the world
// declares one so), or that names a string of adjacent parts on any
// receiver (the word search finds no name there: pyJoinedName); a
// class's __getattribute__; an assignment to __class__; a metaclass other
// than abc's ABCMeta. An instance's own attributes of computed names
// (setattr(self, k, v), self.__dict__.update(...)) may shadow a method too;
// the resolver follows the declaration there, as an editor does, and so it
// does for any receiver not visibly a class (setattr(instance, k, v) of a
// serializer). A class's __dict__ cannot be written, so no write through
// one patches a class.
func pyPatches(tokens []callToken) (patches bool, names, bases []string) {
	patches, names, bases, _ = pyPatchesRead(tokens)
	return patches, names, bases
}

// pyPatchesRead is pyPatches and the receivers it read (nil when it read
// none).
func pyPatchesRead(tokens []callToken) (patches bool, names, bases []string, read *pyReceivers) {
	var st *pyStatements
	var aliases map[string]string
	class := func(from, end int) bool {
		if read == nil {
			read = newPyReceivers(tokens, pythonBlocks(tokens))
			// An import alias of a class is the class (from .job import
			// Job as J).
			aliases = map[string]string{}
			for _, b := range pythonImports(tokens) {
				if b.imported != "" && b.imported != "*" {
					aliases[b.local] = b.imported
				}
			}
		}
		c, name, of := read.pyClassReceiver(from, end)
		if imported, ok := aliases[name]; ok {
			name = imported
		}
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
		for _, b := range of {
			if !slices.Contains(bases, b) {
				bases = append(bases, b)
			}
		}
		return c
	}
	argument := func(open int) bool {
		return tokenIs(tokens, open, "(") && class(open+1, pyFirstArgumentEnd(tokens, open))
	}
	for i, t := range tokens {
		if !t.name || t.quoted {
			continue
		}
		switch t.text {
		case "setattr", "delattr":
			// setattr(x, name, v) sets x's.
			if pyJoinedName(tokens, i+1, 1) || pyOpaqueName(tokens, i+1, 1) || pyComputedName(tokens, i+1, 1) && argument(i+1) {
				return true, nil, nil, read
			}
		case "__setattr__", "__delattr__":
			n := 0
			if tokenIs(tokens, i-1, ".") && (tokenIs(tokens, i-2, "type") || tokenIs(tokens, i-2, "object")) && !tokenIs(tokens, i-3, ".") {
				n = 1
			}
			switch {
			case tokenIs(tokens, i-1, "def"):
				// Its def patches nothing by itself.
			case pyJoinedName(tokens, i+1, n) || pyOpaqueName(tokens, i+1, n):
				return true, nil, nil, read
			case tokenIs(tokens, i-1, ".") && tokenIs(tokens, i-2, "type") && !tokenIs(tokens, i-3, "."):
				// type.__setattr__(C, name, v) sets a class's.
				if pyComputedName(tokens, i+1, 1) {
					return true, nil, nil, read
				}
			case tokenIs(tokens, i-1, ".") && tokenIs(tokens, i-2, "object") && !tokenIs(tokens, i-3, "."):
				// object.__setattr__(x, name, v) sets x's.
				if pyComputedName(tokens, i+1, 1) && argument(i+1) {
					return true, nil, nil, read
				}
			case tokenIs(tokens, i-1, "."):
				// x.__setattr__(name, v) sets x's.
				from := i - 2
				if tokenIs(tokens, from, ")") {
					// A call's result, or an expression in parentheses.
					from = tokens[from].parent
					if pythonOperand(tokens, from-1) {
						from--
					}
				}
				for tokenIs(tokens, from-1, ".") && tokenName(tokens, from-2) {
					from -= 2
				}
				if pyComputedName(tokens, i+1, 0) && from >= 0 && class(from, i-1) {
					return true, nil, nil, read
				}
			case pyComputedName(tokens, i+1, 0):
				return true, nil, nil, read
			}
		case "__getattribute__":
			if tokenIs(tokens, i-1, "def") {
				return true, nil, nil, read
			}
		case "__class__":
			if st == nil {
				st = newPyStatements(tokens)
			}
			if tokenIs(tokens, i-1, ".") && (assignsAfter(tokens, i) || st.targetAttribute(tokens, i)) {
				return true, nil, nil, read
			}
		case "metaclass":
			if tokenIs(tokens, i+1, "=") && !tokenIs(tokens, i+2, "=") &&
				!(tokenIs(tokens, i+2, "ABCMeta") && !tokenIs(tokens, i+3, ".") || tokenIs(tokens, i+2, "abc") && tokenIs(tokens, i+3, ".") && tokenIs(tokens, i+4, "ABCMeta")) {
				return true, nil, nil, read
			}
		}
	}
	return false, names, bases, read
}

// pyComputedName reports a call of setattr's kind, whose "(" would be token
// open and whose argument n names the attribute, that may name any: it is
// not called, has no argument n, or argument n is no one string.
func pyComputedName(tokens []callToken, open, n int) bool {
	return !tokenIs(tokens, open, "(") || pyArguments(tokens, open) <= n || pyStringArgument(tokens, open, n) == 0
}

// pyOneTokenArgument reports a call opening at open whose first argument is
// one token.
func pyOneTokenArgument(tokens []callToken, open int) bool {
	return tokenIs(tokens, open, "(") && open+1 < tokens[open].close && (open+2 == tokens[open].close || tokenIs(tokens, open+2, ","))
}

// pyJoinedName reports a call of setattr's kind, whose "(" would be token
// open, whose argument n is a string of adjacent parts ('hel' 'per'): the
// word search finds no name there, so it may name any.
func pyJoinedName(tokens []callToken, open, n int) bool {
	return tokenIs(tokens, open, "(") && pyArguments(tokens, open) > n && pyStringArgument(tokens, open, n) > 1
}

// pyStringArgument counts the strings of argument n (from 0) of the call
// opening at open when it is one string (leadString, in parentheses or
// not), else 0.
func pyStringArgument(tokens []callToken, open, n int) int {
	from, end, ok := pyArgument(tokens, open, n)
	if !ok {
		return 0
	}
	k := from
	for tokenIs(tokens, k, "(") && k < end {
		k++
	}
	if _, first, to, parts, ok := leadString(tokens, k, true); ok && first == from && to+1 == end {
		return parts
	}
	return 0
}

// pyArgument is the tokens from to before end of argument n (from 0) of the
// call opening at open; false when it has none.
func pyArgument(tokens []callToken, open, n int) (from, end int, ok bool) {
	k := open + 1
	for ; n > 0 && k < tokens[open].close; k++ {
		if tokenIs(tokens, k, ",") && tokens[k].parent == open {
			n--
		}
		if tokens[k].close > k {
			k = tokens[k].close
		}
	}
	if n > 0 || k >= tokens[open].close {
		return 0, 0, false
	}
	end = k
	for end < tokens[open].close && !(tokenIs(tokens, end, ",") && tokens[end].parent == open) {
		if tokens[end].close > end {
			end = tokens[end].close
		}
		end++
	}
	return k, end, true
}

// pyOpaqueName reports a call of setattr's kind, whose "(" would be token
// open, whose argument n is strings whose value the reader cannot tell (an
// escape, 'hel\x70er'; parts a backslash joins over lines): the word search
// finds no name there, so it may name any. An f-string with fields or a
// bytes literal is no such name: a computed one, or no name.
func pyOpaqueName(tokens []callToken, open, n int) bool {
	if !tokenIs(tokens, open, "(") || pyArguments(tokens, open) <= n || pyStringArgument(tokens, open, n) > 0 {
		return false
	}
	from, end, ok := pyArgument(tokens, open, n)
	if !ok {
		return false
	}
	parts := 0
	for k := from; k < end; k++ {
		t := tokens[k]
		switch {
		case t.stringLiteral:
			parts++
		case tokenIs(tokens, k, "(") || tokenIs(tokens, k, ")") || tokenIs(tokens, k, "\\"):
		case t.name && k+1 < end && tokens[k+1].stringLiteral && leadAdjacent(tokens, k) && strings.Trim(strings.ToLower(t.text), "ru") == "":
		default:
			return false
		}
	}
	return parts > 0
}
