package main

import (
	"fmt"
	"io"
	"strings"
)

// usageEntry is one command line of the help and what it does. command is
// the command words ("up", "user create") that `codeye COMMAND --help`
// matches; about is one plain line (empty for the expert commands whose
// line says enough).
type usageEntry struct {
	command, line, about string
}

type usageGroup struct {
	title   string
	entries []usageEntry
}

var usageGroups = []usageGroup{
	{"Everyday use: the web service on this machine", []usageEntry{
		{"up", "codeye up [PATH|URL] [--config PATH] [--postgres-bin-dir DIR] [--offline] [--no-open] [--no-probe] [--refresh-opencode]",
			"Start the service (PostgreSQL, controller, local agent; Linux), analyze PATH or a repository URL, open the browser signed in. --refresh-opencode copies the OpenCode executable again; exit 5: the service runs but no new copy was taken."},
		{"up", "codeye up --listen IP:PORT (--plain-http | --tls-cert CERT.pem --tls-key KEY.pem --public-origin https://HOST[:PORT]) [--public-origin URL ...]",
			"Open the service to other machines. It answers on every address of this machine; --public-origin adds others (repeatable). Saved in the configuration."},
		{"up", "codeye up https://github.com/OWNER/REPO/pull/N [--comment[=false]] [--dry-run-comment] [--comment-wait DURATION]",
			"Analyze a pull request; --comment posts one result comment and is remembered, --dry-run-comment prints it without posting."},
		{"open", "codeye open [--config PATH] [--no-open]", "Print and open a new signed-in browser link."},
		{"status", "codeye status [--config PATH] [--format text|json]", "Show the processes, the database, the node and its running work."},
		{"stop", "codeye stop [--config PATH] [--format text|json]", "Stop the service: running work gets stop.drain_timeout_seconds to finish, then is cancelled."},
		{"start", "codeye start [--config PATH] [--requested-by-watch]", "Start the service without a project or a browser (the user service runs this). --requested-by-watch (the user unit's reload): the service watch asked, so it neither starts over nor removes an operator's codeye stop."},
		{"tools", "codeye tools [--config PATH] [--json | --checklist]", "List the analysis tools found here, what is missing and how to add it (--checklist: offline preparation)."},
		{"doctor", "codeye doctor [--format text|json] [--work-dir DIR] [--timeout 5s] [--config PATH]", "Check this machine: work disk (a temporary directory by default), database, tools, and the service's configuration when there is one."},
		{"version", "codeye version [--json]", "Print the version."},
	}},
	{"Operations", []usageEntry{
		{"backup", "codeye backup [--config PATH] [--output DIR] [--format text|json]", "Back up the database and artifacts (default output: <backup_dir>/codeye-<UTC>)."},
		{"restore", "codeye restore [--config PATH] --from DIR [--format text|json]", "Restore a backup into a new empty database and state_dir."},
		{"upgrade", "codeye upgrade [--config PATH] [--name codeye] [--dry-run | --accept-checks] [--format text|json]",
			"Run from a new release's directory: check everything, back up with the previous executable, stop the service, start this release (through the user unit when there is one) and check it again; it deletes nothing (Linux). --dry-run only checks. --accept-checks ends an upgrade whose release runs but whose checks after the switch failed, once you judged them. Exit 3: nothing to upgrade; 4: stopped before anything changed; 5: failed after the switch (the output says the state and what to do)."},
		{"cleanup", "codeye cleanup [--config PATH | --artifact-dir DIR] [--agent-state-dir DIR] [--older-than 30d] [--apply] [--format text|json]", "Remove old raw evidence and work copies (a dry run unless --apply)."},
		{"cleanup --close-recovered-attempt", "codeye cleanup --close-recovered-attempt ATTEMPT_ID [--operator-checked] [--config PATH]", "End the protection of a recovered attempt in a stopped or retired agent directory that cannot receive the controller's message (checks its processes first; --operator-checked states you checked by hand what it cannot verify; removes nothing)."},
		{"service", "codeye service install|uninstall|print|watch [--config PATH] [--name codeye]", "A systemd user unit running codeye start/stop, and a watch timer that starts it again when its processes died unless the operator stopped it (Linux)."},
		{"run list", "codeye run list [--project PROJECT_ID] [--limit 20] [--format text|json] [--config PATH]", "List the newest runs of every project (id, status, project, report)."},
		{"run status", "codeye run status RUN_ID [--format text|json] [--config PATH]", "Show one run: status, finished tasks, waiting reason, report."},
		{"run report", "codeye run report RUN_ID [--format markdown|html|json|sarif] [--output FILE] [--revision N] [--detail summary|full] [--include-code] [--config PATH]",
			"Export a run's published report, validated like the API's export (default: Markdown to standard output; FILE is created 0600 and never replaced)."},
		{"run recover", "codeye run recover --id RUN_ID --confirm-cleanup [--config PATH]", "Finish a recovery_required run after you checked that none of its processes is left on the node."},
		{"report verify", "codeye report verify [--config PATH] [--project PROJECT_ID] [--after REPORT_ID] [--limit N] [--failures 20] [--timeout 2h] [--revision-timeout 5m] [--strict-policy] [--format text|json]",
			"Open every stored report revision with this binary as the API does (read only; before and after an upgrade), and count those today's content policy would refuse. Exit 0 only when all opened (and, with --strict-policy, none would be refused); IDs, versions and codes only."},
		{"model probe", "codeye model probe [--config PATH] [--timeout 600s] [--json]", "Ask the configured review model one small question."},
		{"model probe", "codeye model probe --executable PATH --model PROVIDER/MODEL [--opencode-config-file PATH [--explore]] [--credential-file PATH | --relay-file PATH | --opencode-login store|home [--opencode-data-dir PATH]] [--timeout 600s] [--json]", "The same for a given OpenCode and model. --explore also checks that a model of an OpenCode configuration file calls the platform read tools (direct reading). --opencode-login store|home uses the service account's own OpenCode login instead of a key file."},
	}},
	{"Administration of a separately run controller and nodes (CODEYE_DATABASE_URL), or of the service (--config)", []usageEntry{
		{"migrate", "codeye migrate", ""},
		{"user create", "codeye user create [--name NAME] [--username NAME [--password-file PATH]] [--admin] [--config PATH]", ""},
		{"user passwd", "codeye user passwd (--id USER_ID | --username NAME) [--password-file PATH] [--must-change | --email ADDRESS] [--config PATH]", "With --email, a user that signs in only with login links (the first administrator) gets this email and the password."},
		{"user list", "codeye user list [--config PATH]", ""},
		{"user disable", "codeye user disable (--id USER_ID | --username NAME) [--config PATH]", ""},
		{"user enable", "codeye user enable (--id USER_ID | --username NAME) [--reset-password [--output PATH] [--origin URL]] [--config PATH]", "Without --reset-password the earlier password works again; with it the same step clears the password and writes a single-use reset link (as login-link does)."},
		{"user admin", "codeye user admin (--id USER_ID | --username NAME) (--set | --unset) [--config PATH]", ""},
		{"source-root add", "codeye source-root add --label LABEL --path ABSOLUTE_DIR [--config PATH]", ""},
		{"source-root grant", "codeye source-root grant --root ROOT_ID --user USER_ID [--config PATH]", ""},
		{"provider add", "codeye provider add --kind github|ghes --host HOST [--api-url https://HOST/api/v3] [--config PATH]", ""},
		{"login-link", "codeye login-link --user USER_ID [--output .codeye/login-link] [--origin http://127.0.0.1:7331 | https://HOST[:PORT]] [--config PATH]", ""},
		{"serve", "codeye serve [--listen 127.0.0.1:7331] [--web-dir web/dist] [--artifact-dir .codeye/artifacts] [--reconcile-interval 5s] [--user USER_ID [--login-link-file .codeye/login-link]] [--session-ttl 12h (at most 168h)] [--state-dir DIR] [--local-listen 127.0.0.1:PORT]\n" +
			"             [--tls-cert CERT.pem --tls-key KEY.pem --public-origin https://HOST[:PORT] ... | --plain-http [--public-origin http://HOST:PORT ...]]\n" +
			"             [--retention-mode off|report|apply] [--retention-every 24h] [--retention-older-than 720h]\n" +
			"             [--instance-config /abs/config.json (with --state-dir)] [--offline] [--git-host HOST ...] [--ca-bundle /abs/ca-bundle.pem]",
			"The controller API, node protocol, pool autoscaler and schedules. A non-loopback --listen needs TLS or --plain-http; it answers on this machine's own names and addresses and on each --public-origin. --instance-config: the service configuration codeye start passes."},
		{"node token create", "codeye node token create --pool NAME [--source-root ID[,ID...]] [--output .codeye/enroll-token] [--ttl 10m] [--config PATH]", ""},
		{"node token revoke", "codeye node token revoke --id TOKEN_ID [--config PATH]", ""},
		{"node list", "codeye node list [--config PATH]", ""},
		{"node revoke", "codeye node revoke --id NODE_ID [--config PATH]", ""},
		{"scheduler set", "codeye scheduler set [--global-max-running N] [--project-max-running N] [--artifact-quota-bytes N] [--config PATH]", ""},
		{"pool set", "codeye pool set --name NAME [--min-workers N] [--max-workers N] [--idle-timeout-seconds S]\n" +
			"                  [--scale-up-cooldown-seconds S] [--scale-down-cooldown-seconds S] [--expect-revision R] [--config PATH]", ""},
		{"pool list", "codeye pool list [--config PATH]", ""},
		{"agent", "codeye agent --controller URL --state-dir DIR [--enroll-token-file PATH] [--name NAME] [--source-root ID=/abs/path ...]\n" +
			"             [--workers N | --autoscale [--max-workers N]] [--analyzer-slots 1..64] [--toolchain-path PATH] [--git /abs/git --git-host HOST ... [--git-credential-file PATH]] [--controller-sources [--controller-record PATH] [--git-user-credential-dir DIR]] [--go /abs/go] [--go-mod-cache DIR] [--node /abs/node] [--staticcheck /abs/staticcheck] [--errcheck /abs/errcheck]\n" +
			"             [--cppcheck /abs/cppcheck] [--clang-tidy /abs/clang-tidy] [--gcc /abs/gcc]\n" +
			"             [--ruff /abs/ruff] [--mypy /abs/mypy] [--pyright /abs/pyright/index.js] [--python-both-type-checkers] [--bandit /abs/bandit] [--import-linter /abs/lint-imports] [--advertise-without-baseline]\n" +
			"             [--eslint /abs/eslint/bin/eslint.js] [--tsc /abs/typescript/bin/tsc] [--dependency-cruiser /abs/dependency-cruiser.mjs]\n" +
			"             [--cargo /abs/toolchain/bin/cargo [--clippy /abs/toolchain/bin/cargo-clippy]]\n" +
			"             [--java /abs/jdk/bin/java] [--pmd /abs/pmd/lib/pmd-cli.jar] [--spotbugs /abs/spotbugs/lib/spotbugs.jar]\n" +
			"             [--java-classpath-catalog /abs/java-classpath.json]\n" +
			"             [--test-go-run REGEXP] [--test-go-race] [--test-maven-repository DIR] [--test-gradle-home DIR]\n" +
			"             [--lizard /abs/lizard] [--jscpd /abs/jscpd/run-jscpd.js] [--gitleaks /abs/gitleaks] [--opengrep /abs/opengrep]\n" +
			"             [--browser /abs/chrome]\n" +
			"             [--go-build-cache=false] [--go-build-cache-max-bytes N]\n" +
			"             [--dependency-fetch [--dependency-cache-dir DIR] [--dependency-timeout 10m] [--dependency-total-timeout 20m] [--dependency-max-bytes N]\n" +
			"              [--go-proxy LIST] [--go-sumdb NAME] [--go-private PATTERNS] [--go-noproxy PATTERNS] [--go-nosumdb PATTERNS]\n" +
			"              [--npm-registry URL] [--npm /abs/npm-cli.js] [--pnpm /abs/pnpm.cjs] [--yarn /abs/yarn.js] [--python /abs/python3] [--uv /abs/uv] [--pip-index-url URL]\n" +
			"              [--maven-repository-url URL]]\n" +
			"             [--repo-code-source-root ID ...] [--project-analysis-policy] [--protected-dir DIR ...] [--storage-quota AREA=BYTES ...] [--storage-log-dir DIR]\n" +
			"             [--retention-mode off|report|apply] [--retention-every 24h] [--retention-older-than 720h]\n" +
			"             [--opencode /abs/opencode --model PROVIDER/MODEL [--model-config-file PATH] [--model-credential-file PATH | --model-relay-file PATH]] [--model-instance-config /abs/config.json]\n" +
			"             [--model-timeout 600s] [--model-source-root ID ...] [--review-max-calls 15..2013]\n" +
			"             [--review-parallel 1..16] [--review-request-bytes 40000..1048576] [--review-output-tokens 1536..65536]\n" +
			"             [--model-effort minimal|low|medium|high|xhigh|max] [--model-roles JSON]\n" +
			"             [--model-explore] [--model-explore-budget JSON] [--opencode-copy-unused]\n" +
			"             [--opencode-login managed|store|home [--opencode-data-dir /abs/xdg-data-home]]\n" +
			"             [--model-investigation-split] [--model-investigation-perspectives] [--model-repository-map] [--model-review-supplements]\n" +
			"             [--model-review-path auto|excerpt|direct] [--model-recheck-static-off]\n" +
			"             [--offline] [--ca-bundle /abs/ca-bundle.pem]",
			"A node agent. --offline: no built-in public registry or model endpoint; --ca-bundle: the CAs the fetch, Git and model processes trust; --protected-dir: a local project folder holding or inside DIR is refused; --model-instance-config: the service configuration codeye start passes; --opencode-login store|home: the model calls use the service account's own OpenCode login (its data directory, or its whole OpenCode home) instead of a key file."},
	}},
}

