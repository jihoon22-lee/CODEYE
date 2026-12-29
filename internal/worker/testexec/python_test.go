package testexec

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func TestPeerPythonImportsSourcesFromTheOwningModule(t *testing.T) {
	python := availableTool(t, "python3")
	files := map[string]string{
		"pyproject.toml":                    "[project]\nname='parent'\n",
		"src/checkout_name/label.py":        "LABEL='root'\n",
		"tests/test_one.py":                 "import unittest\nfrom checkout_name.label import LABEL\nclass Root(unittest.TestCase):\n def test_cart(self):self.assertEqual(LABEL,'root')\n",
		"test_price.py":                     "import unittest\nfrom checkout_name.label import LABEL\nclass Price(unittest.TestCase):\n def test_value(self):self.assertEqual(LABEL,'root')\n",
		"addons/pyproject.toml":             "[project]\nname='addon'\n",
		"addons/src/checkout_name/label.py": "LABEL='addon'\n",
		"addons/tests/test_two.py":          "import unittest\nfrom checkout_name.label import LABEL\nclass Addon(unittest.TestCase):\n def test_addon(self):self.assertEqual(LABEL,'addon')\n",
	}
	job := packtest.NewFixture(t, "", files, domain.Scope{}).Job
	rev := domain.NewAnalysisRevision(strings.Repeat("a", 64))
	job.Revision = &rev
	job.AllowRepositoryCode = true
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	list, err := plans(job)
	if err != nil || len(list) != 3 {
		t.Fatalf("unexpected test collection: %v %+v", err, list)
	}
	for _, p := range list {
		if !p.pythonSource || p.runner != "unittest" {
			t.Fatalf("missing local layout: %v", p)
		}
		runFrameworkJob(t, Config{Python: python}, job, p.spec.Key, func(doc resultdoc.Document, r analysis.TaskResult) {
			if r.Status != domain.TaskSucceeded || doc.Counts != (resultdoc.Counts{Passed: 1}) {
				t.Fatalf("%s: %+v %v %s", p.spec.Key, doc.Counts, r.Status, r.Reason)
			}
		})
	}
}

func TestPythonSourceLayoutDoesNotCrossPackageBoundaries(t *testing.T) {
	rev := domain.NewAnalysisRevision(strings.Repeat("a", 64))
	for _, tc := range []struct {
		name   string
		extra  map[string]string
		source bool
	}{
		{"module", map[string]string{"src/cart.py": "flag=True"}, true},
		{"namespace", map[string]string{"src/cart/item.py": "flag=True"}, true},
		{"package literally named src", map[string]string{"src/__init__.py": "", "src/cart.py": "flag=True"}, false},
		{"only tests", map[string]string{"src/tests/helpers.py": "", "src/tests/test_case.py": "def test_value():pass"}, false},
		{"stub", map[string]string{"src/chart.pyi": ""}, false},
		{"nested module", map[string]string{"src/inner/pyproject.toml": "[project]\nname='independent'\n", "src/inner/src/cart.py": "flag=True"}, false},
		{"nested directory", map[string]string{"unrelated/src/value.py": "flag=True"}, false},
		{"other assets", map[string]string{"src/config.json": "{}"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"pyproject.toml": "[project]\nname='cart'\n", "tests/test_price.py": "def test_price(): pass\n"}
			for name, body := range tc.extra {
				files[name] = body
			}
			job := packtest.NewFixture(t, "", files, domain.Scope{}).Job
			for _, peer := range []bool{false, true} {
				if peer {
					job.Revision = &rev
				}
				list, err := plans(job)
				if err != nil || len(list) != 1 || list[0].runner != "pytest" || list[0].pythonSource != (peer && tc.source) {
					t.Fatalf("peer=%v %v %+v", peer, err, list)
				}
			}
		})
	}
}

func TestPythonOwnerSkipsSimilarOrUnrelatedPrefixes(t *testing.T) {
	modules := map[string]*pythonSuite{"pkg": nil, "pkg/nested": {}, "other": nil}
	for _, v := range []struct{ file, owner string }{
		{"pkg/example.py", "pkg"}, {"pkg/nested/src/module.py", "pkg/nested"},
		{"pkg/nested-tools/example.py", "pkg"}, {"pkg-extra/src/a.py", ""}, {"test_value.py", ""},
	} {
		dir, _, ok := pythonOwner(v.file, modules)
		if ok != (v.owner != "") || ok && dir != v.owner {
			t.Errorf("unexpected owner for %s: %s %v", v.file, dir, ok)
		}
	}
}

