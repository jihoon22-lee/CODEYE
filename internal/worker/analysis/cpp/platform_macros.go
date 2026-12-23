package cpp

import (
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
)

// Platform macros (docs/analyzers/c-cpp.md#cppcheck, 결정 A154).
//
// A compiler predefines macros that name its target: the operating system,
// the processor, the data model and the byte order. Cppcheck is not a
// compiler and predefines none of them. In the compile DB mode it checks
// each unit with exactly the macros of its entry, so a header that selects
// its platform code with such a macro reaches its own "#error unknown
// platform" and cppcheck stops reading that unit there
// (preprocessorErrorDirective). Measured with cppcheck 2.13.0 and 2.22.0
// on fmt, libuv and hiredis, whose compile DB CMake wrote: one #error each
// hid most of the analysis and failed the Required task.
//
// The adapter gives cppcheck the macros of the node's own platform, the
// platform --platform=native and target.platform already name. They come
// from the fixed table below, never from a compiler: an entry's compiler
// is not executed and its name is not rendered (RenderedDriver). Only
// target facts are in the table. A compiler identity (__GNUC__, __clang__,
// _MSC_VER) is not: it would select compiler extensions cppcheck cannot
// read.
//
// The macros reach cppcheck as a forced include (--include=<scratch
// header>), not as -D options: measured, both give the same records in the
// compile DB mode. The reduced mode gets none: without a compile DB
// cppcheck tries the configurations of a unit by itself and skips those
// that end in #error (59 configurations on hiredis, no
// preprocessorErrorDirective), and -D options there cut that search to 9
// configurations.
const (
	// PlatformMacrosName is the forced include in the task scratch.
	PlatformMacrosName = "codeye-platform-macros.h"
	// PlatformMacrosVersion names the table below. A change of the table
	// changes what cppcheck reads, so it is recorded in rule_pack.selection.
	PlatformMacrosVersion = "1"
	// PropPlatformMacros is the target property: "<os>/<arch>" of the table
	// row in use, or "none" when the node's platform has no row.
	PropPlatformMacros = "platform_macros"
	// selPlatformMacros is the rule_pack.selection entry prefix.
	selPlatformMacros = "platform-macros="
)

// PlatformMacro is one predefined macro of a platform.
type PlatformMacro struct{ Name, Value string }

func ones(names ...string) []PlatformMacro {
	out := make([]PlatformMacro, 0, len(names))
	for _, n := range names {
		out = append(out, PlatformMacro{n, "1"})
	}
	return out
}

// lp64 is the data model and byte order of the 64-bit little-endian Unix
// targets in the table (GCC and Clang predefine the same values).
var lp64 = append(ones("__LP64__", "_LP64"),
	PlatformMacro{"__CHAR_BIT__", "8"},
	PlatformMacro{"__SIZEOF_SHORT__", "2"},
	PlatformMacro{"__SIZEOF_INT__", "4"},
	PlatformMacro{"__SIZEOF_LONG__", "8"},
	PlatformMacro{"__SIZEOF_LONG_LONG__", "8"},
	PlatformMacro{"__SIZEOF_POINTER__", "8"},
	PlatformMacro{"__SIZEOF_SIZE_T__", "8"},
	PlatformMacro{"__ORDER_LITTLE_ENDIAN__", "1234"},
	PlatformMacro{"__ORDER_BIG_ENDIAN__", "4321"},
	PlatformMacro{"__ORDER_PDP_ENDIAN__", "3412"},
	PlatformMacro{"__BYTE_ORDER__", "1234"},
)

// PlatformMacros returns the table row of a Go platform, nil when there is
// none. A Windows row holds only what every Windows compiler predefines:
// the processor and data model macros of MSVC and MinGW differ, and which
// one an entry means is not known without running its compiler.
func PlatformMacros(goos, goarch string) []PlatformMacro {
	if goarch != "amd64" && goarch != "arm64" {
		return nil
	}
	var out []PlatformMacro
	switch goos {
	case "linux":
		out = ones("__linux__", "__linux", "__gnu_linux__", "__unix__", "__unix", "__ELF__")
	case "darwin":
		out = ones("__APPLE__", "__MACH__")
	case "windows":
		return ones("_WIN32", "_WIN64")
	default:
		return nil
	}
	switch {
	case goarch == "amd64":
		out = append(out, ones("__x86_64__", "__x86_64", "__amd64__", "__amd64")...)
	case goos == "darwin":
		out = append(out, ones("__aarch64__", "__arm64__", "__arm64")...)
	default:
		out = append(out, ones("__aarch64__")...)
	}
	return append(out, lp64...)
}

// RenderPlatformMacros returns the forced include of a Go platform, nil
// when its table row is empty. Every macro is guarded, so a definition the
// compile DB entry gives (-D) wins.
func RenderPlatformMacros(goos, goarch string) []byte {
	macros := PlatformMacros(goos, goarch)
	if len(macros) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("/* CODEYE platform macros " + PlatformMacrosVersion + " for " + goos + "/" + goarch + ". */\n")
	for _, m := range macros {
		b.WriteString("#ifndef " + m.Name + "\n#define " + m.Name + " " + m.Value + "\n#endif\n")
	}
	return []byte(b.String())
}

// applyPlatformMacros records the table row a compile DB mode run uses.
func applyPlatformMacros(doc *obsdoc.Document, goos, goarch string) {
	if len(PlatformMacros(goos, goarch)) == 0 {
		doc.Target.Properties[PropPlatformMacros] = "none"
		return
	}
	doc.Target.Properties[PropPlatformMacros] = goos + "/" + goarch
	doc.RulePack.Selection = append(doc.RulePack.Selection, selPlatformMacros+goos+"/"+goarch+"-v"+PlatformMacrosVersion)
}