const usageNotes = `Notes:
  The configuration defaults to $XDG_CONFIG_HOME/codeye/config.json (codeye up creates it). database.mode managed (the default) runs PostgreSQL in the state directory; external uses CODEYE_DATABASE_URL.
  The administration commands use the database of CODEYE_DATABASE_URL when it is set and --config is not given; otherwise the service's database from --config (default: the same path as codeye up), which must be running (codeye start).
  Only "migrate" changes the schema, except that up/start with a managed database migrate after saving a pg_dump copy.
  Sign-in links: codeye up and codeye open print them and open the browser; codeye start and codeye login-link write them to a 0600 file. Enrollment tokens go to a 0600 file and are never printed.
  Passwords are read from --password-file (mode 0600) or standard input (echo off on a Linux terminal), never from arguments.
  Runs stay queued (waiting_reason) until an enrolled node advertises a matching analysis capability.
`

// writeUsage prints the whole help: the everyday commands first.
func writeUsage(out io.Writer) {
	fmt.Fprintln(out, "CODEYE: documents, environment, static analysis and code review of a project, in one web service")
	fmt.Fprintln(out, "Help for one command: codeye COMMAND --help")
	for _, g := range usageGroups {
		fmt.Fprintf(out, "\n%s:\n", g.title)
		for _, e := range g.entries {
			writeEntry(out, e)
		}
	}
	fmt.Fprintln(out)
	fmt.Fprint(out, usageNotes)
}

func writeEntry(out io.Writer, e usageEntry) {
	fmt.Fprintf(out, "  %s\n", e.line)
	if e.about != "" {
		fmt.Fprintf(out, "      %s\n", e.about)
	}
}

// helpRequested reports a -h, -help or --help among a command's arguments
// (before a "--" that ends the options).
func helpRequested(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "-h", "-help", "--help":
			return true
		}
	}
	return false
}

// commandUsage prints the entries of the command named by args (the longest
// run of leading words some entry starts with: "user create", "user",
// "up"); false when no entry matches.
func commandUsage(out io.Writer, args []string) bool {
	var words []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			break
		}
		words = append(words, a)
	}
	for n := len(words); n > 0; n-- {
		name := strings.Join(words[:n], " ")
		var found []usageEntry
		for _, g := range usageGroups {
			for _, e := range g.entries {
				if e.command == name || strings.HasPrefix(e.command, name+" ") {
					found = append(found, e)
				}
			}
		}
		if len(found) > 0 {
			fmt.Fprintln(out, "Usage:")
			for _, e := range found {
				writeEntry(out, e)
			}
			return true
		}
	}
	return false
}