func TestPythonImportsRetainPreparedSite(t *testing.T) {
	base, site := t.TempDir(), t.TempDir()
	src := filepath.Join(base, "src")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		dir    string
		source bool
		site   string
		want   []string
	}{
		{base, true, site, []string{src, site}}, {base, true, "", []string{src}}, {base, false, site, []string{site}},
		{base, false, "", nil}, {t.TempDir(), true, site, []string{site}}, {".", true, site, []string{site}},
		{base + string(os.PathListSeparator) + t.TempDir(), true, site, []string{site}},
	} {
		if value := pythonImports(test.dir, test.source, test.site); !slices.Equal(filepath.SplitList(value), test.want) {
			t.Errorf("got %q want %q", value, test.want)
		}
	}
}

func TestUnittestIncludesRootFailureNextToTestsDirectory(t *testing.T) {
	python := availableTool(t, "python3")
	for _, packaged := range []bool{false, true} {
		t.Run(fmt.Sprintf("package=%t", packaged), func(t *testing.T) {
			files := map[string]string{
				"pyproject.toml":     "[project]\nname = 'cart'\nversion = '1.0'\n",
				"test_price.py":      "import unittest\nclass TestPrice(unittest.TestCase):\n    def test_price(self): self.assertEqual(11,12)\n",
				"tests/test_cart.py": "import unittest\nclass TestCart(unittest.TestCase):\n    def test_cart(self): self.assertEqual(11,11)\n",
			}
			if packaged {
				files["tests/__init__.py"] = ""
			}
			job := packtest.NewFixture(t, "", files, domain.Scope{}).Job
			job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
			job.AllowRepositoryCode = true
			list, err := plans(job)
			if err != nil || len(list) != 2 || list[0].spec.Key != "test.python" || list[1].spec.Key != "test.python-root" {
				t.Fatalf("plans: %+v %v", list, err)
			}
			for _, p := range list {
				runFrameworkJob(t, Config{Python: python}, job, p.spec.Key, func(doc resultdoc.Document, task analysis.TaskResult) {
					status, counts, name := domain.TaskSucceeded, resultdoc.Counts{Passed: 1}, "test_cart"
					if p.spec.Key == "test.python-root" {
						status, counts, name = domain.TaskFailed, resultdoc.Counts{Failed: 1}, "test_price"
					}
					if doc.Runner != "unittest" || task.Status != status || doc.Counts != counts || len(doc.Cases) != 1 || !strings.HasSuffix(doc.Cases[0].Name, "."+name) {
						t.Fatalf("result for %s: %s %+v", p.spec.Key, task.Status, doc)
					}
				})
			}
		})
	}
}

func TestPythonSuiteBoundaries(t *testing.T) {
	files := map[string]string{
		"pyproject.toml":                "[project]\nname = 'base'\n",
		"test_a.py":                     "import unittest\n",
		"tests/test_more.py":            "import unittest\n",
		"tests/testdata/conftest.py":    "",
		"app/pyproject.toml":            "[project]\nname = 'app'\n",
		"app/test_z.py":                 "import unittest\n",
		"app/test_a.py":                 "import unittest\n",
		"app/test.bad.py":               "",
		"app/tests/test_more.py":        "import unittest\n",
		"app/child/pyproject.toml":      "[project]\nname='child'\n",
		"app/child/test_parent.py":      "def test_collected(): pass\n",
		"app/child/tests/test_child.py": "import unittest\n",
	}
	job := packtest.NewFixture(t, "", files, domain.Scope{}).Job
	list, err := plans(job)
	if err != nil || len(list) != 5 {
		t.Fatalf("plans: %+v %v", list, err)
	}
	for i, expected := range []struct {
		key, dir, runner string
		args             []string
	}{
		{"test.python", ".", "unittest", []string{"tests"}},
		{"test.python-root", ".", "unittest", []string{"test_a.py"}},
		{"test.python.m01", "app", "unittest", []string{"tests"}},
		{"test.python-root.m01", "app", "unittest", []string{"test_a.py", "test_z.py"}},
		{"test.python.m02", "app/child", "pytest", nil},
	} {
		p := list[i]
		if p.spec.Key != expected.key || p.dir != expected.dir || p.runner != expected.runner || !slices.Equal(p.args, expected.args) || !p.spec.Required {
			t.Errorf("planned %+v, want %+v", p, expected)
		}
	}
	job.Scope = domain.Scope{Kind: "paths", Paths: []string{"app/test_a.py"}}
	if scoped, err := plans(job); err != nil || len(scoped) != 1 || scoped[0].spec.Key != noEntries {
		t.Fatalf("broadened file scope: %+v %v", scoped, err)
	}
	files["pyproject.toml"] = "[tool.pytest.ini_options]\n"
	job = packtest.NewFixture(t, "", files, domain.Scope{}).Job
	if p, err := plans(job); err != nil || len(p) != 4 || p[0].runner != "pytest" || !slices.Equal(p[0].args, []string{"--ignore=app", "--ignore=app/child"}) {
		t.Fatalf("pytest collection: %+v %v", p, err)
	}
}

