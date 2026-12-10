package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// `codeye service install|uninstall|print|watch` (docs/OPERATIONS.md#사용자-서비스):
// a systemd user unit that keeps the service running after the terminal
// closes, and a watch pair (NAME-watch.service and NAME-watch.timer) that
// starts it again when its processes died without the operator stopping it
// (A135). The unit runs `codeye start` (it never prints a login link, so no
// token reaches the journal) and `codeye stop` when the service stops.
// codeye start spawns its processes and exits, so the unit is oneshot with
// RemainAfterExit: systemd keeps the processes in the unit's cgroup and runs
// ExecStop first; whatever `codeye stop` leaves behind (recovery_required)
// then gets SIGTERM, the agent's cancel-and-confirm path. ExecReload is
// codeye start as well: the watch reloads an active unit to start only what
// died, inside the unit's cgroup. OOMPolicy=continue keeps the unit up when
// the kernel kills one process of it for memory (an analyzer or build child
// of the agent most often); the watch starts a dead service process again.

var serviceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// unitMarker starts every unit this command writes; install replaces and
// uninstall removes only such files.
const unitMarker = "# Written by codeye service install."

// serviceUninstall stops and disables the watch timer and the unit, then
// removes the files codeye wrote (a file without the marker is kept).
func serviceUninstall(ctx context.Context, name string, out, stderr io.Writer) int {
	dir, err := userUnitDir()
	if err != nil {
		fmt.Fprintln(stderr, "cannot find the user configuration directory")
		return 1
	}
	files := serviceUnitFiles(name)
	ours := map[string]bool{}
	for _, f := range files {
		path := filepath.Join(dir, f)
		existing, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			fmt.Fprintln(stderr, "cannot read", path)
			return 1
		case !strings.HasPrefix(string(existing), unitMarker):
			fmt.Fprintln(stderr, path, "was not written by codeye; not removed")
			return 1
		default:
			ours[f] = true
		}
	}
	if len(ours) == 0 {
		fmt.Fprintln(out, "no unit", filepath.Join(dir, name+".service"))
		return 0
	}
	// The timer first, so no watch starts the service while it stops.
	if ours[name+"-watch.timer"] {
		systemctl(ctx, out, "disable", "--now", name+"-watch.timer")
	}
	if ours[name+"-watch.service"] {
		systemctl(ctx, out, "stop", name+"-watch.service")
	}
	if ours[name+".service"] {
		systemctl(ctx, out, "disable", "--now", name+".service")
	}
	for _, f := range files {
		if !ours[f] {
			continue
		}
		path := filepath.Join(dir, f)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(stderr, "cannot remove", path)
			return 1
		}
		fmt.Fprintln(out, "removed", path)
	}
	systemctl(ctx, out, "daemon-reload")
	return 0
}

// serviceUnitFiles are the files of a service named name, the main unit
// first.
func serviceUnitFiles(name string) []string {
	return []string{name + ".service", name + "-watch.service", name + "-watch.timer"}
}

// serviceUnit is the unit text. exe and config are absolute; path is the
// PATH codeye start resolves the tools and PostgreSQL programs with (a
// user manager does not read the login shell's PATH).
func serviceUnit(exe, config, path string, stop time.Duration) string {
	quote, env := unitQuote, environmentEscape(path)
	return unitMarker + " Remove with codeye service uninstall.\n" +
		"[Unit]\n" +
		"Description=CODEYE web service (PostgreSQL, controller, agent)\n" +
		"\n" +
		"[Service]\n" +
		"Type=oneshot\n" +
		"RemainAfterExit=yes\n" +
		`Environment="PATH=` + env + "\"\n" +
		"Environment=LANG=C.UTF-8\n" +
		"ExecStart=" + quote(exe) + " start --config " + quote(config) + "\n" +
		"ExecStop=" + quote(exe) + " stop --config " + quote(config) + "\n" +
		"ExecReload=" + quote(exe) + " start --config " + quote(config) + " --requested-by-watch\n" +
		"OOMPolicy=continue\n" +
		"TimeoutStartSec=" + strconv.Itoa(unitStartTimeoutSeconds) + "\n" +
		"TimeoutStopSec=" + strconv.Itoa(int(stop/time.Second)) + "\n" +
		"\n" +
		"[Install]\n" +
		"WantedBy=default.target\n"
}

