package cpp

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
)

// Compile DB generation outside CMake (docs/analyzers/c-cpp.md#compile-db-생성).
// A snapshot without a compile DB and without a CMake project, but with a
// Makefile or an autotools project, gets its database from a make dry run:
// `make -n -w -k` prints the commands the default goal would run without
// running them, and the compiler commands among them become the database
// entries. An autotools project is configured first, out of tree, in the
// build directory (its own `configure`, or `autoreconf -fi` when the
// snapshot holds only configure.ac). Reading a Makefile runs its $(shell)
// calls, a dry run still runs recursive make and "+" recipe lines, and
// configure is repository code, so the task needs the repository-code grant
// like the CMake configure step. Nothing is compiled. A command whose
// arguments the shell would compute (a variable, a command substitution, a
// glob) is not guessed: it is counted and left out.

const (
	// Generators of a generated database.
	GeneratorCMake = "cmake"
	GeneratorMake  = "make"
	// Project kinds.
	KindCMake     = "cmake"
	KindMake      = "make"
	KindAutotools = "autotools"

	// MakeTestedSeries is the GNU Make series the dry run was measured
	// with (4.3 on Linux).
	MakeTestedSeries = "4."

	execMakeVersion = "make.version"
	execMakeDryRun  = "make.dry-run"
	execAutoreconf  = "autoreconf.run"
	execConfigure   = "configure.run"
	// makeOutLimit bounds the dry run output that is read.
	makeOutLimit = 16 << 20
)

// Reasons and limitation codes of the make generation.
const (
	// ReasonNoCompileCommands: the dry run ended without error and printed
	// no compiler command that could be read (the default goal builds no
	// C/C++ source, or every command needs the shell to compute it).
	ReasonNoCompileCommands = "compile_commands_not_in_dry_run"

	LimMakeNotFound       = "make_not_found"
	LimShellNotFound      = "configure_shell_not_found"
	LimAutoreconfNotFound = "autoreconf_not_found"
	LimGeneratorMake      = "compile_db_generator_make"
	LimGeneratorAutotools = "compile_db_generator_autotools"
	// LimCommandsSkipped: compiler commands of the dry run were left out
	// because the shell would compute their arguments.
	LimCommandsSkipped = "compile_db_commands_not_static"
	// LimDryRunErrors: make reported errors in the dry run (a target it
	// cannot make); the commands it printed are used.
	LimDryRunErrors         = "compile_db_dry_run_errors"
	LimBuildInputsNotListed = "build_inputs_not_enumerated"
)

var makefileNames = map[string]bool{"Makefile": true, "makefile": true, "GNUmakefile": true}

// makeInput reports a build description file of a make generation.
func makeInput(p string) bool {
	switch b := path.Base(p); {
	case makefileNames[b], b == "Makefile.am", b == "Makefile.in", b == "configure", b == "configure.ac", b == "configure.in":
		return true
	}
	return path.Ext(p) == ".mk" || path.Ext(p) == ".m4"
}

// makeProjectDirs are the directories with a Makefile or an autotools
// project outside data directories. configure.ac wins over a Makefile in
// the same directory. The dry run is read on POSIX nodes only.
func makeProjectDirs(l layout) map[string]string {
	kinds := map[string]string{}
	if runtime.GOOS == "windows" {
		return kinds
	}
	for p := range l.Files {
		if pack.UnderDataDir(p) {
			continue
		}
		d := path.Dir(p)
		switch b := path.Base(p); {
		case b == "configure.ac" || b == "configure.in":
			kinds[d] = KindAutotools
		case makefileNames[b] && kinds[d] == "":
			kinds[d] = KindMake
		}
	}
	return kinds
}

var makeVersionLine = regexp.MustCompile(`^GNU Make ([0-9]+\.[0-9]+(?:\.[0-9]+)?)\b`)

// ParseMakeVersion reads `make --version` (first line "GNU Make X.Y").
func ParseMakeVersion(out []byte) (string, bool) {
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	m := makeVersionLine.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return "", false
	}
	return m[1], true
}

