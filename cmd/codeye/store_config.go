package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The operator commands that read or change the service's data (users,
// source roots, providers, nodes, pools, login links) open the database
// through withStore. It is the database of CODEYE_DATABASE_URL when that is
// set and no --config is given (a separately run controller); otherwise it
// is the database of the service installation the configuration describes,
// the same fallback `codeye run recover` uses.

type configPathKey struct{}

// splitConfigFlag removes --config from args and returns its value. The flag
// is taken out before the command parses its own options so every operator
// command accepts it without defining it.
func splitConfigFlag(args []string) (path string, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		name, value, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || name != "config" {
			rest = append(rest, a)
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				return "", nil, errors.New("--config needs a path")
			}
			i++
			value = args[i]
		}
		if value == "" {
			return "", nil, errors.New("--config needs a path")
		}
		path = value
	}
	return path, rest, nil
}

// withConfigArg returns args without --config and ctx carrying its value; a
// bad --config is reported on stderr with ok false.
func withConfigArg(ctx context.Context, args []string, stderr io.Writer) (context.Context, []string, bool) {
	path, rest, err := splitConfigFlag(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return ctx, nil, false
	}
	if path != "" {
		ctx = context.WithValue(ctx, configPathKey{}, path)
	}
	return ctx, rest, true
}

// configPathOf is the --config value withConfigArg stored in ctx.
func configPathOf(ctx context.Context) string {
	path, _ := ctx.Value(configPathKey{}).(string)
	return path
}

// useServiceDatabase reports whether the command works on the service's
// installation database: --config was given, or no database URL is set.
func useServiceDatabase(ctx context.Context) bool {
	return configPathOf(ctx) != "" || os.Getenv("CODEYE_DATABASE_URL") == ""
}

// serviceStore opens the database of the installation described by the
// configuration at path ("" is the default path). With startDB a stopped
// managed server is started for the command and stop shuts it down again;
// without it a stopped server is reported and left alone. stop is never nil
// after a successful call.
func serviceStore(ctx context.Context, path string, startDB bool, stderr io.Writer) (store *postgres.Store, stop func(), code int) {
	resolved, err := instanceConfigPath(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, nil, 2
	}
	if _, err := os.Stat(resolved); errors.Is(err, os.ErrNotExist) {
		if path == "" {
			fmt.Fprintf(stderr, "no service configuration at %s and CODEYE_DATABASE_URL is not set: run codeye up first, pass --config PATH, or set CODEYE_DATABASE_URL for a separately run controller\n", resolved)
		} else {
			fmt.Fprintf(stderr, "no configuration file at %s\n", instance.PathForMessage(resolved))
		}
		return nil, nil, 2
	}
	cfg, err := instance.Load(resolved, knownTools())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, nil, 2
	}
	layout := completeConfig(cfg)
	db, err := instanceDatabase(ctx, cfg, layout, dbOptions{start: startDB, notices: stderr})
	if err != nil {
		fmt.Fprintln(stderr, "database unavailable:", err)
		return nil, nil, 1
	}
	if !cfg.Managed() && os.Getenv("CODEYE_DATABASE_URL") == "" {
		fmt.Fprintf(stderr, "the configuration %s uses database.mode external: set CODEYE_DATABASE_URL\n", instance.PathForMessage(resolved))
		return nil, nil, 1
	}
	if cfg.Managed() && !db.running {
		fmt.Fprintf(stderr, "the service's database is not running (state directory %s): start the service with codeye start or codeye up, then run this command again\n", cfg.StateDir)
		return nil, nil, 1
	}
	store, err = openStore(ctx)
	if err != nil {
		stopStartedDB(db)
		fmt.Fprintln(stderr, "database unavailable:", err)
		return nil, nil, 1
	}
	return store, func() {
		store.Close()
		stopStartedDB(db)
	}, 0
}
