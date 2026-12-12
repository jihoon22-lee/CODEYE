package javapack

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// pmdAnswer answers every execution with a fixed PMD report and exit code;
// it runs nothing.
type pmdAnswer struct {
	stdout []byte
	exit   int
}

func (r pmdAnswer) Run(_ context.Context, spec executor.Spec) executor.Result {
	code := r.exit
	return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Containment: executor.ContainmentNone,
		Stdout:  executor.Stream{Data: r.stdout, TotalBytes: int64(len(r.stdout))},
		Command: executor.CommandRecord{Executable: spec.Executable, Argv: []string{filepath.Base(spec.Executable)}, Dir: analysis.RedactedMarker}}
}

type pmdError struct {
	Filename string `json:"filename"`
	Message  string `json:"message"`
	Detail   string `json:"detail"`
}

func pmdReport(t *testing.T, violations map[string]int, processing, configuration []pmdError) []byte {
	t.Helper()
	type violation struct {
		BeginLine int    `json:"beginline"`
		EndLine   int    `json:"endline"`
		Rule      string `json:"rule"`
		Ruleset   string `json:"ruleset"`
	}
	type file struct {
		Filename   string      `json:"filename"`
		Violations []violation `json:"violations"`
	}
	files := []file{}
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for name := range violations {
			if !yield(name) {
				return
			}
		}
	}) {
		files = append(files, file{name, []violation{{violations[name], violations[name], "UnusedLocalVariable", "Best Practices"}}})
	}
	if processing == nil {
		processing = []pmdError{}
	}
	if configuration == nil {
		configuration = []pmdError{}
	}
	body, err := json.Marshal(map[string]any{"formatVersion": 0, "pmdVersion": "7.29.0", "files": files,
		"suppressedViolations": []any{}, "processingErrors": processing, "configurationErrors": configuration})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// TC-1316: PMD parses each file by itself, so a file it could not parse is
// left out of the processed files and named, and the other files keep their
// results. Errors of another kind, an exit code that does not agree with the
// report and a run without one parsed file still fail the task.
func TestPMDLeavesOutUnparsableFiles(t *testing.T) {
	pom := "<project><groupId>example</groupId><artifactId>app</artifactId><version>1</version><properties><maven.compiler.release>8</maven.compiler.release></properties></project>"
	const good, bad = "src/main/java/example/Example.java", "src/test/java/example/ExampleTest.java"
	tree := map[string]string{"pom.xml": pom, good: javaSource, bad: "package example;\nclass ExampleTest { Object o = new Object() { }; }\n"}
	parse := func(name string) pmdError {
		return pmdError{name, "ParseException: Parse exception in file '" + name + "' at line 2, column 7: not a feature of Java 8", "net.sourceforge.pmd.lang.ast.ParseException"}
	}
	for _, c := range []struct {
		name       string
		files      map[string]string
		violations map[string]int
		processing []pmdError
		config     []pmdError
		exit       int
		status     domain.TaskStatus
		reason     string
		processed  []string
		unparsable string
	}{
		{"one unparsable file", tree, map[string]int{good: 4}, []pmdError{parse(bad)}, nil, 5, domain.TaskSucceeded, "", []string{good}, bad},
		{"no errors", tree, map[string]int{good: 4}, nil, nil, 0, domain.TaskSucceeded, "", []string{good, bad}, ""},
		{"every file unparsable", tree, nil, []pmdError{parse(good), parse(bad)}, nil, 5, domain.TaskFailed, "pmd_processing_errors", nil, good + "," + bad},
		{"rule error", tree, nil, []pmdError{{bad, "RuntimeException: rule failed", ""}}, nil, 5, domain.TaskFailed, "pmd_processing_errors", nil, ""},
		{"parse error and rule error", tree, nil, []pmdError{parse(bad), {good, "StackOverflowError: null", ""}}, nil, 5, domain.TaskFailed, "pmd_processing_errors", nil, bad},
		{"configuration error", tree, nil, nil, []pmdError{{"", "rule not found", ""}}, 0, domain.TaskFailed, "pmd_processing_errors", nil, ""},
		{"parse error about an unselected file", tree, nil, []pmdError{parse("src/main/java/example/Other.java")}, nil, 5, domain.TaskFailed, "pmd_processing_errors", nil, ""},
		{"violation in an unparsable file", tree, map[string]int{bad: 2}, []pmdError{parse(bad)}, nil, 5, domain.TaskFailed, "output_unparsed", nil, bad},
		{"exit 5 without errors", tree, nil, nil, nil, 5, domain.TaskFailed, "exit_status_mismatch", nil, ""},
		{"exit 0 with a parse error", tree, nil, []pmdError{parse(bad)}, nil, 0, domain.TaskFailed, "exit_status_mismatch", nil, bad},
		{"exit 1", tree, nil, nil, nil, 1, domain.TaskFailed, "pmd_failed", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			java, _ := fakeJDK(t)
			jar := filepath.Join(t.TempDir(), "pmd-cli-7.29.0.jar")
			if err := os.WriteFile(jar, []byte("not executed\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			analyzer, err := New(PMD, jar, pack.Toolchain{Executable: java, Version: "21"})
			if err != nil {
				t.Fatal(err)
			}
			analyzer.version = "7.29.0"
			fixture := packtest.NewFixture(t, "", c.files, domain.Scope{})
			result := packtest.RunTask(t, analyzer, fixture.Job, PMD, pmdAnswer{pmdReport(t, c.violations, c.processing, c.config), c.exit})
			doc, body := packtest.ReadEnvelope(t, fixture.Job, result, "CODEYE_JAVA_DUMP")
			if result.Status != c.status || result.Reason != c.reason || !slices.Equal(doc.Coverage.ProcessedPaths, c.processed) ||
				doc.Target.Properties[propUnparsableFiles] != c.unparsable ||
				slices.Contains(doc.Limitations, limUnparsable) != (c.unparsable != "") {
				t.Fatalf("result %s/%s processed %v unparsable %q limitations %v\n%s", result.Status, result.Reason,
					doc.Coverage.ProcessedPaths, doc.Target.Properties[propUnparsableFiles], doc.Limitations, body)
			}
			if c.status == domain.TaskSucceeded && (len(doc.ToolErrors) != 0 || len(doc.Observations) != 1 ||
				doc.Coverage.Units[unitUnparsable] != len(c.files)-1-len(c.processed)) {
				t.Fatalf("observations %d tool errors %v units %v\n%s", len(doc.Observations), doc.ToolErrors, doc.Coverage.Units, body)
			}
		})
	}
}
