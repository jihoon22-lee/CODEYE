package cpp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func TestParseMakeVersion(t *testing.T) {
	for in, want := range map[string]string{
		"GNU Make 4.3\nBuilt for x86_64-pc-linux-gnu\n": "4.3",
		"GNU Make 4.4.1\n": "4.4.1",
		"bmake 20200710\n": "",
		"":                 "",
	} {
		got, ok := ParseMakeVersion([]byte(in))
		if got != want || ok != (want != "") {
			t.Fatalf("%q: %q %v", in, got, ok)
		}
	}
}

func TestParseMakeDryRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the dry run is read on POSIX nodes")
	}
	type e = MakeEntry
	for _, tc := range []struct {
		name    string
		out     string
		want    []e
		skipped int
	}{
		{"compile and link in one command (measured: antirez/kilo)",
			"make: Entering directory '/w'\ncc -o kilo kilo.c -Wall -W -pedantic -std=c99\nmake: Leaving directory '/w'\n",
			[]e{{"/w", "kilo.c", []string{"cc", "-Wall", "-W", "-pedantic", "-std=c99", "-c", "kilo.c"}}}, 0},
		{"automake libtool line: the dependency file is a shell variable, the compile is literal (measured: jqlang/jq)",
			"echo \"  CC      \" src/util.lo;depbase=`echo src/util.lo | sed 's|[^/]*$|.deps/&|;s|\\.lo$||'`;\\\n" +
				"/bin/bash ./libtool --silent --tag=CC   --mode=compile gcc -DPACKAGE_STRING=\\\"jq\\ 1\\\" -I. -I../.. -g -O2 -MT src/util.lo -MD -MP -MF $depbase.Tpo -c -o src/util.lo ../../src/util.c &&\\\n" +
				"mv -f $depbase.Tpo $depbase.Plo\n" +
				"/bin/bash ./libtool --silent --tag=CC --mode=link gcc -o libjq.la src/util.lo\n",
			[]e{{"/w", "../../src/util.c", []string{"gcc", `-DPACKAGE_STRING="jq 1"`, "-I.", "-I../..", "-g", "-O2", "-c", "../../src/util.c"}}}, 0},
		{"recursive make and cd change the directory",
			"make[1]: Entering directory '/w/lib'\ngcc -Iinc -c a.c -o a.o\nmake[1]: Leaving directory '/w/lib'\ncd sub && g++ -std=c++17 -c b.cc\ncc -c c.c\n",
			[]e{{"/w/lib", "a.c", []string{"gcc", "-Iinc", "-c", "a.c"}}, {"/w/sub", "b.cc", []string{"g++", "-std=c++17", "-c", "b.cc"}}, {"/w", "c.c", []string{"cc", "-c", "c.c"}}}, 0},
		{"a command the shell computes is counted, not guessed",
			"gcc `pkg-config --cflags gtk` -c a.c\nfor f in a.c b.c; do gcc -c $f; done\ngcc $(CFLAGS_X) -c b.c\ngcc -c *.c\ncd $(dirname x) && gcc -c hidden.c\n",
			nil, 4},
		{"wrappers, cross compilers, environment, redirection, shell keywords",
			"CCACHE_DIR=/x ccache arm-none-eabi-gcc-12 -mthumb -c a.c 2>&1 > log.txt\nif clang++-18 -include pre.h -c b.cpp; then echo ok; fi\n",
			[]e{{"/w", "a.c", []string{"arm-none-eabi-gcc-12", "-mthumb", "-c", "a.c"}}, {"/w", "b.cpp", []string{"clang++-18", "-include", "pre.h", "-c", "b.cpp"}}}, 0},
		{"link, archive and other tools are not compiles",
			"gcc -o prog a.o b.o -lm\nar rcs lib.a a.o\necho gcc -c x.c > /dev/null\ngo build ./...\n# gcc -c y.c\n", nil, 0},
		{"automake's source lookup is decided without the shell",
			"gcc -I. -c -o a.o `test -f 'src/a.c' || echo '/s/'`src/a.c\ngcc -c `test -f 'here.c' || echo '/s/'`here.c\ngcc -c `test -f 'x.c' || echo '/s/'`y.c\n",
			[]e{{"/w", "/s/src/a.c", []string{"gcc", "-I.", "-c", "/s/src/a.c"}}, {"/w", "here.c", []string{"gcc", "-c", "here.c"}}}, 1},
		{"several sources in one command",
			"cc -O2 -D NAME=1 a.c b.c -o prog\n",
			[]e{{"/w", "a.c", []string{"cc", "-O2", "-D", "NAME=1", "-c", "a.c"}}, {"/w", "b.c", []string{"cc", "-O2", "-D", "NAME=1", "-c", "b.c"}}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, skipped := ParseMakeDryRun(tc.out, "/w", func(abs string) bool { return abs == "/w/here.c" })
			if skipped != tc.skipped || len(got) != len(tc.want) {
				t.Fatalf("entries %+v skipped %d", got, skipped)
			}
			for i := range got {
				if got[i].Directory != tc.want[i].Directory || got[i].File != tc.want[i].File || !slices.Equal(got[i].Arguments, tc.want[i].Arguments) {
					t.Fatalf("entry %d: %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestGenerationPlanOutsideCMake(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the dry run is read on POSIX nodes")
	}
	const c = "int f(void) { return 0; }\n"
	for _, tc := range []struct {
		name      string
		files     map[string]string
		generator string
		want      []genProject
	}{
		{"Makefile", map[string]string{"Makefile": "all:\n", "a.c": c}, GeneratorMake, []genProject{{".", KindMake}}},
		{"autotools wins over a Makefile beside it", map[string]string{"configure.ac": "AC_INIT\n", "Makefile": "all:\n", "Makefile.am": "\n", "src/a.c": c}, GeneratorMake, []genProject{{".", KindAutotools}}},
		{"outermost only", map[string]string{"GNUmakefile": "all:\n", "sub/Makefile": "all:\n", "sub/a.c": c}, GeneratorMake, []genProject{{".", KindMake}}},
		{"a CMake project anywhere keeps the CMake generation", map[string]string{"Makefile": "all:\n", "a.c": c, "lib/CMakeLists.txt": "project(l C)\n", "lib/l.c": c}, GeneratorCMake, []genProject{{"lib", KindCMake}}},
		{"data directories are not projects", map[string]string{"vendor/z/Makefile": "all:\n", "vendor/z/z.c": c, "src/a.c": c}, "", nil},
		{"snapshot compile DB wins", map[string]string{"Makefile": "all:\n", "a.c": c, CompileDBName: `[{"directory":"/b","file":"a.c","arguments":["cc","-c","a.c"]}]`}, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, tc.files, domain.Scope{})
			generator, got, err := generationPlan(fx.Job)
			if err != nil || generator != tc.generator || !slices.Equal(got, tc.want) {
				t.Fatalf("plan %q %v %v, want %q %v", generator, got, err, tc.generator, tc.want)
			}
		})
	}
}

// cannedRunner answers by program name: the make family is never started.
type cannedRunner struct {
	t      *testing.T
	dryRun string
	exit   int
	names  []string
}

func (c *cannedRunner) Run(_ context.Context, spec executor.Spec) executor.Result {
	name := filepath.Base(spec.Executable) + " " + strings.Join(spec.Args, " ")
	c.names = append(c.names, name)
	out, exit := "", 0
	switch {
	case name == "make --version":
		out = "GNU Make 4.3\n"
	case name == "make -n -w -k":
		out, exit = strings.ReplaceAll(c.dryRun, "{DIR}", "[REDACTED]"), c.exit
	default:
		c.t.Fatalf("unexpected program %q", name)
	}
	return executor.Result{Status: executor.StatusExited, ExitCode: &exit, Stdout: executor.Stream{Data: []byte(out), TotalBytes: int64(len(out))}}
}

func fakeTool(t *testing.T, names ...string) string {
	t.Helper()
	bin := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func TestMakeGenerationOutcomes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the dry run is read on POSIX nodes")
	}
	ctx := context.Background()
	files := map[string]string{"Makefile": "all: prog\n", "src/a.c": "#include \"a.h\"\nint f(void) { return A; }\n", "inc/a.h": "#define A 1\n", "src/b.c": "int g(void) { return 2; }\n"}
	const both = "make: Entering directory '{DIR}'\ncc -Iinc -c src/a.c -o a.o\ncc -I{DIR}/inc -c src/b.c -o b.o\ncc -o prog a.o b.o\nmake: Leaving directory '{DIR}'\n"
	for _, tc := range []struct {
		name    string
		dryRun  string
		exit    int
		status  domain.TaskStatus
		reason  string
		entries int
		lims    []string
		input   []string
	}{
		{"every compile is read", both, 0, domain.TaskSucceeded, "", 2,
			[]string{LimGenerated, LimGeneratorMake}, []string{LimGenerated, LimGeneratorMake}},
		{"a command the shell computes is left out and said", "cc -Iinc -c src/a.c\ncc `sdl2-config --cflags` -c src/b.c\n", 0, domain.TaskSucceeded, "", 1,
			[]string{LimCommandsSkipped, LimGenerated, LimGeneratorMake}, []string{LimGenerated, LimGeneratorMake, LimCommandsSkipped}},
		{"make errors keep the commands that were printed", "cc -Iinc -c src/a.c\n", 2, domain.TaskSucceeded, "", 1,
			[]string{LimDryRunErrors, LimGenerated, LimGeneratorMake}, []string{LimGenerated, LimGeneratorMake, LimDryRunErrors}},
		{"no compiler command", "go build ./...\n", 0, domain.TaskUnsupported, ReasonNoCompileCommands, 0,
			[]string{LimGeneratorMake}, []string{LimGenerationUnavailable}},
		{"make fails without a command", "", 2, domain.TaskFailed, ReasonGenerationFailed, 0,
			[]string{LimGeneratorMake}, []string{LimGenerationFailed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t, files, domain.Scope{})
			runner := &cannedRunner{t: t, dryRun: tc.dryRun, exit: tc.exit}
			res := Generate(ctx, fx.Job, runner, GenerateConfig{ToolPath: fakeTool(t, "make")})
			if res.Status != tc.status || res.Reason != tc.reason || !slices.Equal(res.Limitations, tc.lims) {
				t.Fatalf("result %s %s %v", res.Status, res.Reason, res.Limitations)
			}
			var rec Generation
			b, err := os.ReadFile(generationPath(fx.Job.Scratch))
			if err != nil || json.Unmarshal(b, &rec) != nil || rec.Generator != GeneratorMake || rec.Version != "4.3" || len(rec.Projects) != 1 ||
				rec.Projects[0].Kind != KindMake || rec.Projects[0].Entries != tc.entries || rec.Projects[0].OK != (tc.entries > 0) {
				t.Fatalf("record %s %v", b, err)
			}
			if len(rec.Inputs) != 1 || rec.Inputs[0].Path != "Makefile" {
				t.Fatalf("inputs %+v", rec.Inputs)
			}
			l, _ := layoutOf(fx.Job)
			src, broken := compileDBs(fx.Job, l)
			if broken != "" || !slices.Equal(src.Limitations, tc.input) || src.Generated != (tc.entries > 0) {
				t.Fatalf("analyzer input %+v %q", src, broken)
			}
			if tc.entries == 0 {
				return
			}
			// The analyzers map the entries like any compile DB: the masked
			// workspace root was put back, relative includes resolve.
			m, err := MapDBs(src.DBs, src.Data, l.Files, func(string) bool { return true })
			if err != nil || len(m.Units) != tc.entries || m.RootUnknown || m.Units[0].Rel != "src/a.c" {
				t.Fatalf("mapping %+v %v", m, err)
			}
			if src.Generator != GeneratorMake {
				t.Fatalf("generator %q", src.Generator)
			}
		})
	}
}

func TestMakeGenerationWithoutTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the dry run is read on POSIX nodes")
	}
	ctx := context.Background()
	const c = "int f(void) { return 0; }\n"
	fx := newFixture(t, map[string]string{"Makefile": "all:\n", "a.c": c}, domain.Scope{})
	res := Generate(ctx, fx.Job, failRunner{t}, GenerateConfig{ToolPath: t.TempDir()})
	if res.Status != domain.TaskUnsupported || res.Reason != ReasonBuildToolNotConfigured || !slices.Equal(res.Limitations, []string{LimMakeNotFound}) {
		t.Fatalf("result %+v", res)
	}
	// An autotools project without a committed configure needs autoreconf.
	fx = newFixture(t, map[string]string{"configure.ac": "AC_INIT\n", "Makefile.am": "\n", "a.c": c}, domain.Scope{})
	runner := &cannedRunner{t: t}
	res = Generate(ctx, fx.Job, runner, GenerateConfig{ToolPath: fakeTool(t, "make", "sh")})
	if res.Status != domain.TaskUnsupported || res.Reason != ReasonBuildToolNotConfigured || !slices.Equal(res.Limitations, []string{LimAutoreconfNotFound, LimGeneratorMake}) {
		t.Fatalf("result %+v", res)
	}
	if !slices.Equal(runner.names, []string{"make --version"}) {
		t.Fatalf("started %v", runner.names)
	}
}

