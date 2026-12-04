package main

import (
	"bytes"
	"context"
	"flag"
	"io"
	"strings"
	"testing"
)

func TestCommandHelpExitsZero(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"up", "--help"}, []string{"codeye up [PATH|URL]", "codeye up --listen IP:PORT", "codeye up https://github.com/OWNER/REPO/pull/N"}},
		{[]string{"up", "-h"}, []string{"codeye up [PATH|URL]"}},
		// Help wins over the other arguments and an unknown flag.
		{[]string{"up", "/some/path", "--frob", "--help"}, []string{"codeye up [PATH|URL]"}},
		{[]string{"start", "-h"}, []string{"codeye start [--config PATH]"}},
		{[]string{"stop", "--help"}, []string{"codeye stop [--config PATH]", "stop.drain_timeout_seconds"}},
		{[]string{"status", "--help"}, []string{"codeye status [--config PATH]"}},
		{[]string{"open", "-h"}, []string{"codeye open [--config PATH]"}},
		{[]string{"tools", "--help"}, []string{"codeye tools [--config PATH]"}},
		{[]string{"doctor", "-help"}, []string{"codeye doctor [--format text|json]"}},
		{[]string{"user", "--help"}, []string{"codeye user create", "codeye user passwd", "codeye user admin"}},
		{[]string{"user", "create", "--help"}, []string{"codeye user create"}},
		{[]string{"run", "recover", "-h"}, []string{"codeye run recover --id RUN_ID"}},
		{[]string{"model", "probe", "--help"}, []string{"codeye model probe [--config PATH]", "codeye model probe --executable PATH"}},
		{[]string{"agent", "--help"}, []string{"codeye agent --controller URL", "--ca-bundle"}},
	}
	for _, c := range cases {
		var out, stderr bytes.Buffer
		if code := run(context.Background(), c.args, &out, &stderr); code != 0 {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, stderr.String())
			continue
		}
		text := out.String()
		if !strings.HasPrefix(text, "Usage:\n") {
			t.Errorf("%v: no Usage heading:\n%s", c.args, text)
		}
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("%v: missing %q:\n%s", c.args, w, text)
			}
		}
		if strings.Contains(text, "Operations:") {
			t.Errorf("%v: printed the whole help instead of the command's:\n%s", c.args, text)
		}
	}
	// "user create --help" shows only that command, not the other user commands.
	var out bytes.Buffer
	run(context.Background(), []string{"user", "create", "--help"}, &out, &bytes.Buffer{})
	if strings.Contains(out.String(), "codeye user passwd") {
		t.Errorf("user create --help shows other commands:\n%s", out.String())
	}
}

func TestHelpPutsEverydayCommandsFirst(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"-h"}, {"help"}, {"frob", "--help"}} {
		var out, stderr bytes.Buffer
		if code := run(context.Background(), args, &out, &stderr); code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr.String())
		}
		text := out.String()
		order := []string{"Everyday use", "codeye up [PATH|URL]", "codeye up --listen", "codeye open", "codeye status", "codeye stop",
			"codeye tools", "codeye doctor", "Operations:", "codeye backup", "codeye run recover", "codeye model probe",
			"Administration of a separately run controller", "codeye migrate", "codeye serve", "codeye agent", "Notes:"}
		at := -1
		for _, w := range order {
			i := strings.Index(text, w)
			if i < 0 {
				t.Fatalf("%v: missing %q:\n%s", args, w, text)
			}
			if i < at {
				t.Errorf("%v: %q comes before the entry listed ahead of it", args, w)
			}
			at = i
		}
		if !strings.Contains(text, "codeye COMMAND --help") {
			t.Errorf("%v: does not say how to get one command's help", args)
		}
	}
}

// Every command line of the help belongs to its entry's command, so
// "codeye COMMAND --help" finds it.
func TestUsageEntriesMatchTheirLines(t *testing.T) {
	for _, g := range usageGroups {
		for _, e := range g.entries {
			if !strings.HasPrefix(e.line, "codeye "+e.command) {
				t.Errorf("entry %q has line %q", e.command, e.line)
			}
		}
	}
}

// definedFlags is what a command's flag set held when it was about to parse.
type definedFlags struct{ fs *flag.FlagSet }

// commandFlags runs argv until its flag set is defined and returns that set
// (nil when the command parses no flag set, as migrate and version). The
// command stops right there: nothing after the flag definitions runs.
func commandFlags(argv []string) (got *flag.FlagSet) {
	flagSetDefined = func(fs *flag.FlagSet) { panic(definedFlags{fs}) }
	defer func() { flagSetDefined = nil }()
	defer func() {
		if r := recover(); r != nil {
			d, ok := r.(definedFlags)
			if !ok {
				panic(r)
			}
			got = d.fs
		}
	}()
	run(context.Background(), append(argv, "--usage-test-unknown-flag"), io.Discard, io.Discard)
	return nil
}

// Every flag a command defines is in that command's help, so an option
// cannot be added without appearing in `codeye COMMAND --help`.
func TestUsageListsEveryDefinedFlag(t *testing.T) {
	// Commands without a flag set; their help line is their whole syntax.
	noFlagSet := map[string]bool{"migrate": true, "version": true}
	// The arguments that reach an entry's flags when they are not its
	// command words.
	invocation := map[string][]string{
		"run status": {"run", "status", "00000000-0000-0000-0000-000000000000"},
		"run report": {"run", "report", "00000000-0000-0000-0000-000000000000"},
		"service":    {"service", "print"},
	}
	seen := map[string]bool{}
	for _, g := range usageGroups {
		for _, e := range g.entries {
			if seen[e.command] {
				continue
			}
			seen[e.command] = true
			argv, ok := invocation[e.command]
			if !ok {
				for _, w := range strings.Fields(e.command) {
					if !strings.HasPrefix(w, "-") {
						argv = append(argv, w)
					}
				}
			}
			fs := commandFlags(argv)
			if fs == nil {
				if !noFlagSet[e.command] {
					t.Errorf("%q: the command defined no flag set", e.command)
				}
				continue
			}
			var help bytes.Buffer
			if !commandUsage(&help, argv) {
				t.Fatalf("%q: no help", e.command)
			}
			text := help.String()
			fs.VisitAll(func(f *flag.Flag) {
				if !mentionsFlag(text, "--"+f.Name) {
					t.Errorf("codeye %s --help does not mention --%s", e.command, f.Name)
				}
			})
		}
	}
}

// mentionsFlag reports whether flag is a whole word of text (--go is not
// found in --go-proxy).
func mentionsFlag(text, flag string) bool {
	for i := 0; ; {
		j := strings.Index(text[i:], flag)
		if j < 0 {
			return false
		}
		end := i + j + len(flag)
		if end == len(text) || !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789-", rune(text[end])) {
			return true
		}
		i = end
	}
}

func TestMentionsFlagMatchesWholeWords(t *testing.T) {
	if mentionsFlag("[--go-proxy URL]", "--go") || !mentionsFlag("[--go /abs/go] [--go-proxy URL]", "--go") || !mentionsFlag("x --go", "--go") {
		t.Fatal("mentionsFlag does not match whole flag words")
	}
}
