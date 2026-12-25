package space

import "slices"

// developerTools are the programs FindTools looks for: the build and run
// tools of the languages an analysis meets, and the services an app may
// need beside it.
var developerTools = []string{
	"python3", "python", "pip3", "pip", "uv", "uvx", "poetry", "pipenv", "pdm", "hatch",
	"node", "npm", "npx", "pnpm", "yarn", "bun", "deno",
	"go", "gofmt", "cargo", "rustc",
	"java", "javac", "mvn", "gradle", "kotlinc",
	"gcc", "g++", "cc", "c++", "clang", "clang++", "make", "cmake", "ninja", "meson", "pkg-config",
	"git", "jq", "curl", "sqlite3", "ruby", "php",
	"redis-server", "mysqld", "mariadbd", "mongod", "memcached",
}

// Check the programs already visible on the command PATH. The extra names
// here never cause another directory or executable to be mounted.
var checkedPrograms = slices.Concat(developerTools, []string{
	"sh", "bash", "psql", "redis-cli", "ffmpeg", "ffprobe", "convert", "magick", "tesseract", "pdftotext", "pdfinfo", "gs", "libreoffice", "dot",
})

// ProgramCheck records executable files at space startup. It does not
// assert that the runtime, its libraries or the application work.
type ProgramCheck struct {
	Found   []string `json:"found"`
	Missing []string `json:"missing"`
}

// Valid accepts a subset so that adding a probe leaves older records readable.
// No paths, repeated entries or names supplied by a project are accepted.
func (p *ProgramCheck) Valid() bool {
	if p == nil || p.Found == nil || p.Missing == nil || len(p.Found)+len(p.Missing) == 0 || len(p.Found)+len(p.Missing) > len(checkedPrograms) {
		return false
	}
	seen := map[string]bool{}
	for _, list := range [][]string{p.Found, p.Missing} {
		for _, name := range list {
			if seen[name] || !slices.Contains(checkedPrograms, name) {
				return false
			}
			seen[name] = true
		}
	}
	return true
}
