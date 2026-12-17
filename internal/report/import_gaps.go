package report

import (
	"sort"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
)

// GapRepositoryImportUnresolved: a JS/TS task did not judge the files that
// import a file of the repository that did not resolve (a generated module,
// a build output). The subject names the task, the specifier as written and
// the first importing file, and when more files import it, their number:
// "tsc.m06 · ./generated/x.js · src/doctor.ts · +2".
const GapRepositoryImportUnresolved = "repository_import_unresolved"

// importGapSubjects are the gap subjects of a task's unresolved repository
// imports, one per specifier in specifier order, the importing files in path
// order (the envelope lists them so).
func importGapSubjects(taskKey string, units []obsdoc.UnitGap) []string {
	files := map[string][]string{}
	for _, u := range units {
		if u.Scope == obsdoc.UnitScopeImport {
			files[u.Unit] = append(files[u.Unit], u.Path)
		}
	}
	specs := make([]string, 0, len(files))
	for s := range files {
		specs = append(specs, s)
	}
	sort.Strings(specs)
	var out []string
	for _, s := range specs {
		fs := files[s]
		sort.Strings(fs)
		subject := taskKey + " · " + s + " · " + fs[0]
		if len(fs) > 1 {
			subject += " · +" + strconv.Itoa(len(fs)-1)
		}
		out = append(out, strings.TrimSpace(subject))
	}
	return out
}