func TestRootSuiteDoesNotRunTruncatedSelection(t *testing.T) {
	job := packtest.NewFixture(t, "", map[string]string{"test_cart.py": "", "tests/test_more.py": ""}, domain.Scope{}).Job
	job.AllowRepositoryCode = true
	for i := 0; i < 256; i++ {
		file := fmt.Sprintf("test_%03d_%s.py", i, strings.Repeat("x", 128))
		job.Snapshot.Manifest.Entries = append(job.Snapshot.Manifest.Entries, source.Entry{Path: file, Kind: "file", Size: new(int64)})
	}
	list, err := plans(job)
	if err != nil || len(list) != 2 || list[0].unsupportedScope || !list[1].unsupportedScope || len(list[1].args) != 0 {
		t.Fatalf("truncated plan: %+v %v", list, err)
	}
	result := New(nil, Config{}).Run(t.Context(), job, list[1].spec, &executor.Executor{})
	if result.Status != domain.TaskUnsupported || result.Reason != "test_argument_limit" || len(result.Executions) != 0 {
		t.Fatalf("unverified group: %+v", result)
	}
}

func BenchmarkPythonSourcesInTestScope(b *testing.B) {
	for _, n := range []int{1, 48, 400} {
		b.Run(fmt.Sprintf("modules=%d", n), func(b *testing.B) {
			files := map[string]source.Entry{}
			dirs := []string{"."}
			for i := range n {
				dir := fmt.Sprintf("platform/service-%04d", i)
				dirs = append(dirs, dir)
				for j := range 64 {
					name := fmt.Sprintf("%s/src/sample/item%d.py", dir, j)
					files[name] = source.Entry{Path: name}
				}
				name := dir + "/tests/test_orders.py"
				files[name] = source.Entry{Path: name}
			}
			b.ResetTimer()
			for b.Loop() {
				suites := pythonSuites(dirs, files, true)
				if len(suites) != n || !suites[dirs[1]].sourceLayout {
					b.Fatal("incomplete module selection")
				}
			}
		})
	}
}

// Measure the planner without spending most of the run copying source files.
// Only the configuration and test declarations are read from the snapshot.
func BenchmarkPythonModuleTestPlanning(b *testing.B) {
	for _, n := range []int{1, 16, 48} {
		b.Run(fmt.Sprintf("modules=%d", n), func(b *testing.B) {
			files := make(map[string]string)
			for i := 0; i < n; i++ {
				dir := fmt.Sprintf("pkg%02d/", i)
				files[dir+"pyproject.toml"] = "[project]\nname='example'\nversion='1.0'\n"
				files[dir+"tests/test_cart.py"] = "import unittest\nclass TestCart(unittest.TestCase):\n def test_a(self): self.assertTrue(True)\n"
			}
			job := packtest.NewFixture(b, "", files, domain.Scope{}).Job
			m := &job.Snapshot.Manifest
			for i := 0; i < n; i++ {
				for j := 0; j < 96; j++ {
					file := fmt.Sprintf("pkg%02d/src/part%03d.py", i, j)
					m.Entries = append(m.Entries, source.Entry{Path: file, Kind: "file", Size: new(int64)})
				}
			}
			slices.SortFunc(m.Entries, func(a, c source.Entry) int { return strings.Compare(a.Path, c.Path) })
			b.ReportAllocs()
			for b.Loop() {
				p, err := plans(job)
				if err != nil || len(p) != n {
					b.Fatalf("plans: %d %v", len(p), err)
				}
			}
		})
	}
}
