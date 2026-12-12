package review

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// anchorProject is a function declared in one file and called from another,
// with a third function that neither declares nor calls it.
type anchorProject struct {
	tree map[string]string
	// symbol is the function's name; decl and caller are the files holding
	// its declaration and its call; body is a line of the declaration
	// without the name, call the line that calls it and other a line of
	// the unrelated function.
	symbol, decl, caller string
	body, call, other    string
	// boundToHeader: a C or C++ call binds to the header's prototype, so the
	// declaration's own lines are not where its callers are found.
	boundToHeader bool
}

func anchorProjects() map[string]anchorProject {
	return map[string]anchorProject{
		"Go": {symbol: "Quote", decl: "app/rules.go", caller: "app/command.go", body: "price := count * 7", call: "return Quote(5)", other: "return 1",
			tree: map[string]string{
				"go.mod":         "module example.org/billing\n\ngo 1.23\n",
				"app/rules.go":   "package app\n\n// Quote prices an order.\nfunc Quote(count int) int {\n\tprice := count * 7\n\treturn price\n}\n",
				"app/command.go": "package app\n\nfunc Command() int {\n\treturn Quote(5)\n}\n\nfunc Other() int {\n\treturn 1\n}\n",
			}},
		"Java": {symbol: "quote", decl: "src/main/java/pricing/Rules.java", caller: "src/main/java/app/Command.java", body: "int price = count * 7;", call: "return Rules.quote(5);", other: "return 1;",
			tree: map[string]string{
				"pom.xml":                          "<project/>\n",
				"src/main/java/pricing/Rules.java": "package pricing;\npublic final class Rules {\n  public static int quote(int count) {\n    int price = count * 7;\n    return price;\n  }\n}\n",
				"src/main/java/app/Command.java":   "package app;\nimport pricing.Rules;\npublic class Command {\n  public static int run() {\n    return Rules.quote(5);\n  }\n  public static int other() {\n    return 1;\n  }\n}\n",
			}},
		"Python": {symbol: "quote", decl: "app/rules.py", caller: "app/command.py", body: "price = count * 7", call: "return quote(5)", other: "return 1",
			tree: map[string]string{
				"app/rules.py":   "def quote(count):\n    price = count * 7\n    return price\n",
				"app/command.py": "from .rules import quote\n\ndef run():\n    return quote(5)\n\ndef other():\n    return 1\n",
			}},
		"TypeScript": {symbol: "quote", decl: "app/rules.ts", caller: "app/command.ts", body: "const price = count * 7;", call: "return quote(5);", other: "return 1;",
			tree: map[string]string{
				"app/rules.ts":   "export function quote(count: number) {\n  const price = count * 7;\n  return price;\n}\n",
				"app/command.ts": "import { quote } from './rules.js';\nexport function run() {\n  return quote(5);\n}\nexport function other() {\n  return 1;\n}\n",
			}},
		"JavaScript": {symbol: "quote", decl: "app/rules.js", caller: "app/command.js", body: "const price = count * 7;", call: "return quote(5);", other: "return 1;",
			tree: map[string]string{
				"app/rules.js":   "export function quote(count) {\n  const price = count * 7;\n  return price;\n}\n",
				"app/command.js": "import { quote } from './rules.js';\nexport function run() {\n  return quote(5);\n}\nexport function other() {\n  return 1;\n}\n",
			}},
		"TSX": {symbol: "quote", decl: "app/rules.ts", caller: "app/Command.tsx", body: "const price = count * 7;", call: "const total = quote(5);", other: "return 1;",
			tree: map[string]string{
				"app/rules.ts":    "export function quote(count: number) {\n  const price = count * 7;\n  return price;\n}\n",
				"app/Command.tsx": "import { quote } from './rules.js';\nexport function Run() {\n  const total = quote(5);\n  return <div title=\"it's\">{total}</div>;\n}\nexport function other() {\n  return 1;\n}\n",
			}},
		"JSX": {symbol: "quote", decl: "app/rules.js", caller: "app/Command.jsx", body: "const price = count * 7;", call: "const total = quote(5);", other: "return 1;",
			tree: map[string]string{
				"app/rules.js":    "export function quote(count) {\n  const price = count * 7;\n  return price;\n}\n",
				"app/Command.jsx": "import { quote } from './rules.js';\nexport function Run() {\n  const total = quote(5);\n  return <div title=\"it's\">{total}</div>;\n}\nexport function other() {\n  return 1;\n}\n",
			}},
		"C++": {boundToHeader: true, symbol: "quote", decl: "native/rules.cpp", caller: "native/command.cpp", body: "int price = count * 7;", call: "return quote(5);", other: "return 1;",
			tree: map[string]string{
				"native/rules.hpp":   "#pragma once\nint quote(int count);\n",
				"native/rules.cpp":   "#include \"rules.hpp\"\nint quote(int count) {\n  int price = count * 7;\n  return price;\n}\n",
				"native/command.cpp": "#include \"rules.hpp\"\nint command() {\n  return quote(5);\n}\nint other() {\n  return 1;\n}\n",
			}},
		"Rust": {symbol: "quote", decl: "src/rules.rs", caller: "src/lib.rs", body: "let price = count * 7;", call: "quote(5)", other: "1",
			tree: map[string]string{
				"Cargo.toml":   "[package]\nname = 'billing'\nversion = '0.1.0'\n",
				"src/rules.rs": "pub(crate) fn quote(count: i32) -> i32 {\n    let price = count * 7;\n    price\n}\n",
				"src/lib.rs":   "mod rules;\nuse crate::rules::quote;\npub fn command() -> i32 {\n    quote(5)\n}\npub fn other() -> i32 {\n    1\n}\n",
			}},
	}
}