// The grant gates the dry run like the CMake configure step, and the planned
// task says which generation it is.
func TestMakeGenerationPlanAndGrant(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the dry run is read on POSIX nodes")
	}
	ctx := context.Background()
	fx := newFixture(t, map[string]string{"Makefile": "all:\n", "a.c": "int f(void) { return 0; }\n"}, domain.Scope{})
	h, err := WrapGeneration(staticPlanner{[]string{ClangTidyName}}, GenerationHandlerConfig{Consumer: true, Generate: GenerateConfig{ToolPath: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.Plan(ctx, fx.Job)
	if err != nil || len(plan) != 2 || plan[0].Key != GenerateTaskKey || !strings.Contains(plan[0].Title, "make dry run") {
		t.Fatalf("plan %+v %v", plan, err)
	}
	res := h.Run(ctx, fx.Job, plan[0], failRunner{t})
	if res.Status != domain.TaskUnsupported || res.Reason != pack.ReasonRepositoryCodeNotAllowed || !slices.Contains(res.Limitations, LimGenerationNotAllowed) {
		t.Fatalf("result %+v", res)
	}
	l, _ := layoutOf(fx.Job)
	if src, broken := compileDBs(fx.Job, l); broken != "" || !slices.Equal(src.Limitations, []string{LimGenerationNotAllowed}) {
		t.Fatalf("analyzer input %+v %q", src, broken)
	}
}

// realMakeGeneration runs the dry run with the operator-style tool path
// CODEYE_TEST_BUILD_TOOL_PATH (make, sh, and autoreconf with a C compiler
// for the autotools case).
func realMakeGeneration(t *testing.T, files map[string]string, need ...string) (fixture, analysis.TaskResult) {
	t.Helper()
	toolPath := os.Getenv("CODEYE_TEST_BUILD_TOOL_PATH")
	if runtime.GOOS == "windows" || toolPath == "" {
		t.Skip("set CODEYE_TEST_BUILD_TOOL_PATH to a tool path with make")
	}
	for _, n := range append([]string{"make"}, need...) {
		if findIn(toolDirs(toolPath), n) == "" {
			t.Skipf("CODEYE_TEST_BUILD_TOOL_PATH has no %s", n)
		}
	}
	fx := newFixture(t, files, domain.Scope{})
	fx.Job.AllowRepositoryCode = true
	h, err := WrapGeneration(staticPlanner{[]string{CppcheckName}}, GenerationHandlerConfig{Consumer: true, Generate: GenerateConfig{ToolPath: toolPath}})
	if err != nil {
		t.Fatal(err)
	}
	return fx, h.Run(context.Background(), fx.Job, makeGenerationSpec(), &recordingRunner{inner: &executor.Executor{}})
}

func noBuildOutput(t *testing.T, root string) {
	t.Helper()
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (strings.HasSuffix(p, ".o") || strings.HasSuffix(p, ".a") || strings.HasSuffix(p, ".so") || strings.HasSuffix(p, ".lo")) {
			t.Fatalf("build output %s", p)
		}
		return nil
	})
}