func (g *genRun) makeProjects(projects []genProject, l layout) analysis.TaskResult {
	job, dir, workspace := g.job, g.dir, g.job.Snapshot.WorkspaceDir
	mk := findIn(g.dirs, "make")
	if mk == "" {
		return g.finish(domain.TaskUnsupported, ReasonBuildToolNotConfigured, LimMakeNotFound)
	}
	vres, stop := g.run(mk, execMakeVersion, filepath.Join(dir, "probe"), filepath.Join(dir, "probe"), []string{"--version"}, 30*time.Second, generateOutLimit)
	if stop != "" {
		return g.stopped(stop)
	}
	version, ok := ParseMakeVersion(vres.Stdout.Data)
	if !ok || pack.ExitCode(vres) != 0 {
		return g.finish(domain.TaskFailed, ReasonToolVersion)
	}
	g.rec.Version = version
	if !strings.HasPrefix(version, MakeTestedSeries) {
		g.rec.Limitations = append(g.rec.Limitations, "tool_version_untested")
	}
	lims := []string{LimGeneratorMake}
	failed, empty, unconfigured := 0, 0, 0
	for i, p := range projects {
		gp := GeneratedProject{Dir: p.Dir, Kind: p.Kind}
		gp.Build = path.Join(GeneratedBuildDir, strconv.Itoa(i))
		buildAbs := filepath.Join(workspace, filepath.FromSlash(gp.Build))
		srcAbs := filepath.Join(workspace, filepath.FromSlash(p.Dir))
		if err := os.MkdirAll(buildAbs, 0o700); err != nil {
			return g.finish(domain.TaskFailed, analysis.ReasonHandlerError)
		}
		suffix := ""
		if i > 0 {
			suffix = "." + strconv.Itoa(i)
		}
		// The build description the run starts from is the snapshot's.
		for _, name := range []string{"configure.ac", "configure.in", "configure", "GNUmakefile", "makefile", "Makefile"} {
			rel := govet.JoinRel(p.Dir, name)
			e, listed := l.Files[rel]
			if !listed {
				continue
			}
			if b, err := readSnapshot(job.Snapshot.SnapshotDir, rel); err != nil || obsdoc.SHA256Hex(b) != e.SHA256 {
				return g.finish(domain.TaskFailed, ReasonSnapshotIntegrity)
			}
		}
		makeDir := srcAbs
		if p.Kind == KindAutotools {
			sh := findIn(g.dirs, "sh")
			if sh == "" {
				unconfigured++
				lims = append(lims, LimShellNotFound)
				g.rec.Projects = append(g.rec.Projects, gp)
				continue
			}
			if _, committed := l.Files[govet.JoinRel(p.Dir, "configure")]; !committed {
				ar := findIn(g.dirs, "autoreconf")
				if ar == "" {
					unconfigured++
					lims = append(lims, LimAutoreconfNotFound)
					g.rec.Projects = append(g.rec.Projects, gp)
					continue
				}
				res, stop := g.run(ar, execAutoreconf+suffix, workspace, srcAbs, []string{"-f", "-i"}, g.cfg.Timeout, generateOutLimit)
				if stop != "" {
					g.rec.Projects = append(g.rec.Projects, gp)
					return g.stopped(stop)
				}
				if pack.ExitCode(res) != 0 {
					failed++
					g.rec.Projects = append(g.rec.Projects, gp)
					continue
				}
			}
			res, stop := g.run(sh, execConfigure+suffix, workspace, buildAbs, []string{filepath.Join(srcAbs, "configure")}, g.cfg.Timeout, generateOutLimit)
			if stop != "" {
				g.rec.Projects = append(g.rec.Projects, gp)
				return g.stopped(stop)
			}
			if pack.ExitCode(res) != 0 {
				failed++
				g.rec.Projects = append(g.rec.Projects, gp)
				continue
			}
			makeDir = buildAbs
			lims = append(lims, LimGeneratorAutotools)
		}
		// -n prints the commands without running them, -w names the
		// directory of every recursive make, -k goes on past a target that
		// cannot be made.
		res, stop := g.run(mk, execMakeDryRun+suffix, workspace, makeDir, []string{"-n", "-w", "-k"}, g.cfg.Timeout, makeOutLimit)
		if stop != "" {
			g.rec.Projects = append(g.rec.Projects, gp)
			return g.stopped(stop)
		}
		exit := pack.ExitCode(res)
		if res.Stdout.Truncated || res.Stdout.Incomplete {
			failed++
			g.rec.Projects = append(g.rec.Projects, gp)
			continue
		}
		// The recorded output has the workspace root masked; the commands
		// are read against the real directory.
		text := strings.ReplaceAll(string(res.Stdout.Data), "[REDACTED]", workspace)
		entries, skipped := ParseMakeDryRun(text, makeDir, func(abs string) bool {
			st, err := os.Stat(abs)
			return err == nil && st.Mode().IsRegular()
		})
		if len(entries) > maxCompileDBEntries {
			entries = nil
		}
		if len(entries) > 0 {
			if db, err := json.Marshal(entries); err == nil && len(db) <= maxCompileDBBytes &&
				analysis.WriteFileExclusive(filepath.Join(buildAbs, CompileDBName), db) == nil {
				gp.OK, gp.SHA256, gp.Entries = true, obsdoc.SHA256Hex(db), len(entries)
			}
		}
		switch {
		case gp.OK:
			if skipped > 0 {
				lims = append(lims, LimCommandsSkipped)
			}
			if exit != 0 {
				lims = append(lims, LimDryRunErrors)
			}
		case exit == 0:
			empty++
			if skipped > 0 {
				lims = append(lims, LimCommandsSkipped)
			}
		default:
			failed++
		}
		g.rec.Projects = append(g.rec.Projects, gp)
	}
	okCount := len(projects) - failed - empty - unconfigured
	switch {
	case okCount == 0 && failed > 0:
		return g.finish(domain.TaskFailed, ReasonGenerationFailed, lims...)
	case okCount == 0 && empty > 0:
		return g.finish(domain.TaskUnsupported, ReasonNoCompileCommands, lims...)
	case okCount == 0:
		return g.finish(domain.TaskUnsupported, ReasonBuildToolNotConfigured, lims...)
	case failed > 0:
		return g.finish(domain.TaskFailed, ReasonGenerationFailed, append(lims, LimGenerated, LimGenerationPartial)...)
	case unconfigured > 0:
		return g.finish(domain.TaskSucceeded, "", append(lims, LimGenerated, LimGenerationPartial)...)
	}
	return g.finish(domain.TaskSucceeded, "", append(lims, LimGenerated)...)
}