// unitEscape escapes s for a systemd unit value; unitQuote also quotes it
// (systemd command lines split on spaces).
func unitEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(s)
}

func unitQuote(s string) string { return `"` + unitEscape(s) + `"` }

// environmentEscape escapes s for a quoted Environment= value: systemd
// expands specifiers (%) there but not variables ("$" has no special meaning,
// systemd.exec(5)), so "$" stays as it is.
func environmentEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s)
}

// watchServiceUnit is NAME-watch.service: one run of codeye service watch.
// Its start budget covers the main unit's start it may wait for.
func watchServiceUnit(exe, config, path, name string) string {
	return unitMarker + " Remove with codeye service uninstall.\n" +
		"[Unit]\n" +
		"Description=CODEYE web service watch (starts " + name + ".service again when its processes died)\n" +
		"\n" +
		"[Service]\n" +
		"Type=oneshot\n" +
		`Environment="PATH=` + environmentEscape(path) + "\"\n" +
		"Environment=LANG=C.UTF-8\n" +
		"ExecStart=" + unitQuote(exe) + " service watch --config " + unitQuote(config) + " --name " + name + "\n" +
		"TimeoutStartSec=" + strconv.Itoa(watchUnitTimeoutSeconds) + "\n"
}

// watchTimerUnit is NAME-watch.timer: a minute after the user manager
// starts, then a minute after each watch run.
func watchTimerUnit(name string) string {
	return unitMarker + " Remove with codeye service uninstall.\n" +
		"[Unit]\n" +
		"Description=CODEYE web service watch, about once a minute\n" +
		"\n" +
		"[Timer]\n" +
		"OnStartupSec=1min\n" +
		"OnUnitActiveSec=1min\n" +
		"AccuracySec=10s\n" +
		"Unit=" + name + "-watch.service\n" +
		"\n" +
		"[Install]\n" +
		"WantedBy=timers.target\n"
}

// unitStartTimeoutSeconds is the unit's TimeoutStartSec. The model connection
// check of `codeye start` is bounded far below it (startProbeTimeout).
const unitStartTimeoutSeconds = 300

// unitExecutable is the program the unit's ExecStart runs ("" when the text
// has none); it undoes the quoting serviceUnit applies.
func unitExecutable(unit string) string {
	for _, line := range strings.Split(unit, "\n") {
		rest, ok := strings.CutPrefix(line, "ExecStart=")
		if !ok {
			continue
		}
		if !strings.HasPrefix(rest, `"`) {
			exe, _, _ := strings.Cut(rest, " ")
			return exe
		}
		var b strings.Builder
		for i := 1; i < len(rest); i++ {
			switch c := rest[i]; {
			case c == '"':
				return b.String()
			case c == '\\' && i+1 < len(rest):
				i++
				b.WriteByte(rest[i])
			case (c == '%' || c == '$') && i+1 < len(rest) && rest[i+1] == c:
				i++
				b.WriteByte(c)
			default:
				b.WriteByte(c)
			}
		}
		return ""
	}
	return ""
}

// userUnitDir is $XDG_CONFIG_HOME/systemd/user (default ~/.config).
func userUnitDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "systemd", "user"), nil
}

