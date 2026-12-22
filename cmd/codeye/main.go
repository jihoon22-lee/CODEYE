package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/doctor"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
func run(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" || args[0] == "-help" {
		writeUsage(out)
		return 0
	}
	// The worker starts these two inside an isolated space; no user does.
	switch args[0] {
	case space.InitCommand:
		return space.InitMain(args[1:])
	case space.LoadCommand:
		return space.LoadMain(ctx, os.Stdin, out, stderr)
	}
	// COMMAND --help (or -h) prints that command's usage, before any of its
	// own flag parsing (which treats an unknown flag as an error). The agent
	// starts the worker; it has no help.
	if args[0] != "worker" && helpRequested(args[1:]) {
		if commandUsage(out, args) {
			return 0
		}
		writeUsage(out)
		return 0
	}
	if code, ok := runNodeAdmin(ctx, args, out, stderr); ok {
		return code
	}
	if code, ok := runNode(ctx, args, out, stderr); ok {
		return code
	}
	if args[0] == "model" {
		return modelCommand(ctx, args[1:], out, stderr)
	}
	if args[0] == "version" {
		return versionCommand(args[1:], out, stderr)
	}
	if args[0] == "tools" {
		return toolsCommand(ctx, args[1:], out, stderr)
	}
	if code, ok := runInstance(ctx, args, out, stderr); ok {
		return code
	}
	if code, ok := runControl(ctx, args, out, stderr); ok {
		return code
	}
	if code, ok := runOperations(ctx, args, out, stderr); ok {
		return code
	}
	if args[0] == "migrate" {
		if len(args) != 1 {
			fmt.Fprintln(stderr, "invalid migrate options")
			return 2
		}
		migrationCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if err := postgres.Migrate(migrationCtx, os.Getenv("CODEYE_DATABASE_URL")); err != nil {
			fmt.Fprintln(stderr, "migration failed:", err)
			return 1
		}
		fmt.Fprintln(out, "CODEYE database migrations applied")
		return 0
	}
	if args[0] != "doctor" {
		fmt.Fprintln(stderr, "unsupported command; use codeye --help")
		return 2
	}
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	// Do not echo rejected arguments: they may contain credentials.
	flags.SetOutput(io.Discard)
	format := flags.String("format", "text", "")
	work := flags.String("work-dir", "", "")
	timeout := flags.Duration("timeout", 5*time.Second, "")
	config := flags.String("config", "", "")
	flagsDefined(flags)
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || (*format != "json" && *format != "text") || *timeout <= 0 || *timeout > time.Minute {
		fmt.Fprintln(stderr, "invalid doctor options; use codeye --help")
		return 2
	}
	opts := doctor.Options{WorkDir: *work, DatabaseURL: os.Getenv("CODEYE_DATABASE_URL"), Timeout: *timeout}
	configPath := *config
	if configPath == "" && opts.DatabaseURL == "" {
		// Like up and status, the default configuration is used when there
		// is one; a machine without an installation is still checked. A
		// database URL in the environment names the database to check, as for
		// the operator commands, so the installation's own is left alone.
		if p, err := instance.DefaultPath(); err == nil {
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				configPath = p
			}
		}
	}
	if configPath != "" {
		// A configuration adds the service's operations section.
		cfg, err := instance.Load(configPath, knownTools())
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		opts.Instance = cfg
		if cfg.Managed() {
			// The managed cluster's URL when it runs (it is not started here).
			layout := completeConfig(cfg)
			if _, err := instanceDatabase(ctx, cfg, layout, dbOptions{notices: stderr}); err == nil {
				opts.DatabaseURL = os.Getenv("CODEYE_DATABASE_URL")
			}
		}
	}
	if opts.WorkDir == "" {
		// The disk probe writes into a directory of its own that is removed
		// again: inside the state directory when there is one (its disk is the
		// one the service uses), else the system's temporary directory.
		parent := ""
		if opts.Instance != nil {
			if st, err := os.Stat(opts.Instance.StateDir); err == nil && st.IsDir() {
				parent = opts.Instance.StateDir
			}
		}
		dir, err := os.MkdirTemp(parent, ".codeye-doctor-")
		if err != nil && parent != "" {
			dir, err = os.MkdirTemp("", "codeye-doctor-")
		}
		if err != nil {
			fmt.Fprintln(stderr, "cannot create a temporary work directory; pass --work-dir DIR")
			return 1
		}
		defer os.RemoveAll(dir)
		opts.WorkDir = dir
	}
	report := doctor.Collect(ctx, opts, doctor.NativeRunner{})
	if err := report.Write(out, *format); err != nil {
		fmt.Fprintln(stderr, "cannot write diagnostic report")
		return 2
	}
	return report.ExitCode()
}