func TestRealMakeDryRunGeneration(t *testing.T) {
	fx, res := realMakeGeneration(t, map[string]string{
		"Makefile":     "CFLAGS = -Wall -Iinc -DMODE=2\nOBJS = src/a.o src/b.o\nprog: $(OBJS)\n\t$(CC) -o $@ $(OBJS)\n%.o: %.c\n\t$(CC) $(CFLAGS) -c $< -o $@\nsub:\n\t$(MAKE) -C lib\n",
		"src/a.c":      "#include \"a.h\"\nint f(void) { return A + MODE; }\n",
		"src/b.c":      "int g(void) { return 2; }\n",
		"inc/a.h":      "#define A 1\n",
		"lib/Makefile": "all:\n\tcc -c l.c\n",
		"lib/l.c":      "int l(void) { return 3; }\n",
	})
	if res.Status != domain.TaskSucceeded || !slices.Contains(res.Limitations, LimGeneratorMake) || !slices.Contains(res.Limitations, pack.LimRepositoryCodeExecuted) {
		t.Fatalf("generation %s %s %v", res.Status, res.Reason, res.Limitations)
	}
	ws := fx.Job.Snapshot.WorkspaceDir
	noBuildOutput(t, ws)
	l, _ := layoutOf(fx.Job)
	src, broken := compileDBs(fx.Job, l)
	if broken != "" || !src.Generated || src.Generator != GeneratorMake || len(src.DBs) != 1 {
		t.Fatalf("analyzer input %+v %q", src, broken)
	}
	m, err := MapDBs(src.DBs, src.Data, l.Files, func(string) bool { return true })
	if err != nil || len(m.Units) != 2 || m.Units[0].Rel != "src/a.c" || m.Units[1].Rel != "src/b.c" {
		t.Fatalf("mapping %+v %v", m, err)
	}
}

