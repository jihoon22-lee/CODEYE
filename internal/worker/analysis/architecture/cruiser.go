package architecture

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

const cruiserExecution = "dependency-cruiser.check"

// managedCruiserRules is the rule CODEYE runs when the repository declares
// none: a cycle of static imports. A cycle that closes only through a
// dynamic import() (a lazily loaded code-split boundary) has no load-order
// risk and is not reported (viaOnly with dependencyTypesNot, measured with
// 18.8.0: a static cycle next to a dynamic one is still reported through
// one of its own edges).
var managedCruiserRules = []byte(`{"forbidden":[{"name":"no-circular-dependencies","severity":"warn","from":{},"to":{"circular":true,"viaOnly":{"dependencyTypesNot":["dynamic-import"]}}}]}`)

// managedCruiserSelection names the managed rule in rule_pack.selection; the
// name changed with what it reports, so a comparison with runs of the rule
// that also followed dynamic imports sees a different rule context.
const managedCruiserSelection = "no-circular-dependencies:static-imports"

var staticCruiserOptions = map[string]bool{"includeOnly": true, "exclude": true, "doNotFollow": true, "tsPreCompilationDeps": true}

func cruiserRules(body []byte) ([]byte, error) {
	if _, err := domain.CanonicalJSON(body); err != nil {
		return nil, err
	}
	var rules map[string]json.RawMessage
	if err := json.Unmarshal(body, &rules); err != nil || rules == nil {
		return nil, fmt.Errorf("expected a JSON rules object")
	}
	n := 0
	for k, v := range rules {
		switch k {
		case "forbidden", "required":
			var list []struct{ Name string }
			if err := json.Unmarshal(v, &list); err != nil || len(list) > 128 {
				return nil, fmt.Errorf("invalid rule list")
			}
			for _, rule := range list {
				if !ruleName.MatchString(rule.Name) {
					return nil, fmt.Errorf("invalid dependency rule name")
				}
			}
			n += len(list)
		case "allowed":
			var list []json.RawMessage
			if err := json.Unmarshal(v, &list); err != nil || len(list) > 128 {
				return nil, fmt.Errorf("invalid allow list")
			}
			n += len(list)
		case "allowedSeverity":
			var severity string
			if err := json.Unmarshal(v, &severity); err != nil {
				return nil, err
			}
		case "options":
			var options map[string]json.RawMessage
			if err := json.Unmarshal(v, &options); err != nil {
				return nil, err
			}
			for option := range options {
				if !staticCruiserOptions[option] {
					return nil, fmt.Errorf("unsupported dependency resolution option")
				}
			}
			if selected, ok := options["doNotFollow"]; ok {
				// The execution always blocks traversal outside staged sources.
				// Keep declared exclusions that operate inside that boundary.
				var own struct{ Path string }
				if err := json.Unmarshal(selected, &own); err != nil || own.Path == "" || len(own.Path) > 4096 {
					return nil, fmt.Errorf("unsupported doNotFollow options")
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(selected, &fields); err != nil || len(fields) != 1 {
					return nil, fmt.Errorf("unsupported doNotFollow options")
				}
				delete(options, "doNotFollow")
				b, _ := json.Marshal(map[string]string{"path": "^(?:\\.\\.(?:/|$)|node_modules(?:/|$))|(?:" + own.Path + ")"})
				options["doNotFollow"] = b
			}
			b, _ := json.Marshal(options)
			rules[k] = b
		default:
			return nil, fmt.Errorf("unsupported dependency rules property")
		}
	}
	if n == 0 {
		return nil, fmt.Errorf("no dependency rules declared")
	}
	if _, found := rules["options"]; !found {
		rules["options"] = json.RawMessage(`{}`)
	}
	var options map[string]json.RawMessage
	_ = json.Unmarshal(rules["options"], &options)
	if options == nil {
		options = map[string]json.RawMessage{}
	}
	if _, ok := options["doNotFollow"]; !ok {
		options["doNotFollow"] = json.RawMessage(`{"path":"^(?:\\.\\.(?:/|$)|node_modules(?:/|$))"}`)
	}
	rules["options"], _ = json.Marshal(options)
	return json.Marshal(rules)
}

func (a *Analyzer) runCruiser(ctx context.Context, run *anypack.Run, runner executor.Runner, stage string, files []source.Entry, doc *obsdoc.Document, outcome *anypack.Outcome) {
	e, body, err := configuration(run.Job, ".dependency-cruiser.json", ".dependency-cruiser.js", ".dependency-cruiser.cjs", ".dependency-cruiser.mjs", ".dependency-cruiser.ts", ".dependency-cruiser.cts", ".dependency-cruiser.mts")
	if err != nil {
		outcome.Fail(domain.TaskFailed, "dependency_graph_configuration_unreadable", obsdoc.ExitNotRun)
		return
	}
	if e.Path == "" {
		body = managedCruiserRules
		doc.RulePack.Selection = append(doc.RulePack.Selection, managedCruiserSelection)
	} else if e.Path != ".dependency-cruiser.json" {
		outcome.Fail(domain.TaskUnsupported, "dependency_cruiser_executable_configuration", obsdoc.ExitNotRun)
		return
	} else {
		doc.RulePack.RepositoryConfig = obsdoc.RepoConfigHonored
		doc.RulePack.ConfigFiles = append(doc.RulePack.ConfigFiles, obsdoc.ConfigFile{Path: e.Path, SHA256: e.SHA256})
	}
	rules, err := cruiserRules(body)
	if err != nil {
		outcome.Fail(domain.TaskUnsupported, "dependency_cruiser_configuration_unsupported", obsdoc.ExitNotRun)
		return
	}
	config, err := run.WriteFile("dependency-rules.json", rules)
	if err != nil {
		outcome.Fail(domain.TaskFailed, "scratch_unavailable", obsdoc.ExitNotRun)
		return
	}
	toolRoot := filepath.Dir(filepath.Dir(filepath.Dir(a.tool.Resolved)))
	if filepath.Base(toolRoot) != "node_modules" {
		outcome.Fail(domain.TaskUnsupported, "dependency_cruiser_layout_unsupported", obsdoc.ExitNotRun)
		return
	}
	// The Node permission model confines reading to the operator tool tree
	// and the staged analysis inputs. No child processes, addons or writes.
	argv := []string{"--permission", "--allow-fs-read=" + toolRoot, "--allow-fs-read=" + run.Dir, a.tool.Executable,
		"--config", config, "--output-type", "json", "--no-cache", "--no-ignore-known", "--", "."}
	env := a.tool.Env(map[string]string{"PREFIX": run.Dir, "npm_config_prefix": run.Dir})
	node, err := anypack.NewTool(a.tool.Interpreter.Executable, nil)
	if err != nil {
		outcome.Fail(domain.TaskUnsupported, pack.ReasonToolUnavailable, obsdoc.ExitNotRun)
		return
	}
	spec := run.Spec(node, env, checkTimeout, checkOutput, 1<<20, argv...)
	spec.Redact = append(spec.Redact, a.tool.Resolved, toolRoot)
	res := runCommand(ctx, runner, run, cruiserExecution, stage, spec, outcome)
	if res == nil {
		return
	}
	if pack.ExitCode(res) != 0 {
		outcome.Fail(domain.TaskFailed, "dependency_cruiser_failed", obsdoc.ExitExecutionError)
		return
	}
	doc.Limitations = append(doc.Limitations, "dependency_resolution_project_sources_only")
	parseCruiser(run, files, doc, outcome, res.Stdout.Data)
}

// cruiseModule is one entry of the cruiser's module list. Besides the cruised
// sources the list holds the dependency targets that were not followed: Node
// core modules ("fs"), packages that did not resolve (nothing is installed
// in the staged project) and paths the doNotFollow option stops at
// (`../package.json`). Those carry coreModule, couldNotResolve,
// matchesDoNotFollow or followable=false (dependency-cruiser 18.8).
type cruiseModule struct {
	Source       string
	Dependencies []struct {
		CouldNotResolve bool
		// Module is the import literal, Resolved the path it resolved to.
		Module, Resolved string
	}
	CouldNotParse      bool
	CoreModule         bool
	CouldNotResolve    bool
	MatchesDoNotFollow bool
	Followable         *bool
}

// target reports a module entry that is a dependency target, not a cruised
// source.
func (m cruiseModule) target() bool {
	return m.CoreModule || m.CouldNotResolve || m.MatchesDoNotFollow || m.Followable != nil && !*m.Followable
}

type cruiseViolation struct {
	From, To, UnresolvedTo, Type string
	Rule                         struct{ Name string }
	// Cycle is the path of a circular rule's violation: the modules after
	// From in import order, the last one From itself (18.8).
	Cycle []struct{ Name string }
}

// maxCycleShown bounds the modules a cycle message lists.
const maxCycleShown = 32

// cycleMembers is the cycle of v in import order starting at From, without
// the closing repeat; nil when v is not a well-formed cycle.
func (v cruiseViolation) cycleMembers() []string {
	if len(v.Cycle) < 1 || v.Cycle[len(v.Cycle)-1].Name != v.From {
		return nil
	}
	members := []string{v.From}
	for _, c := range v.Cycle[:len(v.Cycle)-1] {
		if c.Name == "" || slices.Contains(members, c.Name) {
			return nil
		}
		members = append(members, c.Name)
	}
	return members
}

// canonicalCycle rotates members to start at the smallest path, so every
// edge's report of one cycle names it the same way.
func canonicalCycle(members []string) []string {
	start := 0
	for i, m := range members {
		if m < members[start] {
			start = i
		}
	}
	return append(append([]string{}, members[start:]...), members[:start]...)
}

// cycleMessage is the observation text of a cycle: the rule and the path,
// closed on its first module.
func cycleMessage(rule string, cycle []string) string {
	shown := cycle
	more := ""
	if len(shown) > maxCycleShown {
		shown, more = shown[:maxCycleShown], " -> ... ("+strconv.Itoa(len(cycle))+" modules)"
	}
	return "Dependency rule violated: " + rule + " (cycle: " + strings.Join(shown, " -> ") + more + " -> " + cycle[0] + ")"
}

func parseCruiser(run *anypack.Run, files []source.Entry, doc *obsdoc.Document, outcome *anypack.Outcome, body []byte) {
	var result struct {
		Modules []cruiseModule
		Summary struct {
			Violations   []json.RawMessage
			TotalCruised int
		}
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Modules == nil || result.Summary.Violations == nil ||
		result.Summary.TotalCruised != len(result.Modules) {
		parseFailure(doc, outcome)
		return
	}
	selected := map[string]source.Entry{}
	seen := map[string]bool{}
	for _, f := range files {
		selected[f.Path] = f
	}
	var cruised []cruiseModule
	// targets are the listed import targets that were not followed; a rule
	// may forbid exactly those (a core module, an external package).
	targets := map[string]bool{}
	// One file can be listed twice: as a cruised source and as an import
	// target that was not followed (measured with 18.8: a .mjs file that a
	// TypeScript file imports is followable=false there and is cruised by
	// itself too). The cruised entry is the file's; the target entry says
	// nothing more about it.
	sources := map[string]bool{}
	for _, m := range result.Modules {
		if !m.target() {
			sources[m.Source] = true
		}
	}
	for _, m := range result.Modules {
		_, ok := selected[m.Source]
		if ok && m.target() && sources[m.Source] {
			continue
		}
		if !ok && m.target() {
			// Not a source: a core module, an unresolved package or a path
			// doNotFollow stops at. It is counted, never analyzed.
			doc.Coverage.Units["dependency_targets_not_followed"]++
			targets[m.Source] = true
			continue
		}
		if !ok || seen[m.Source] {
			parseFailure(doc, outcome)
			return
		}
		seen[m.Source] = true
		cruised = append(cruised, m)
	}
	if len(cruised) == 0 {
		outcome.Fail(domain.TaskUnsupported, "dependency_cruiser_no_parsed_sources", obsdoc.ExitConfigurationError)
		return
	}
	for _, m := range cruised {
		if m.CouldNotParse {
			outcome.Fail(domain.TaskFailed, "dependency_cruiser_source_unparsed", obsdoc.ExitConfigurationError)
			continue
		}
		doc.Coverage.ProcessedPaths = append(doc.Coverage.ProcessedPaths, m.Source)
		for _, dep := range m.Dependencies {
			if dep.CouldNotResolve {
				doc.Coverage.Units["dependency_unresolved"]++
			}
		}
	}
	if len(seen) != len(files) && !slices.Contains(doc.Limitations, "dependency_sources_omitted") {
		doc.Limitations = append(doc.Limitations, "dependency_sources_omitted")
	}
	resolver := anypack.NewResolver(run.Job.Snapshot.SnapshotDir, files, nil)
	records := jsonRecords{body: body}
	digest := obsdoc.SHA256Hex(body)
	imports := map[string]map[string]string{}
	for _, m := range cruised {
		imports[m.Source] = map[string]string{}
		for _, d := range m.Dependencies {
			if d.Resolved != "" && d.Module != "" {
				if _, dup := imports[m.Source][d.Resolved]; !dup {
					imports[m.Source][d.Resolved] = d.Module
				}
			}
		}
	}
	// cycles are the cycles already reported, by rule and canonical path:
	// dependency-cruiser reports one cycle again for other edges on it.
	cycles := map[string]bool{}
	for _, raw := range result.Summary.Violations {
		start, end, ok := records.offsets(raw)
		var v cruiseViolation
		if !ok || json.Unmarshal(raw, &v) != nil || !ruleName.MatchString(v.Rule.Name) {
			parseFailure(doc, outcome)
			return
		}
		if !seen[v.From] || (v.To != "" && v.To != v.From && !seen[v.To] && !targets[v.To]) {
			// The violation is reported but cannot be tied to a cruised
			// source; the report must show that it is not represented.
			doc.Coverage.Units["dependency_violation_unmapped"]++
			continue
		}
		literal := v.UnresolvedTo
		if literal == "" && targets[v.To] {
			literal = v.To
		}
		if members := v.cycleMembers(); members != nil && !slices.ContainsFunc(members, func(m string) bool { return !seen[m] }) {
			cycle := canonicalCycle(members)
			key := v.Rule.Name + "\x00" + strings.Join(cycle, "\x00")
			if cycles[key] {
				doc.Coverage.Units["dependency_cycle_repeats_merged"]++
				continue
			}
			cycles[key] = true
			// One observation per cycle, at the import of its first module
			// (the smallest path) of the next one.
			anchor, next := cycle[0], cycle[1%len(cycle)]
			line := cruiseLocation(run.Job.Snapshot.SnapshotDir, selected[anchor], imports[anchor][next])
			observationText(doc, resolver, cruiserExecution, digest, anchor, v.Rule.Name, cycleMessage(v.Rule.Name, cycle), line, start, end)
			continue
		}
		line := cruiseLocation(run.Job.Snapshot.SnapshotDir, selected[v.From], literal)
		observation(doc, resolver, cruiserExecution, digest, v.From, v.Rule.Name, line, start, end)
	}
	if doc.Coverage.Units["dependency_violation_unmapped"] > 0 {
		doc.Limitations = append(doc.Limitations, "dependency_violations_not_represented")
	}
}

// A path reported by the cruiser is not a line citation. Link only a
// distinctive import/require literal with one occurrence in the file.
func cruiseLocation(snapshot string, f source.Entry, target string) int {
	if target == "" || strings.ContainsAny(target, "'\x22\r\n") {
		return 0
	}
	root, err := os.OpenRoot(snapshot)
	if err != nil {
		return 0
	}
	defer root.Close()
	src, err := readEntry(root, f, maxSourceFile)
	if err != nil {
		return 0
	}
	q := regexp.QuoteMeta(target)
	pattern := regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*(?:\(\s*)?|\brequire\s*\(\s*)["']` + q + `["']`)
	position := pattern.FindAllIndex(src, 2)
	if len(position) != 1 {
		return 0
	}
	return 1 + bytes.Count(src[:position[0][0]], []byte("\n"))
}
