package record

import (
	"testing"
)

// Excerpt kinds by path, for every review ecosystem. Go keeps
// its rules (a directory never makes a Go test).
func TestSourceKinds(t *testing.T) {
	cases := map[string]string{
		"main.go": "code", "pkg/x_test.go": "test", "tests/x.go": "code", "X.GO": "code",
		"app/store.py": "code", "app/stubs.pyi": "code", "tests/helpers.py": "test", "app/test_store.py": "test", "app/store_test.py": "test", "conftest.py": "test",
		"src/queue.ts": "code", "src/queue.test.ts": "test", "src/queue.spec.js": "test", "src/__tests__/q.tsx": "test", "test/q.mjs": "test", "src/index.d.ts": "code",
		"test.js": "test", "src/test.ts": "test", "src/index.test-d.ts": "test",
		"src/lib.rs": "code", "src/parse/tests.rs": "test", "tests/it.rs": "test", "benches/b.rs": "code",
		"src/ring.cc": "code", "include/ring.h": "code", "tests/ring.cc": "test", "src/ring_test.cc": "test", "src/ring_unittest.cpp": "test", "src/test_ring.c": "test", "src/ring-test.cxx": "test",
		"README.md": "", "package.json": "", "Cargo.toml": "", "src/main.java": "code", "src/test/java/StoreTest.java": "test", "src/services/Main.kt": "", "Makefile": "",
	}
	for p, want := range cases {
		if got := SourceKind(p); got != want {
			t.Errorf("SourceKind(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestPythonDocstringEvidenceRequiresSeparateImplementation(t *testing.T) {
	const implementation = "module/src/example/values.py"
	const page = "module/docs/api.md"
	doc := Excerpt{Path: implementation, Kind: "document", Start: 10, End: 21, DirectivePath: page}
	if !doc.ValidDirectivePath() || doc.DocumentScope() != "module" {
		t.Fatalf("docstring did not inherit its authored page's scope: %+v", doc)
	}
	sphinx := doc
	sphinx.DirectivePath = "module/docs/api.rst"
	if !sphinx.ValidDirectivePath() || sphinx.DocumentScope() != "module" {
		t.Fatalf("Sphinx docstring did not inherit the authored page scope: %+v", sphinx)
	}
	rustdoc := doc
	rustdoc.Path = "module/src/values.rs"
	if !rustdoc.IsRustAPIDocument() {
		t.Fatalf("Cargo rustdoc did not inherit the authored page scope: %+v", rustdoc)
	}
	rustdoc.DirectivePath = sphinx.DirectivePath
	if rustdoc.ValidDirectivePath() {
		t.Fatalf("accepted Sphinx directive for Rust source: %+v", rustdoc)
	}
	for _, p := range []string{"another/docs/api.md", "../docs/api.md", "module/docs/api.txt", implementation} {
		bad := doc
		bad.DirectivePath = p
		if bad.ValidDirectivePath() {
			t.Errorf("accepted invalid directive path %q", p)
		}
	}
	comparison := ContractComparison{ContractIndex: 1, AppliesTo: "module", Reason: "구현은 기본값을 반환한다.",
		Status: "match", DocumentEvidenceIDs: []string{"doc"}, CodeEvidenceIDs: []string{"runtime", "test"}}
	catalog := map[string]Excerpt{
		"doc":     doc,
		"runtime": {Path: implementation, Kind: "code", Start: 1, End: 23},
		"test":    {Path: "module/tests/test_values.py", Kind: "test", Start: 1, End: 5},
	}
	if comparison.ValidWithin(catalog, LegacyProseText) {
		t.Fatal("documentation and static test expectations sufficed as implementation")
	}
	catalog["runtime"] = Excerpt{Path: implementation, Kind: "code", Start: 22, End: 33}
	if !comparison.ValidWithin(catalog, LegacyProseText) {
		t.Fatal("independent implementation could not support the comparison")
	}
}