// MakeEntry is one compile DB entry read from a dry run.
type MakeEntry struct {
	Directory string   `json:"directory"`
	File      string   `json:"file"`
	Arguments []string `json:"arguments"`
}

var (
	makeDirLine   = regexp.MustCompile("^make(?:\\[[0-9]+\\])?: (Entering|Leaving) directory [`'](.*)'$")
	compilerName  = regexp.MustCompile(`^(?:[A-Za-z0-9_.+]+-)*(?:cc|gcc|g\+\+|c\+\+|clang|clang\+\+)(?:-[0-9][0-9.]*)?$`)
	envAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	// vpathSource is the source argument automake writes for a program
	// built outside its source directory.
	vpathSource    = regexp.MustCompile("^`test -f '([^'`]*)' \\|\\| echo '([^'`]*)'`([^`]*)$")
	shellLeadWords = map[string]bool{"if": true, "then": true, "else": true, "elif": true, "do": true, "!": true, "{": true, "time": true, "exec": true}
	// depFlags write dependency files; depArgFlags take the file or target
	// as the next argument. Neither changes what is analyzed.
	depFlags    = map[string]bool{"-MD": true, "-MMD": true, "-MP": true, "-MG": true, "-M": true, "-MM": true}
	depArgFlags = map[string]bool{"-MF": true, "-MT": true, "-MQ": true}
	// valueFlags take their value as the next argument: it is never a
	// source file.
	valueFlags = map[string]bool{"-I": true, "-D": true, "-U": true, "-include": true, "-isystem": true, "-iquote": true, "-idirafter": true,
		"-imacros": true, "-isysroot": true, "-iprefix": true, "-iwithprefix": true, "-x": true, "-L": true, "-l": true, "-T": true, "-u": true,
		"-z": true, "-arch": true, "-target": true, "--param": true, "-Xclang": true, "-Xlinker": true, "-Xassembler": true,
		"-Xpreprocessor": true, "-framework": true, "-B": true, "-G": true, "-e": true, "-aux-info": true}
)