func serviceCommand(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall" && args[0] != "print" && args[0] != "watch") {
		fmt.Fprintln(stderr, "usage: codeye service install|uninstall|print|watch [--config PATH] [--name codeye]")
		return 2
	}
	action := args[0]
	var name, config string
	if !parse("service "+action, args[1:], stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "codeye", "")
		fs.StringVar(&config, "config", "", "")
	}) {
		return 2
	}
	if !serviceName.MatchString(name) {
		fmt.Fprintln(stderr, "--name must be lower-case letters, digits and dashes")
		return 2
	}
	if strings.HasSuffix(name, "-watch") {
		// NAME-watch.service is the watch unit of the install named NAME.
		fmt.Fprintln(stderr, "--name must not end in -watch (that is the name of another install's watch unit)")
		return 2
	}
	if runtime.GOOS != "linux" {
		fmt.Fprintln(stderr, "codeye service writes a systemd user unit and works on Linux only")
		return 1
	}
	if action == "uninstall" {
		// Removing the unit needs no configuration (it may be gone already).
		return serviceUninstall(ctx, name, out, stderr)
	}
	config, err := instanceConfigPath(config)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if action == "watch" {
		return cmdServiceWatch(ctx, name, config, out, stderr)
	}
	// The unit names this file: it must already be a valid configuration.
	cfg, err := instance.Load(config, knownTools())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fmt.Fprintln(stderr, "cannot resolve the codeye executable")
		return 1
	}
	// The stop budget: the drain, then the cancellation, then a minute for
	// the controller and the managed PostgreSQL.
	stop := time.Duration(cfg.Stop.DrainTimeoutSeconds+cfg.Stop.CancelTimeoutSeconds+60) * time.Second
	path := os.Getenv("PATH")
	texts := serviceUnitTexts(exe, config, path, name, stop)
	files := serviceUnitFiles(name)
	if action == "print" {
		for i, f := range files {
			if i > 0 {
				fmt.Fprintln(out)
			}
			fmt.Fprintln(out, "# ---", f)
			fmt.Fprint(out, texts[f])
		}
		return 0
	}
	dir, err := userUnitDir()
	if err != nil {
		fmt.Fprintln(stderr, "cannot find the user configuration directory")
		return 1
	}
	mainFile := filepath.Join(dir, name+".service")
	if existing, err := os.ReadFile(mainFile); err == nil {
		if old := unitExecutable(string(existing)); old != "" && old != exe {
			fmt.Fprintf(out, "warning: the installed unit %s ran %s; this codeye is %s and the unit now runs it.\n", mainFile, old, exe)
			fmt.Fprintln(out, "         A running service keeps its old binary until codeye up --config", config, "or a restart of the unit; codeye upgrade does both.")
		}
	}
	reached, err := installServiceUnits(dir, exe, config, path, name, stop, out, func(args ...string) bool { return systemctl(ctx, out, args...) })
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if !reached {
		fmt.Fprintln(out, "systemctl --user was not reachable; run: systemctl --user daemon-reload && systemctl --user enable "+name+".service && systemctl --user enable --now "+name+"-watch.timer")
	}
	fmt.Fprintln(out, "start now:            systemctl --user start "+name+".service")
	fmt.Fprintln(out, "keep after logout:    loginctl enable-linger "+currentUser())
	fmt.Fprintln(out, "status and the link:  codeye status; codeye open (a new sign-in link)")
	fmt.Fprintln(out, "automatic recovery:   "+name+"-watch.timer starts the unit again when its processes died; codeye stop or systemctl --user stop "+name+" keeps it stopped")
	return 0
}

// serviceUnitTexts are the three files of the service named name.
func serviceUnitTexts(exe, config, path, name string, stop time.Duration) map[string]string {
	return map[string]string{
		name + ".service":       serviceUnit(exe, config, path, stop),
		name + "-watch.service": watchServiceUnit(exe, config, path, name),
		name + "-watch.timer":   watchTimerUnit(name),
	}
}

// installServiceUnits writes the three files of the service named name into
// dir for exe, config and PATH path, then asks the user manager (sysctl, one
// systemctl --user call each) to reload, enable the main unit and enable and
// start the watch timer. Nothing is written unless every file is codeye's or
// absent. reached is false when a systemctl call failed.
func installServiceUnits(dir, exe, config, path, name string, stop time.Duration, out io.Writer, sysctl func(args ...string) bool) (bool, error) {
	if err := writeServiceUnitFiles(dir, exe, config, path, name, stop, out); err != nil {
		return false, err
	}
	// The main unit is enabled, not started (a service already run by
	// codeye up must not be started a second time); the watch timer starts
	// now and does nothing while the unit is not started.
	return sysctl("daemon-reload") && sysctl("enable", name+".service") && sysctl("enable", "--now", name+"-watch.timer"), nil
}