// TC-1274: a callers lead resolves from lines inside the function's own
// declaration even when the name is not on them (callers of the function),
// from lines that call the function without declaring it (read as a
// definition lead: the target is the declaration, origin context, and the
// lead's need stays the model's), and from neither: lines that hold no call
// of the name and are no part of its declaration are the model's error
// (lead_symbol_not_at_anchor). Every language a callers lead reads, JSX and
// TSX files as callers included.
func TestCallersLeadAnchorsInsideTheDeclarationOrAtItsCall(t *testing.T) {
	for lang, p := range anchorProjects() {
		t.Run(lang, func(t *testing.T) {
			j := treeJob(t, p.tree)
			s := leadStage(t, j)

			window, anchor := leadWindow(t, s, p.decl, p.body, 0)
			if strings.Contains(anchor.Text, p.symbol) {
				t.Fatalf("the body line holds the name: %q", anchor.Text)
			}
			l := resolveOne(t, s, record.LeadNeedCallers, p.symbol, window, anchor)
			if p.boundToHeader {
				// Not resolved: a C or C++ declaration's own lines name no
				// caller the bound calls reach (a known limit).
				if l.Resolved() {
					t.Fatalf("unexpected: %+v", l)
				}
			} else if !l.Resolved() || len(l.Targets) == 0 || l.Targets[0].Path != p.caller || l.Targets[0].Origin != "caller" || l.EffectiveNeed() != record.LeadNeedCallers {
				t.Fatalf("callers of the function the lines are inside: %+v", l)
			}

			window, anchor = leadWindow(t, s, p.caller, p.call, 0)
			l = resolveOne(t, s, record.LeadNeedCallers, p.symbol, window, anchor)
			if !l.Resolved() || l.Need != record.LeadNeedCallers || l.EffectiveNeed() != record.LeadNeedDefinition || len(l.Targets) == 0 ||
				l.Targets[0].Path != p.decl || l.Targets[0].Origin != "context" {
				t.Fatalf("callers lead at a call of the function: %+v", l)
			}

			window, anchor = leadWindow(t, s, p.caller, p.other, 0)
			if l = resolveOne(t, s, record.LeadNeedCallers, p.symbol, window, anchor); l.Resolved() || l.Reason != record.LeadSymbolNotAtAnchor {
				t.Fatalf("callers lead at lines that neither declare nor call it: %+v", l)
			}
		})
	}
}

// scanTree is a Python function, many files before its one caller in review
// order, and the filler each of them holds.
func scanTree(fillers int, filler string) map[string]string {
	tree := map[string]string{"app/rules.py": "def quote(count):\n    price = count * 7\n    return price\n"}
	for i := range fillers {
		tree["app/a"+fmt.Sprintf("%03d", i)+".py"] = filler
	}
	return tree
}

// TC-1275: the scan spends its file limit on the files that hold the name as a
// whole identifier first: a caller after more than maxScanFiles files that do
// not hold the name is found; without one, the lead is lead_callers_not_found
// (the limit did not leave a file holding the name unread); with more files
// holding the name than the limit reads, it is lead_scan_limit.
func TestCallersScanReadsTheFilesHoldingTheNameFirst(t *testing.T) {
	run := func(tree map[string]string) record.Lead {
		j := treeJob(t, tree)
		s := leadStage(t, j)
		window, anchor := leadWindow(t, s, "app/rules.py", "def quote(", 0)
		return resolveOne(t, s, record.LeadNeedCallers, "quote", window, anchor)
	}
	tree := scanTree(maxScanFiles+20, "x = 1\n")
	tree["app/zz_caller.py"] = "from .rules import quote\n\ndef run():\n    return quote(5)\n"
	if l := run(tree); !l.Resolved() || l.Targets[0].Path != "app/zz_caller.py" {
		t.Fatalf("caller behind %d files without the name: %+v", maxScanFiles+20, l)
	}
	if l := run(scanTree(maxScanFiles+20, "x = 1\n")); l.Reason != record.LeadCallersMissing {
		t.Fatalf("no caller, no file holding the name unread: %+v", l)
	}
	if l := run(scanTree(maxScanFiles+20, "# the quote helper\n")); l.Reason != record.LeadScanLimit {
		t.Fatalf("more files holding the name than the limit reads: %+v", l)
	}
}

// TC-1276: a withheld file decides a callers lead's reason only when its
// bytes hold the name; an unrelated withheld file is not why no caller was
// found, and a callers lead that found callers keeps them.
func TestWithheldFileNamesTheReasonOnlyWhenItHoldsTheName(t *testing.T) {
	// The content screen withholds the file (a key block, built from parts).
	pem := "-----BEGIN " + "RSA PRIVATE KEY-----"
	for _, c := range []struct{ content, reason string }{
		{"KEY = '" + pem + "'\n", record.LeadCallersMissing},
		{"def run():\n    return quote(5)\n# " + pem + "\n", record.LeadWithheld},
	} {
		tree := scanTree(0, "")
		tree["app/secret.py"] = c.content
		j := treeJob(t, tree)
		s := leadStage(t, j)
		window, anchor := leadWindow(t, s, "app/rules.py", "def quote(", 0)
		if l := resolveOne(t, s, record.LeadNeedCallers, "quote", window, anchor); l.Resolved() || l.Reason != c.reason {
			t.Fatalf("withheld %q: %+v, want %s", c.content, l, c.reason)
		}
	}
}