// ParseMakeDryRun reads the output of `make -n -w` started in dir (absolute)
// and returns one entry per source file of every compiler command whose
// arguments are literal. skipped counts the compiler commands left out
// because the shell would compute an argument. exists answers automake's
// "the file here, else in the source directory" lookup for an absolute
// path; nil reads every such source from the source directory.
func ParseMakeDryRun(out, dir string, exists func(abs string) bool) (entries []MakeEntry, skipped int) {
	stack := []string{dir}
	// A recipe line that ends in a backslash continues on the next line.
	out = strings.ReplaceAll(strings.ReplaceAll(out, "\r\n", "\n"), "\\\n", " ")
	for _, line := range strings.Split(out, "\n") {
		if m := makeDirLine.FindStringSubmatch(line); m != nil {
			switch {
			case m[1] == "Entering" && filepath.IsAbs(m[2]):
				stack = append(stack, filepath.Clean(m[2]))
			case m[1] == "Leaving" && len(stack) > 1:
				stack = stack[:len(stack)-1]
			}
			continue
		}
		cwd := stack[len(stack)-1]
		for _, cmd := range splitShell(line) {
			for len(cmd) > 0 && !cmd[0].dynamic && (shellLeadWords[cmd[0].text] || envAssignment.MatchString(cmd[0].text)) {
				cmd = cmd[1:]
			}
			if len(cmd) == 0 {
				continue
			}
			if !cmd[0].dynamic && cmd[0].text == "cd" {
				// A directory the shell computes hides where the rest of
				// the line runs.
				if len(cmd) != 2 || cmd[1].dynamic {
					break
				}
				if filepath.IsAbs(cmd[1].text) {
					cwd = filepath.Clean(cmd[1].text)
				} else {
					cwd = filepath.Join(cwd, cmd[1].text)
				}
				continue
			}
			es, skip := compileEntries(cmd, cwd, exists)
			entries = append(entries, es...)
			if skip {
				skipped++
			}
		}
	}
	return entries, skipped
}

// compileEntries turns one simple command into entries when it is a
// compiler command with source files. skip reports a compiler command with
// an argument only the shell can compute.
func compileEntries(cmd []shellWord, cwd string, exists func(abs string) bool) (entries []MakeEntry, skip bool) {
	// libtool --mode=compile COMPILER ...; any other libtool mode is not a
	// compile.
	start := 0
	for i, w := range cmd {
		if w.dynamic || !strings.HasPrefix(w.text, "--mode=") {
			continue
		}
		if w.text != "--mode=compile" {
			return nil, false
		}
		start = i + 1
		break
	}
	for start < len(cmd) && !cmd[start].dynamic && wrappers[strings.ToLower(filepath.Base(cmd[start].text))] {
		start++
	}
	if start >= len(cmd) || cmd[start].dynamic || !compilerName.MatchString(filepath.Base(cmd[start].text)) {
		return nil, false
	}
	driver := cmd[start].text
	var flags, sources []string
	dynamic := false
	args := cmd[start+1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		if m := vpathSource.FindStringSubmatch(a.text); a.dynamic && m != nil && m[1] == m[3] {
			// automake's source lookup, decided here instead of by the
			// shell: the file beside the Makefile, else in the source
			// directory.
			a = shellWord{text: m[2] + m[1]}
			if exists != nil && exists(filepath.Join(cwd, m[1])) {
				a.text = m[1]
			}
		}
		switch {
		case !a.dynamic && (a.text == "-o" || depArgFlags[a.text]):
			i++
		case !a.dynamic && (depFlags[a.text] || a.text == "-c" || strings.HasPrefix(a.text, "-MF") || strings.HasPrefix(a.text, "-MT") || strings.HasPrefix(a.text, "-MQ")):
		case !a.dynamic && len(a.text) > 2 && strings.HasPrefix(a.text, "-o") && !strings.HasPrefix(a.text, "-openmp"):
		case a.dynamic:
			dynamic = true
		case valueFlags[a.text]:
			flags = append(flags, a.text)
			if i+1 < len(args) {
				i++
				if args[i].dynamic {
					dynamic = true
				}
				flags = append(flags, args[i].text)
			}
		case !strings.HasPrefix(a.text, "-") && IsSource(filepath.ToSlash(a.text)):
			sources = append(sources, a.text)
		default:
			flags = append(flags, a.text)
		}
	}
	if dynamic {
		return nil, true
	}
	for _, s := range sources {
		argv := append(append([]string{driver}, flags...), "-c", s)
		entries = append(entries, MakeEntry{Directory: cwd, File: s, Arguments: argv})
	}
	return entries, false
}

