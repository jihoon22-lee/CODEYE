package testexec

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func jestResults(body []byte) (out testResults) {
	var report struct {
		Success             *bool
		NumFailedTestSuites int
		NumFailedTests      int
		TestResults         []struct {
			Name, Status     string
			AssertionResults []struct {
				Status, FullName, Title string
				Location                struct{ Line int }
			}
		}
	}
	if json.Unmarshal(body, &report) != nil || report.TestResults == nil {
		return out
	}
	out.confirmed = true
	// A wrapper can mask the runner's exit code. The aggregate suite
	// count can include nested groups, so only count actual file rows
	// that failed without yielding any individual results.
	out.frameworkFailed = report.Success != nil && !*report.Success || report.NumFailedTestSuites > 0 || report.NumFailedTests > 0
	for _, suite := range report.TestResults {
		if suite.Status == resultdoc.Failed {
			out.frameworkFailed = true
			if len(suite.AssertionResults) == 0 {
				out.uncollectedSuites++
			}
		}
		for _, test := range suite.AssertionResults {
			status := mapStatus(test.Status)
			if status == "" {
				return testResults{}
			}
			name := test.FullName
			if name == "" {
				name = test.Title
			}
			out.add(resultdoc.Case{Name: name, Status: status, Path: suite.Name, Line: test.Location.Line})
		}
	}
	return out
}

type playwrightSuite struct {
	Suites []playwrightSuite
	Specs  []struct {
		Title, File string
		Line        int
		Tests       []struct {
			ProjectName, Status string
			Results             []struct{ Status string }
		}
	}
}

func playwrightResults(body []byte) (out testResults) {
	var report struct {
		Config struct{ RootDir string }
		Suites []playwrightSuite
	}
	if json.Unmarshal(body, &report) != nil {
		return out
	}
	out.confirmed = report.Suites != nil
	var walk func([]playwrightSuite, int)
	walk = func(suites []playwrightSuite, level int) {
		if level > 32 {
			return
		}
		for _, suite := range suites {
			for _, spec := range suite.Specs {
				for _, test := range spec.Tests {
					if len(test.Results) != 1 {
						continue
					}
					status := mapStatus(test.Results[0].Status)
					if test.Results[0].Status == "timedOut" || test.Status == "unexpected" {
						status = resultdoc.Failed
					}
					if status == "" {
						continue
					}
					name := spec.Title
					if test.ProjectName != "" {
						name = test.ProjectName + ": " + name
					}
					out.add(resultdoc.Case{Name: name, Status: status, Path: spec.File, Line: spec.Line})
				}
			}
			walk(suite.Suites, level+1)
		}
	}
	walk(report.Suites, 0)
	// Playwright's JSON reporter makes spec.file relative to config.rootDir,
	// which can be a nested testDir. Resolve only the retained sample. The
	// usual workspace, module, scope and source checks still apply.
	if root := report.Config.RootDir; root != "" {
		for i, c := range out.cases {
			if c.Path == "" || filepath.IsAbs(c.Path) {
				continue
			}
			if len(root) > 4096 || !filepath.IsAbs(root) && !filepath.IsLocal(root) {
				out.cases[i].Path, out.cases[i].Line = "", 0
				continue
			}
			out.cases[i].Path = filepath.Join(root, c.Path)
		}
	}
	return out
}

var (
	tapHeader    = regexp.MustCompile(`(?m)^TAP version 13\r?$`)
	tapStatistic = regexp.MustCompile(`(?m)^# (tests|pass|fail|cancelled|skipped|todo) ([0-9]+)\r?$`)
	tapSuite     = regexp.MustCompile(`^\n +---\r?\n(?: +duration_ms: [^\n]*\n)? +type: (?:'suite'|"suite"|suite)\r?\n`)
	tapCase      = regexp.MustCompile(`(?m)^ *(ok|not ok) [1-9][0-9]* - ([^\r\n]{1,512})\r?$`)
)

func nodeResults(stdout []byte, files ...string) (out testResults) {
	if !tapHeader.Match(stdout) {
		return out
	}
	stats := map[string]int{}
	for _, m := range tapStatistic.FindAllSubmatch(stdout, 7) {
		name := string(m[1])
		n, err := strconv.Atoi(string(m[2]))
		if _, exists := stats[name]; exists || err != nil || n > resultdoc.MaxCount {
			return testResults{}
		}
		stats[name] = n
	}
	if len(stats) != 6 || stats["tests"] != stats["pass"]+stats["fail"]+stats["cancelled"]+stats["skipped"]+stats["todo"] {
		return out
	}
	out.counts = resultdoc.Counts{Passed: stats["pass"], Failed: stats["fail"] + stats["cancelled"], Skipped: stats["skipped"] + stats["todo"]}
	out.confirmed = true
	// When no test is registered at runtime, Node can report the file
	// itself as a pass. Only direct invocations have a known file list.
	targets := make(map[string]bool, len(files))
	for _, file := range files {
		targets[strings.TrimPrefix(file, "./")] = true
	}
	var examples testResults
	for len(targets) > 0 || len(examples.cases) < resultdoc.MaxCases {
		m := tapCase.FindSubmatchIndex(stdout)
		if m == nil {
			break
		}
		line := stdout[:m[1]]
		stdout = stdout[m[1]:]
		// Nested tests and their suites both have an ok/not ok line.
		// Only the suite diagnostic is absent from the final test counts.
		if tapSuite.Match(stdout) {
			continue
		}
		name := string(line[m[4]:m[5]])
		status := resultdoc.Passed
		if string(line[m[2]:m[3]]) == "not ok" {
			status = resultdoc.Failed
		}
		for _, marker := range []string{" # SKIP", " # TODO"} {
			if cut, _, ok := strings.Cut(name, marker); ok {
				name, status = cut, resultdoc.Skipped
			}
		}
		if status == resultdoc.Passed && line[m[0]] != ' ' && targets[strings.TrimPrefix(name, "./")] {
			if out.counts.Passed == 0 {
				return testResults{}
			}
			out.counts.Passed--
			continue
		}
		examples.add(resultdoc.Case{Name: name, Status: status})
	}
	if examples.counts.Passed <= out.counts.Passed && examples.counts.Failed <= out.counts.Failed && examples.counts.Skipped <= out.counts.Skipped {
		out.cases = examples.cases
	}
	return out
}
