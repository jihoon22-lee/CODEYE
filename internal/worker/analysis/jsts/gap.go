package jsts

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// GapCodes are the TypeScript diagnostics that say a module, type package or
// project output the program needs is not available: dependency gaps, never
// defects (docs/analyzers/javascript.md#의존성-공백). A snapshot never holds node_modules, so they are the
// normal case for any project with dependencies. Measured with TypeScript
// 6.0.3 (fixtures and the CODEYE web sources without node_modules): 2307,
// 2591, 2593, 2688, 2875, 2882, 6305, 7026. The others are the same messages
// for other module kinds and runtimes (2792 moduleResolution hint, 2580
// node, 2582 test runner, 2867/2868 Bun). 7016 (an untyped JavaScript
// module) is listed for the type-aware ESLint program rule to report, but
// the adapters take it as a limitation, not a gap (UntypedModule).
var GapCodes = []int{2307, 2580, 2582, 2591, 2593, 2688, 2792, 2867, 2868, 2875, 2882, 6305, 7016, 7026}

// IsGap reports a dependency-gap diagnostic code.
func IsGap(code int) bool { return slices.Contains(GapCodes, code) }

// DeprecationCodes are TypeScript 6.0's "option is deprecated and will stop
// functioning in TypeScript 7.0" errors. The options still work in 6.0; tsc
// runs with --ignoreDeprecations 6.0, and the type-aware ESLint program,
// which cannot take that flag, records them as a limitation instead.
var DeprecationCodes = []int{5101, 5107}

// IsDeprecation reports a TypeScript 6 deprecation diagnostic.
func IsDeprecation(code int) bool { return slices.Contains(DeprecationCodes, code) }

// SideEffectAssetCode is TS2882: an import without bindings
// (`import "./x.css"`) names a module the compiler cannot resolve. The
// message is the same for a missing package, a missing file and an existing
// file of a kind the compiler does not read (measured with TypeScript
// 6.0.3), so the diagnostic alone cannot tell them apart.
const SideEffectAssetCode = 2882

// LimAssetImports is the limitation of a run that left side-effect imports of
// existing asset files unresolved without treating them as a dependency gap.
const LimAssetImports = "side_effect_asset_imports_unresolved"

// UntypedModuleCode is TS7016: an import resolved to a JavaScript file (a
// dependency's entry or a project file) that ships no type declarations, so
// the import has type any. The module is there; nothing the program needs
// is missing (a package that is not installed is TS2307, measured with
// TypeScript 6.0.3). The rest of the program keeps its types, and what
// follows from the any (an implicitly typed callback parameter, TS7006) is
// what the repository's own tsc reports under the same tsconfig.
const UntypedModuleCode = 7016

// LimUntypedModules is the limitation of a run whose imports of untyped
// JavaScript modules were left as any without treating them as a
// dependency gap.
const LimUntypedModules = "untyped_modules_as_any"

// UntypedModule reports a TS7016 diagnostic. It stays in GapCodes, so the
// type-aware ESLint program rule still reports it to the adapter, which
// records the limitation instead of a gap.
func UntypedModule(code int) bool { return code == UntypedModuleCode }

var sideEffectSpecifier = regexp.MustCompile(`side-effect import of '([^'\n]*)'`)

// codeExtensions are the file kinds TypeScript resolves and checks itself;
// an existing file of one of them that is still unresolved is not an asset a
// bundler handles.
var codeExtensions = []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}

// localAssetPaths accepts exact aliases and directory prefixes with a
// single target. An unusable rule still shadows any broader rule. A bare
// wildcard cannot establish that a package is a project asset.
func localAssetPaths(mapping map[string][]string, base, configDir string) map[string]string {
	paths := make(map[string]string, len(mapping))
	for key, choices := range mapping {
		if key == "*" || strings.HasSuffix(key, "/") {
			continue
		}
		prefix, wildcard := strings.CutSuffix(key, "/*")
		if strings.Contains(prefix, "*") {
			// A different wildcard could take precedence.
			return nil
		}
		if wildcard {
			key = prefix + "/"
		}
		paths[key] = ""
		if len(choices) != 1 {
			continue
		}
		target, variable := strings.CutSuffix(choices[0], "/*")
		if choices[0] == "*" {
			target, variable = ".", true
		}
		if wildcard != variable || target == "" || strings.Contains(target, "*") || strings.HasSuffix(target, "/") {
			continue
		}
		if rel, ok := resolve(base, configDir, target); ok {
			paths[key] = rel
		}
	}
	return paths
}

func (c *ConfigChain) mappedAsset(spec string) string {
	if c == nil || len(c.assetPaths) == 0 || c.Outside || c.Unreadable ||
		domain.ValidateEvidencePath(spec) != nil || strings.Contains(spec, "*") {
		return ""
	}
	if target, exact := c.assetPaths[spec]; exact {
		return target
	}
	// TypeScript uses the longest matching prefix after an exact match.
	for end := strings.LastIndexByte(spec, '/'); end > 0; end = strings.LastIndexByte(spec[:end], '/') {
		if target, ok := c.assetPaths[spec[:end+1]]; ok {
			if target == "" {
				return ""
			}
			return path.Join(target, spec[end+1:])
		}
	}
	return ""
}

// SideEffectAsset reports an unbound TS2882 import that resolves to a
// non-code file in the snapshot. Bundler queries and fragments are not
// part of the file name. A nil chain only resolves relative imports.
func (c *ConfigChain) SideEffectAsset(code int, rel, message string, files map[string]source.Entry) bool {
	if code != SideEffectAssetCode {
		return false
	}
	m := sideEffectSpecifier.FindStringSubmatch(message)
	if m == nil {
		return false
	}
	spec := m[1]
	if i := strings.IndexAny(spec, "?#"); i >= 0 {
		spec = spec[:i]
	}
	var target string
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		target = path.Join(path.Dir(rel), spec)
	} else {
		target = c.mappedAsset(spec)
		if path.Ext(target) == "" || strings.Contains("/"+target+"/", "/node_modules/") {
			return false
		}
	}
	if target == "." || target == ".." || strings.HasPrefix(target, "../") || strings.HasSuffix(spec, "/") {
		return false
	}
	lower := strings.ToLower(target)
	for _, ext := range codeExtensions {
		if strings.HasSuffix(lower, ext) {
			return false
		}
	}
	e, ok := files[target]
	return ok && e.Kind == "file" && e.ExcludedReason == ""
}
