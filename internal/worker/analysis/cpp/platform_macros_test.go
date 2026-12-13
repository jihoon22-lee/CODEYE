package cpp

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
)

// TC-1329: the platform macro table (결정 A154) names target facts only,
// has no row for a platform nobody measured or decided, and renders a
// header in which a compile DB entry's own definition wins.
func TestPlatformMacrosTable(t *testing.T) {
	names := func(goos, goarch string) []string {
		var out []string
		for _, m := range PlatformMacros(goos, goarch) {
			out = append(out, m.Name)
		}
		return out
	}
	identity := regexp.MustCompile(`^(__GNUC|__clang|_MSC_|__MINGW|__INTEL|__VERSION__|__cplusplus|__STDC)`)
	for _, p := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}, {"windows", "arm64"}} {
		got := names(p[0], p[1])
		if len(got) == 0 {
			t.Fatalf("%s/%s has no row", p[0], p[1])
		}
		seen := map[string]bool{}
		for _, m := range PlatformMacros(p[0], p[1]) {
			if seen[m.Name] || m.Value == "" || identity.MatchString(m.Name) || !regexp.MustCompile(`^_[A-Za-z_][A-Za-z0-9_]*$`).MatchString(m.Name) {
				t.Fatalf("%s/%s: macro %+v is repeated, empty, not reserved or a compiler identity", p[0], p[1], m)
			}
			seen[m.Name] = true
		}
		header := string(RenderPlatformMacros(p[0], p[1]))
		for _, n := range got {
			if !strings.Contains(header, "#ifndef "+n+"\n#define "+n+" ") {
				t.Fatalf("%s/%s: %s is not guarded in\n%s", p[0], p[1], n, header)
			}
		}
		if strings.Count(header, "#define ") != len(got) || strings.Count(header, "#endif\n") != len(got) {
			t.Fatalf("%s/%s header:\n%s", p[0], p[1], header)
		}
	}
	// The macros the measured #error directives test (fmt, libuv, hiredis).
	for _, want := range []string{"__linux__", "__unix__", "__x86_64__", "__LP64__", "__SIZEOF_POINTER__", "__BYTE_ORDER__", "__ORDER_LITTLE_ENDIAN__", "__ORDER_BIG_ENDIAN__"} {
		if !slices.Contains(names("linux", "amd64"), want) {
			t.Fatalf("linux/amd64 lacks %s", want)
		}
	}
	if got := names("linux", "arm64"); !slices.Contains(got, "__aarch64__") || slices.Contains(got, "__x86_64__") {
		t.Fatalf("linux/arm64: %v", got)
	}
	if got := names("darwin", "arm64"); !slices.Contains(got, "__APPLE__") || slices.Contains(got, "__linux__") || slices.Contains(got, "__unix__") {
		t.Fatalf("darwin/arm64: %v", got)
	}
	// Windows: only what MSVC and MinGW both predefine.
	if got := names("windows", "amd64"); !slices.Equal(got, []string{"_WIN32", "_WIN64"}) {
		t.Fatalf("windows/amd64: %v", got)
	}
	for _, p := range [][2]string{{"freebsd", "amd64"}, {"linux", "riscv64"}, {"linux", "386"}, {"windows", "386"}, {"", ""}} {
		if PlatformMacros(p[0], p[1]) != nil || RenderPlatformMacros(p[0], p[1]) != nil {
			t.Fatalf("%s/%s must have no row", p[0], p[1])
		}
	}
	doc := obsdoc.Document{}
	doc.Target.Properties = map[string]string{}
	applyPlatformMacros(&doc, "freebsd", "amd64")
	if doc.Target.Properties[PropPlatformMacros] != "none" || len(doc.RulePack.Selection) != 0 {
		t.Fatalf("a platform without a row: %+v %v", doc.Target.Properties, doc.RulePack.Selection)
	}
	applyPlatformMacros(&doc, "linux", "arm64")
	if doc.Target.Properties[PropPlatformMacros] != "linux/arm64" || !slices.Equal(doc.RulePack.Selection, []string{"platform-macros=linux/arm64-v" + PlatformMacrosVersion}) {
		t.Fatalf("linux/arm64: %+v %v", doc.Target.Properties, doc.RulePack.Selection)
	}
}

// includeArg returns the --include value of a check argv and its index.
func includeArg(args []string) (string, int) {
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, "--include="); ok {
			return v, i
		}
	}
	return "", -1
}

