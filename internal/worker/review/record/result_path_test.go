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
		// Test support data and doubles named as such, next to product code.
		{"web/src/terminal-view-fixture.ts", PathTest},
		{"app/user_fixtures.py", PathTest},
		{"web/src/api.mock.ts", PathTest},
		{"internal/client_mock.go", PathTest},
		{"data/data.fixture.json", PathTest},
		{"web/src/Terminal-View-FIXTURE.ts", PathTest},
		{"web/src/fixtures.ts", PathTest},
		{"web/src/mocks.ts", PathTest},
		{"app/fixture.py", PathTest},
		{"app/mock.py", PathTest},
		{"web/src/mockingbird.ts", ""},
		{"web/src/hammock.ts", ""},
		{"web/src/unmock.ts", ""},
		{"web/src/fixtureless.ts", ""},
		{"web/src/UserFixture.ts", ""},
		{"web/src/mock_server.ts", ""},
		{"web/src/fixture-loader.ts", ""},
		{"web/src/stub-client.ts", ""},
		{"web/src/fake_user.ts", ""},
		{"web/src/mock", ""},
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
