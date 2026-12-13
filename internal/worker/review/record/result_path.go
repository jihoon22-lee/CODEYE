package record

import (
	"slices"
	"strings"
)

// ResultPathClass is the class of a snapshot-relative file path whose tool
// results the report shows as test and example code ("테스트·예제 코드",
// docs/REPORT.md#기본-목록과-참고) from report builder 36: tests, test data,
// fixtures and doubles, examples, benchmarks, generated and vendored files.
// It is "" for product code. It is wider than PathClass, which decides
// what the review does not verify and stays narrow on purpose: a reader
// loses nothing when a result is listed under reference (it stays one fold
// away), while a candidate PathClass marks is never verified at all.
//
// Only the path is read. A file whose generated header the report cannot
// see is product code unless its name says it is generated.
func ResultPathClass(p string) string {
	if c := PathClass(p); c != "" {
		return c
	}
	lower := strings.ToLower(p)
	segs := strings.Split(lower, "/")
	base, dirs := segs[len(segs)-1], segs[:len(segs)-1]
	for i, d := range dirs {
		switch d {
		case "vendor", "third_party", "node_modules":
			return PathVendored
		case "fixtures", "__fixtures__", "testdata", "test-data", "__tests__", "__snapshots__", "__mocks__", "mocks", "tests", "e2e", "acceptance":
			return PathTest
		case "generated", "__generated__":
			return PathGenerated
		}
		// A directory named test, spec or examples inside a source tree is
		// often a shipped package (a test-support package of a framework);
		// at the top or outside a source tree it is the project's own.
		if slices.ContainsFunc(dirs[:i], func(x string) bool { return contains(sourceTreeMarkers, x) }) {
			continue
		}
		switch d {
		case "test", "spec":
			return PathTest
		case "examples", "example", "samples", "demo":
			return PathExample
		case "benchmarks", "benches":
			return PathBenchmark
		}
	}
	switch {
	case resultTestName(base):
		return PathTest
	case generatedName(base):
		return PathGenerated
	}
	return ""
}

// resultTestName is a file name that says it is a test in any language:
// test_x.py, x_test.go, x_tests.rs, x-test.py, x_smoke.py, x.test.ts,
// x.spec.js, conftest.py, tests.rs, XTest.java.
func resultTestName(base string) bool {
	stem, _, _ := strings.Cut(base, ".")
	if base == "conftest.py" || base == "tests.rs" || strings.HasPrefix(base, "test_") {
		return true
	}
	for _, suffix := range []string{"_test", "_tests", "-test", "-tests", "_smoke", "-smoke"} {
		if strings.HasSuffix(stem, suffix) {
			return true
		}
	}
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	return strings.HasSuffix(base, "test.java") || strings.HasSuffix(base, "tests.java")
}

// generatedName is a file name that code generators use: protocol buffer
// output, *_generated.* and *.generated.*, Go's *.gen.go and
// zz_generated*.go, and minified bundles.
func generatedName(base string) bool {
	for _, suffix := range []string{".pb.go", ".pb.gw.go", "_pb2.py", "_pb2_grpc.py", "_pb2.pyi", ".pb.h", ".pb.cc", ".gen.go", ".min.js", ".min.css"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return strings.HasPrefix(base, "zz_generated") || strings.Contains(base, "_generated.") || strings.Contains(base, ".generated.")
}
