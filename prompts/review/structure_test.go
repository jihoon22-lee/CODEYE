package reviewpack

import (
	"slices"
	"strings"
	"testing"
)

// stageHeadings are the three parts every stage instruction has, in this
// order: how the stage works, what to concentrate on, how to emit the result.
var stageHeadings = []string{"## 단계의 작동", "## 집중할 일", "## 결과 내기"}

// TC-1090: the core, every role file, the exploration and change
// instructions and the investigation's split and perspectives files each
// carry the three parts once and in order, so a model finds the same part
// under the same heading in every request.
func TestStageInstructionsHaveThreeParts(t *testing.T) {
	names := []string{"00-core.md", ExplorationFile, ChangeFile, DefectsFile, ContractsFile, PerspectivesFile}
	for _, role := range Roles {
		names = append(names, roleFiles[role])
	}
	for _, name := range names {
		text := string(mustEmbedded(t, name))
		var lines []string
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, "## ") {
				lines = append(lines, line)
			}
		}
		at := 0
		for _, line := range lines {
			if at < len(stageHeadings) && line == stageHeadings[at] {
				at++
			} else if slices.Contains(stageHeadings, line) {
				t.Errorf("%s: heading %q out of order or repeated", name, line)
			}
		}
		if at != len(stageHeadings) {
			t.Errorf("%s: headings %q, want %q in order", name, lines, stageHeadings)
		}
	}
}