// writeServiceUnitFiles writes the three files only (codeye upgrade keeps the
// units' enabled state as the operator left it).
func writeServiceUnitFiles(dir, exe, config, path, name string, stop time.Duration, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.New("cannot create " + dir)
	}
	files := serviceUnitFiles(name)
	for _, f := range files {
		p := filepath.Join(dir, f)
		if existing, err := os.ReadFile(p); err == nil && !strings.HasPrefix(string(existing), unitMarker) {
			return errors.New(p + " exists and was not written by codeye; not replaced")
		}
	}
	texts := serviceUnitTexts(exe, config, path, name, stop)
	for _, f := range files {
		if err := writeUnitFile(filepath.Join(dir, f), []byte(texts[f])); err != nil {
			return err
		}
		fmt.Fprintln(out, "wrote", filepath.Join(dir, f))
	}
	return nil
}

// writeUnitFile replaces path with data (0644, through a rename).
func writeUnitFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return errors.New("cannot write " + path)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return errors.New("cannot write " + path)
	}
	return nil
}

// readServiceUnits reads the files of the service named name that exist in
// dir. A file codeye did not write is an error: it belongs to someone else.
func readServiceUnits(dir, name string) (map[string][]byte, error) {
	found := map[string][]byte{}
	for _, f := range serviceUnitFiles(name) {
		p := filepath.Join(dir, f)
		data, err := os.ReadFile(p)
		switch {
		case errors.Is(err, os.ErrNotExist):
			continue
		case err != nil:
			return nil, errors.New("cannot read " + p)
		case !strings.HasPrefix(string(data), unitMarker):
			return nil, errors.New(p + " was not written by codeye")
		}
		found[f] = data
	}
	return found, nil
}

// unitExecArgs is the argv of the unit's ExecStart (nil when it has none),
// undoing the quoting serviceUnit applies: a quoted word keeps its spaces and
// its escaped backslashes and quotes, and %% and $$ are one character.
func unitExecArgs(unit string) []string {
	for _, line := range strings.Split(unit, "\n") {
		rest, ok := strings.CutPrefix(line, "ExecStart=")
		if !ok {
			continue
		}
		var args []string
		var b strings.Builder
		inWord, quoted := false, false
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			switch {
			case quoted && c == '"':
				quoted = false
			case quoted && c == '\\' && i+1 < len(rest):
				i++
				b.WriteByte(rest[i])
			case !quoted && c == ' ':
				if inWord {
					args = append(args, b.String())
					b.Reset()
					inWord = false
				}
				continue
			case !quoted && c == '"':
				quoted = true
			case (c == '%' || c == '$') && i+1 < len(rest) && rest[i+1] == c:
				i++
				b.WriteByte(c)
			default:
				b.WriteByte(c)
			}
			inWord = true
		}
		if inWord {
			args = append(args, b.String())
		}
		return args
	}
	return nil
}

// unitConfigPath is the --config value of the unit's ExecStart ("" when it
// has none).
func unitConfigPath(unit string) string {
	args := unitExecArgs(unit)
	for i := 1; i+1 < len(args); i++ {
		if args[i] == "--config" {
			return args[i+1]
		}
	}
	return ""
}

// unitPathEnv is the PATH of the unit's Environment= line ("" when it has
// none), undoing environmentEscape.
func unitPathEnv(unit string) string {
	for _, line := range strings.Split(unit, "\n") {
		rest, ok := strings.CutPrefix(line, `Environment="PATH=`)
		if !ok || !strings.HasSuffix(rest, `"`) {
			continue
		}
		rest = strings.TrimSuffix(rest, `"`)
		var b strings.Builder
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			switch {
			case c == '\\' && i+1 < len(rest):
				i++
				b.WriteByte(rest[i])
			case c == '%' && i+1 < len(rest) && rest[i+1] == '%':
				i++
				b.WriteByte(c)
			default:
				b.WriteByte(c)
			}
		}
		return b.String()
	}
	return ""
}

// systemctl runs systemctl --user with argv (no shell). A missing
// XDG_RUNTIME_DIR (a shell without a login session) is filled with the
// user's runtime directory when it exists. It reports success.
func systemctl(ctx context.Context, out io.Writer, args ...string) bool {
	bin, err := exec.LookPath("systemctl")
	if err != nil {
		return false
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, append([]string{"--user"}, args...)...)
	cmd.Env = userManagerEnv()
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run() == nil
}

func currentUser() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "$USER"
}
