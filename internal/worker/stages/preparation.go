package stages

import (
	"path"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// A module may use its own lock file or a parent workspace's. Keep both.
var preparationFiles = []string{"go.mod", "go.sum", "go.work", "go.work.sum", "Cargo.toml", "Cargo.lock", "pyproject.toml", "requirements.txt", "Pipfile.lock", "poetry.lock", "uv.lock", "package.json", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "pom.xml", "gradle.lockfile", "build.gradle", "build.gradle.kts", "CMakeLists.txt", "conan.lock", "vcpkg.json"}

func (a *attempt) preparation(commands []stagedoc.Command, recipes []guide.Entry) *stagedoc.Preparation {
	if a.job.Revision == nil || a.site == nil || a.site.code != "" {
		return nil
	}
	byID := map[string]stagedoc.Command{}
	for _, c := range commands {
		byID[c.ID] = c
	}
	p := &stagedoc.Preparation{Units: []stagedoc.PreparedUnit{}}
	for _, e := range a.before.List("environment.components") {
		if e.Str("kind") == "documents" {
			continue
		}
		root := path.Clean(e.Str("path"))
		if a.places.original(root) {
			root = path.Dir(root)
		}
		u := stagedoc.PreparedUnit{Root: root, Component: e.Str("id"), Manifests: map[string]string{}, Commands: []string{}}
		for dir := root; ; dir = path.Dir(dir) {
			for _, base := range preparationFiles {
				name := path.Join(dir, base)
				if sum, ok := a.places.sha(name); ok {
					u.Manifests[name] = sum
				}
			}
			if dir == path.Dir(dir) {
				break
			}
		}
		for _, recipe := range recipes {
			if recipe.Str("component_id") != u.Component {
				continue
			}
			for _, id := range recipe.Strs("evidence") {
				if _, ok := byID[id]; ok {
					u.Commands = append(u.Commands, id)
				}
			}
		}
		u.State = stagedoc.PreparedState(u.Commands, byID)
		p.Units = append(p.Units, u)
	}
	p.ID = inputHash(a.job.Snapshot.Digest, a.job.AttemptID, a.job.Epoch, a.job.Revision, p.Units)
	return p
}

func usesPreparation(stage string) bool {
	return slices.Contains([]domain.Stage{domain.StageStaticAnalysis, domain.StageTest, domain.StageApp, domain.StageLoad}, domain.Stage(stage))
}

func (a *attempt) tellPreparation(stage string, f *facts) {
	if a.job.Revision == nil || !usesPreparation(stage) {
		return
	}
	if a.prepared == nil || a.site == nil || a.site.code != "" {
		f.add("빌드의 실행 환경", "재사용할 사본을 확인하지 못했다. 실행할 위치와 준비 상태를 다시 확인한다.")
		return
	}
	var lines []string
	for _, u := range a.prepared.Units {
		lines = append(lines, jsonLine(u))
	}
	f.add("빌드와 같은 작업 사본 · 실행 단위와 근거 (executed는 명령 성공, started는 준비 응답 확인, unverified는 미확인)", lines...)
}
