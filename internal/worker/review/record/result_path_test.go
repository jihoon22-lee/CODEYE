package record

import "testing"

// TC-1240: the report shows a result as test and example code by one path
// rule, wider than PathClass: test data, fixtures, doubles, harnesses and
// generated files anywhere, and test-named files in any language.
func TestResultPathClass(t *testing.T) {
	for _, c := range []struct{ path, want string }{
		{"svc/handler.go", ""},
		{"internal/storage/postgres/retention.go", ""},
		{"src/main/java/org/foo/test/Util.java", ""},
		{"internal/gen/gen.go", ""},
		{"lib/specs.py", ""},
		{"cmd/latest.go", ""},
		{"scripts/deploy.py", ""},
		// Everything PathClass knows.
		{"svc/handler_test.go", PathTest},
		{"vendor/x/y.go", PathVendored},
		{"examples/demo/main.go", PathExample},
		{"benchmarks/run.go", PathBenchmark},
		// Directories PathClass leaves to the review.
		{"svc/fixtures/a.go", PathTest},
		{"fixtures/rust/clean/src/lib.rs", PathTest},
		{"pkg/mocks/m.go", PathTest},
		{"lib/tests/helper.py", PathTest},
		{"acceptance/harness/run.rs", PathTest},
		{"web/e2e/login.ts", PathTest},
		{"spec/models/user_spec.rb", PathTest},
		{"internal/generated/api.go", PathGenerated},
		// Names in any language.
		{"scripts/browser_smoke.py", PathTest},
		{"scripts/native-test.py", PathTest},
		{"crates/a/src/parser_tests.rs", PathTest},
		{"web/src/a.test.tsx", PathTest},
		{"api/service.pb.go", PathGenerated},
		{"web/src/api_generated.ts", PathGenerated},
		{"proto/msg_pb2.py", PathGenerated},
		{"static/app.min.js", PathGenerated},
	} {
		if got := ResultPathClass(c.path); got != c.want {
			t.Errorf("%s: %q, want %q", c.path, got, c.want)
		}
	}
}