func TestRealAutotoolsDryRunGeneration(t *testing.T) {
	fx, res := realMakeGeneration(t, map[string]string{
		"configure.ac": "AC_INIT([demo],[1.0])\nAM_INIT_AUTOMAKE([foreign subdir-objects])\nAC_PROG_CC\nAC_CONFIG_HEADERS([config.h])\nAC_CONFIG_FILES([Makefile])\nAC_OUTPUT\n",
		"Makefile.am":  "bin_PROGRAMS = demo\ndemo_SOURCES = src/main.c src/util.c\ndemo_CPPFLAGS = -I$(top_srcdir)/inc\n",
		"src/main.c":   "#include <config.h>\n#include \"util.h\"\nint main(void) { return util(); }\n",
		"src/util.c":   "#include \"util.h\"\nint util(void) { return 0; }\n",
		"inc/util.h":   "int util(void);\n",
	}, "sh", "autoreconf", "automake", "cc")
	if res.Status != domain.TaskSucceeded || !slices.Contains(res.Limitations, LimGeneratorAutotools) {
		t.Fatalf("generation %s %s %v", res.Status, res.Reason, res.Limitations)
	}
	ws := fx.Job.Snapshot.WorkspaceDir
	noBuildOutput(t, ws)
	if _, err := os.Stat(filepath.Join(ws, GeneratedBuildDir, "0", "config.h")); err != nil {
		t.Fatalf("configured header: %v", err)
	}
	l, _ := layoutOf(fx.Job)
	src, broken := compileDBs(fx.Job, l)
	if broken != "" || !src.Generated || len(src.DBs) != 1 || !slices.Contains(src.Limitations, LimGeneratorAutotools) {
		t.Fatalf("analyzer input %+v %q", src, broken)
	}
	m, err := MapDBs(src.DBs, src.Data, l.Files, func(string) bool { return true })
	if err != nil || len(m.Units) != 2 || m.Units[0].Rel != "src/main.c" {
		t.Fatalf("mapping %+v %v", m, err)
	}
}