// shellWord is one word of a simple command. dynamic marks a word the shell
// would compute (parameter or command substitution, glob, tilde).
type shellWord struct {
	text    string
	dynamic bool
}

// splitShell splits a recipe line into simple commands at ; & | && || ( )
// outside quotes, and each command into words like the POSIX shell.
// Redirections are dropped with their target. Nothing is expanded: a word
// with a substitution or a glob is marked dynamic and keeps its text.
func splitShell(line string) [][]shellWord {
	var cmds [][]shellWord
	var cur []shellWord
	var w strings.Builder
	inWord, dyn, dropNext := false, false, false
	endWord := func() {
		if inWord {
			if dropNext {
				dropNext = false
			} else {
				cur = append(cur, shellWord{w.String(), dyn})
			}
		}
		w.Reset()
		inWord, dyn = false, false
	}
	endCmd := func() {
		endWord()
		dropNext = false
		if len(cur) > 0 {
			cmds = append(cmds, cur)
		}
		cur = nil
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == ' ' || c == '\t':
			endWord()
		case c == '\n' || c == ';' || c == '&' || c == '|' || c == '(' || c == ')':
			endCmd()
		case c == '#' && !inWord:
			endCmd()
			return cmds
		case c == '>' || c == '<':
			// "2>file", ">>file", ">&2": the descriptor and the target are
			// not arguments.
			if inWord && strings.Trim(w.String(), "0123456789") == "" {
				w.Reset()
				inWord, dyn = false, false
			}
			endWord()
			for i+1 < len(line) && (line[i+1] == '>' || line[i+1] == '&' || line[i+1] == '<') {
				i++
			}
			dropNext = true
		case c == '\\':
			if i+1 < len(line) {
				i++
				w.WriteByte(line[i])
			}
			inWord = true
		case c == '\'':
			j := strings.IndexByte(line[i+1:], '\'')
			if j < 0 {
				w.WriteString(line[i+1:])
				i = len(line)
				dyn = true
			} else {
				w.WriteString(line[i+1 : i+1+j])
				i += j + 1
			}
			inWord = true
		case c == '"':
			inWord = true
			for i++; i < len(line) && line[i] != '"'; i++ {
				switch {
				case line[i] == '\\' && i+1 < len(line) && strings.IndexByte("\"\\$`", line[i+1]) >= 0:
					i++
				case line[i] == '$' || line[i] == '`':
					dyn = true
				}
				w.WriteByte(line[i])
			}
			if i >= len(line) {
				dyn = true
			}
		case c == '`':
			inWord, dyn = true, true
			j := strings.IndexByte(line[i+1:], '`')
			if j < 0 {
				w.WriteString(line[i:])
				i = len(line)
			} else {
				w.WriteString(line[i : i+j+2])
				i += j + 1
			}
		case c == '$':
			inWord, dyn = true, true
			if i+1 < len(line) && line[i+1] == '(' {
				depth, j := 0, i+1
				for ; j < len(line); j++ {
					if line[j] == '(' {
						depth++
					} else if line[j] == ')' {
						depth--
						if depth == 0 {
							break
						}
					}
				}
				if j >= len(line) {
					j = len(line) - 1
				}
				w.WriteString(line[i : j+1])
				i = j
			} else {
				w.WriteByte(c)
			}
		case c == '*' || c == '?' || c == '[' || c == '~' && !inWord:
			inWord, dyn = true, true
			w.WriteByte(c)
		default:
			inWord = true
			w.WriteByte(c)
		}
	}
	endCmd()
	return cmds
}