// TC-1330: the compile DB mode gives cppcheck the platform macros as a
// forced include in the task scratch and records the row; the reduced mode
// gives none and records nothing.
func TestCppcheckPlatformMacrosByMode(t *testing.T) {
	e := loadExpected(t)
	want := string(RenderPlatformMacros(runtime.GOOS, runtime.GOARCH))
	selection := selPlatformMacros + runtime.GOOS + "/" + runtime.GOARCH + "-v" + PlatformMacrosVersion
	for _, tc := range []struct {
		name string
		db   bool
	}{{"clean_unit", true}, {"clean_unit_reduced", false}} {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := e.Cases[tc.name]
			if !ok || c.Cppcheck == nil {
				t.Fatalf("fixture case %s", tc.name)
			}
			_, doc, r := replayCppcheck(t, caseFiles(t, c), caseScope(c), captures(t, tc.name, CppcheckTool), nil)
			args := r.specs[len(r.specs)-1].Args
			header, at := includeArg(args)
			mode := doc.Target.Properties["mode"]
			if !tc.db {
				if mode != modeReduced || at >= 0 || doc.Target.Properties[PropPlatformMacros] != "" || slices.ContainsFunc(doc.RulePack.Selection, func(s string) bool { return strings.HasPrefix(s, selPlatformMacros) }) {
					t.Fatalf("the reduced mode must not get platform macros: %v %+v %v", args, doc.Target.Properties, doc.RulePack.Selection)
				}
				return
			}
			if mode != modeCompileDB {
				t.Fatalf("mode %q", mode)
			}
			if want == "" {
				if at >= 0 || doc.Target.Properties[PropPlatformMacros] != "none" {
					t.Fatalf("no row for this platform: %v %+v", args, doc.Target.Properties)
				}
				return
			}
			project := args[len(args)-1]
			if at != len(args)-2 || !strings.HasPrefix(project, "--project=") || filepath.Dir(header) != filepath.Dir(strings.TrimPrefix(project, "--project=")) || filepath.Base(header) != PlatformMacrosName {
				t.Fatalf("argv %v", args)
			}
			if b, err := os.ReadFile(header); err != nil || string(b) != want {
				t.Fatalf("header %v:\n%s", err, b)
			}
			if doc.Target.Properties[PropPlatformMacros] != runtime.GOOS+"/"+runtime.GOARCH || !slices.Contains(doc.RulePack.Selection, selection) ||
				!slices.Equal(doc.RulePack.Selection[:len(CppcheckSelection)], CppcheckSelection) || doc.RulePack.Version != CppcheckRulePackVersion {
				t.Fatalf("envelope record: %+v %+v", doc.Target.Properties, doc.RulePack)
			}
		})
	}
}

// platformMacroFiles: a header that selects its platform code with a
// compiler-predefined macro and stops with #error otherwise, like the
// platform headers of fmt, libuv and hiredis.
var platformMacroFiles = map[string]string{
	CompileDBName: `[{"directory":"/build/project","file":"src/main.c","arguments":["cc","-I.","-c","src/main.c"]}]`,
	"platform.h":  "#if defined(__linux__) || defined(__APPLE__) || defined(_WIN32)\n#define PLATFORM_KNOWN 1\n#else\n#error \"Unknown platform\"\n#endif\n",
	"src/main.c":  "#include \"platform.h\"\nint known(void) { return PLATFORM_KNOWN; }\n",
}

func checkPlatformMacroRun(t *testing.T, doc obsdoc.Document) {
	t.Helper()
	if doc.Outcome.TaskStatus != domain.TaskSucceeded || !slices.Equal(doc.Coverage.ProcessedPaths, []string{"src/main.c"}) || len(doc.ToolErrors) != 0 ||
		slices.Contains(doc.Limitations, LimUnparsable) || slices.Contains(doc.Limitations, "unattributed_parse_error") {
		t.Fatalf("the platform header stopped the unit: outcome %+v, coverage %+v, tool errors %+v, limitations %v", doc.Outcome, doc.Coverage, doc.ToolErrors, doc.Limitations)
	}
}

// TC-1331: with the real tool, a unit whose header tests a platform macro
// is read to its end (no preprocessorErrorDirective).
func TestRealCppcheckPlatformMacros(t *testing.T) {
	cc := optionalTool("CODEYE_TEST_CPPCHECK")
	if cc == "" {
		t.Skip("set CODEYE_TEST_CPPCHECK to run this real-tool test")
	}
	a, err := NewCppcheck(Config{Executable: cc})
	if err != nil {
		t.Fatal(err)
	}
	r := runReal(t, a, platformMacroFiles, domain.Scope{})
	checkPlatformMacroRun(t, r.doc)
	r.capture(t, "platform_macros")
}

// TC-1331 in CI: the same case on the captured streams.
func TestReplayCppcheckPlatformMacros(t *testing.T) {
	_, doc, _ := replayCppcheck(t, platformMacroFiles, domain.Scope{}, captures(t, "platform_macros", CppcheckTool), nil)
	checkPlatformMacroRun(t, doc)
}
