package instance

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
)

var tools = []string{"staticcheck", "node", "ruff"}

func cfg(state string, extra string) string {
	return `{"schema_version":"0.1","state_dir":` + q(state) + `,"database":{"mode":"external"},` +
		`"source_roots":[{"label":"work","path":` + q(filepath.Join(filepath.Dir(state), "src")) + `}]` + extra + `}`
}

func q(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }

// Serving other machines: a non-loopback listen needs TLS (certificate,
// key and an https public origin) or plain HTTP chosen explicitly; the
// local agent and the commands here then use a loopback listener (default
// the next port), and the address to share is the public origin.
func TestServeOtherMachines(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(base, "state")
	cert, key := q(filepath.Join(base, "c.pem")), q(filepath.Join(base, "k.pem"))
	tlsCfg, err := Parse([]byte(cfg(state, `,"listen":"0.0.0.0:7443","tls_cert":`+cert+`,"tls_key":`+key+`,"public_origins":["https://codeye.lan:7443"]`)), tools)
	if err != nil {
		t.Fatal(err)
	}
	if !tlsCfg.TLS() || !tlsCfg.Public() || !tlsCfg.NeedsLocalListen() || tlsCfg.Origin() != "http://127.0.0.1:7444" || tlsCfg.ServiceOrigin() != "https://codeye.lan:7443" {
		t.Fatalf("tls: origin %s service %s", tlsCfg.Origin(), tlsCfg.ServiceOrigin())
	}
	plain, err := Parse([]byte(cfg(state, `,"listen":"192.0.2.10:7331","plain_http":true,"local_listen":"127.0.0.1:7400"`)), tools)
	if err != nil {
		t.Fatal(err)
	}
	if plain.TLS() || !plain.Public() || plain.Origin() != "http://127.0.0.1:7400" || plain.ServiceOrigin() != "http://192.0.2.10:7331" {
		t.Fatalf("plain: origin %s service %s", plain.Origin(), plain.ServiceOrigin())
	}
	// Several public origins, canonical; the first is the one to share.
	multi, err := Parse([]byte(cfg(state, `,"listen":"0.0.0.0:7331","plain_http":true,"public_origins":["http://CODEYE.lan:7331/","http://codeye.vpn:80"]`)), tools)
	if err != nil || len(multi.PublicOrigins) != 2 || multi.PublicOrigins[0] != "http://codeye.lan:7331" || multi.PublicOrigins[1] != "http://codeye.vpn" || multi.ServiceOrigin() != "http://codeye.lan:7331" {
		t.Fatalf("multi: %v %v %s", err, multi.PublicOrigins, multi.ServiceOrigin())
	}
	if a := multi.ServiceAddresses(); len(a) < 4 || a[0].Origin != "http://codeye.lan:7331" || a[2].Origin != "http://127.0.0.1:7331" {
		t.Fatalf("addresses %v", a)
	}
	// A wildcard listen without origins shares one of this machine's own
	// addresses, never 0.0.0.0.
	wild, err := Parse([]byte(cfg(state, `,"listen":"0.0.0.0:7331","plain_http":true`)), tools)
	if err != nil || strings.Contains(wild.ServiceOrigin(), "0.0.0.0") || !strings.HasPrefix(wild.ServiceOrigin(), "http://") {
		t.Fatalf("wildcard: %v %s", err, wild.ServiceOrigin())
	}
	// A loopback alias over plain HTTP needs no second listener.
	alias, err := Parse([]byte(cfg(state, `,"listen":"127.0.0.2:7331","plain_http":true`)), tools)
	if err != nil || alias.NeedsLocalListen() || alias.Origin() != "http://127.0.0.2:7331" || alias.ServiceOrigin() != "http://127.0.0.2:7331" {
		t.Fatalf("alias: %v", err)
	}
	for name, extra := range map[string]string{
		"non-loopback without TLS":  `,"listen":"0.0.0.0:7331"`,
		"TLS and plain":             `,"listen":"0.0.0.0:7443","tls_cert":` + cert + `,"tls_key":` + key + `,"public_origins":["https://codeye.lan:7443"],"plain_http":true`,
		"TLS without origin":        `,"listen":"0.0.0.0:7443","tls_cert":` + cert + `,"tls_key":` + key,
		"TLS with an http origin":   `,"listen":"0.0.0.0:7443","tls_cert":` + cert + `,"tls_key":` + key + `,"public_origins":["http://codeye.lan:7443"]`,
		"key without cert":          `,"listen":"0.0.0.0:7443","tls_key":` + key + `,"public_origins":["https://codeye.lan:7443"]`,
		"relative cert":             `,"listen":"0.0.0.0:7443","tls_cert":"c.pem","tls_key":` + key + `,"public_origins":["https://codeye.lan:7443"]`,
		"plain with https origin":   `,"listen":"0.0.0.0:7331","plain_http":true,"public_origins":["https://codeye.lan"]`,
		"origin without TLS/plain":  `,"public_origins":["https://codeye.lan"]`,
		"origin with a path":        `,"listen":"0.0.0.0:7331","plain_http":true,"public_origins":["http://codeye.lan/app"]`,
		"origin as a string":        `,"listen":"0.0.0.0:7331","plain_http":true,"public_origins":"http://codeye.lan"`,
		"non-loopback local listen": `,"listen":"0.0.0.0:7331","plain_http":true,"local_listen":"0.0.0.0:7400"`,
	} {
		if _, err := Parse([]byte(cfg(state, extra)), tools); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestParseDefaultsAndStrictness(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(base, "state")
	c, err := Parse([]byte(cfg(state, `,"agent":{"tools":{"staticcheck":`+q(filepath.Join(base, "sc"))+`}},"quota":{"workspace_bytes":5,"artifacts_bytes":7}`)), tools)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != DefaultListen || c.Agent.MaxWorkers != DefaultMaxWorkers() || c.Agent.MaxWorkers < 1 || c.Agent.MaxWorkers > 4 ||
		len(c.GitHosts) != 1 || c.GitHosts[0] != "github.com" || c.Stop.DrainTimeoutSeconds != DefaultDrainSeconds || c.Stop.CancelTimeoutSeconds != DefaultCancelSeconds || (runtime.GOOS != "windows" && c.Agent.ToolchainPath != DefaultToolchainPath) {
		t.Fatalf("defaults %+v", c)
	}
	if got := c.Quota.NodeLimits(); len(got) != 1 || got["workspace"] != 5 || c.Quota.Limit("artifacts") != 7 {
		t.Fatalf("limits %v", got)
	}
	if c.Origin() != "http://127.0.0.1:7331" {
		t.Fatal(c.Origin())
	}
	for name, raw := range map[string]string{
		"unknown field":             cfg(state, `,"secret_token":"x"`),
		"bad schema":                strings.Replace(cfg(state, ""), `"0.1"`, `"9.9"`, 1),
		"relative state":            cfg("state", ""),
		"public listen":             cfg(state, `,"listen":"0.0.0.0:7331"`),
		"no port":                   cfg(state, `,"listen":"127.0.0.1:0"`),
		"unknown db mode":           strings.Replace(cfg(state, ""), `"external"`, `"sqlite"`, 1),
		"unknown tool":              cfg(state, `,"agent":{"tools":{"cppcheck2":"/x"}}`),
		"relative tool":             cfg(state, `,"agent":{"tools":{"ruff":"ruff"}}`),
		"negative quota":            cfg(state, `,"quota":{"logs_bytes":-1}`),
		"model name trailing space": cfg(state, `,"agent":{"model":{"name":"openai/gpt 6 "}}`),
		"model timeout":             cfg(state, `,"agent":{"model":{"timeout_seconds":1801}}`),
		"unknown effort":            cfg(state, `,"agent":{"model":{"effort":"extreme"}}`),
		"unknown role":              cfg(state, `,"agent":{"model":{"roles":{"probe":{"effort":"low"}}}}`),
		"role output":               cfg(state, `,"agent":{"model":{"roles":{"verify":{"output_tokens":70000}}}}`),
		"role timeout":              cfg(state, `,"agent":{"model":{"roles":{"verify":{"timeout_seconds":1801}}}}`),
		"role field":                cfg(state, `,"agent":{"model":{"roles":{"verify":{"reasoning":"high"}}}}`),
		"relay and key":             cfg(state, `,"agent":{"model":{"relay_file":"/r","credential_file":"/k"}}`),
		"short cancel":              cfg(state, `,"stop":{"cancel_timeout_seconds":5}`),
		"low call ceiling":          cfg(state, `,"agent":{"model":{"opencode":`+q(filepath.Join(base, "oc"))+`,"name":"p/m","review_max_calls":14}}`),
		"high call ceiling":         cfg(state, `,"agent":{"model":{"opencode":`+q(filepath.Join(base, "oc"))+`,"name":"p/m","review_max_calls":2014}}`),
		"no review parallelism":     cfg(state, `,"agent":{"model":{"opencode":`+q(filepath.Join(base, "oc"))+`,"name":"p/m","review_parallel":-1}}`),
		"high review parallelism":   cfg(state, `,"agent":{"model":{"opencode":`+q(filepath.Join(base, "oc"))+`,"name":"p/m","review_parallel":17}}`),
		"backup in state":           cfg(state, `,"backup_dir":`+q(filepath.Join(state, "b"))),
		"negative analyzer slots":   cfg(state, `,"agent":{"analyzer_slots":-1}`),
		"high analyzer slots":       cfg(state, `,"agent":{"analyzer_slots":65}`),
		"negative go build cache":   cfg(state, `,"agent":{"go_build_cache":{"max_bytes":-1}}`),
		"unknown go build cache":    cfg(state, `,"agent":{"go_build_cache":{"dir":"/x"}}`),
		"git host IP":               cfg(state, `,"git_hosts":["127.0.0.1"]`),
		"git host URL":              cfg(state, `,"git_hosts":["https://github.com"]`),
		"git host twice":            cfg(state, `,"git_hosts":["github.com","GitHub.com"]`),
		"relative git":              cfg(state, `,"agent":{"git":"git"}`),
		"trailing":                  cfg(state, "") + "{}",
	} {
		if _, err := Parse([]byte(raw), tools); err == nil {
			t.Errorf("%s accepted", name)
		} else if strings.Contains(err.Error(), "secret_token") && name != "unknown field" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A source root may contain the state dir ($HOME holds both); a root
	// inside the state dir is refused.
	home := `{"schema_version":"0.1","state_dir":` + q(state) + `,"database":{"mode":"external"},"source_roots":[{"label":"w","path":` + q(base) + `}]}`
	if _, err := Parse([]byte(home), tools); err != nil {
		t.Fatalf("state_dir inside a source root refused: %v", err)
	}
	bad := `{"schema_version":"0.1","state_dir":` + q(state) + `,"database":{"mode":"external"},"source_roots":[{"label":"w","path":` + q(filepath.Join(state, "x")) + `}]}`
	if _, err := Parse([]byte(bad), tools); err == nil {
		t.Fatal("a source root inside state_dir accepted")
	}
	// Explicit Git hosts are lowercased; [] turns Git sources off.
	if c, err := Parse([]byte(cfg(state, `,"git_hosts":["GHE.example:8443"]`)), tools); err != nil || len(c.GitHosts) != 1 || c.GitHosts[0] != "ghe.example:8443" {
		t.Fatalf("git hosts %v %v", c, err)
	}
	if c, err := Parse([]byte(cfg(state, `,"git_hosts":[]`)), tools); err != nil || len(c.GitHosts) != 0 {
		t.Fatalf("no git hosts %v %v", c, err)
	}
}

func TestRecordsAndIdentityArePrivate(t *testing.T) {
	if Supported() != nil {
		t.Skip("service process management is Linux-only")
	}
	l := Layout{Root: filepath.Join(t.TempDir(), "state")}
	if err := l.Prepare(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{l.Root, l.RunDir(), l.LogDir(), l.AgentDir(), l.ArtifactDir()} {
		st, err := os.Stat(d)
		if err != nil || st.Mode().Perm() != 0o700 {
			t.Fatalf("%s mode %v", d, st.Mode())
		}
	}
	if r, err := l.ReadRecord(RoleAgent); r != nil || err != nil {
		t.Fatal("no record expected")
	}
	if err := l.WriteRecord(Record{Role: RoleAgent, PID: os.Getpid(), StartTime: 1, Executable: "/x", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(filepath.Join(l.RunDir(), "agent.json"))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("record mode %v", st.Mode())
	}
	r, err := l.ReadRecord(RoleAgent)
	if err != nil || r.PID != os.Getpid() {
		t.Fatal(err)
	}
	// Our pid with another start time is a reused pid: never "running".
	if got := r.State(); got != ProcReused {
		t.Fatalf("state %s", got)
	}
	if err := l.WriteIdentity("u-1"); err != nil {
		t.Fatal(err)
	}
	if id, err := l.ReadIdentity(); err != nil || id.UserID != "u-1" {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.RunDir(), "controller.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ReadRecord(RoleController); err == nil {
		t.Fatal("corrupt record accepted")
	}
	// A group-writable state dir is restricted to 0700 again.
	if err := os.Chmod(l.Root, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := l.Prepare(); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(l.Root); st.Mode().Perm() != 0o700 {
		t.Fatal("state dir not restricted")
	}
	// A symlinked state dir is refused.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(l.Root, link); err != nil {
		t.Fatal(err)
	}
	if err := (Layout{Root: link}).Prepare(); err == nil {
		t.Fatal("symlinked state dir accepted")
	}
}

// TC-125 consistency part: stale records, a reused pid, an agent holding its
// lock without a record, the lock is exclusive, and a verified signal never
// reaches a process whose pid was reused.
func TestInspectFindsStaleAndUnrecordedProcesses(t *testing.T) {
	if Supported() != nil {
		t.Skip("service process management is Linux-only")
	}
	l := Layout{Root: filepath.Join(t.TempDir(), "state")}
	if err := l.Prepare(); err != nil {
		t.Fatal(err)
	}
	c := l.Inspect("", true)
	if len(c.Issues) != 0 || c.Running(RoleAgent) {
		t.Fatalf("empty state %+v", c)
	}
	// A process that ran and exited.
	cmd, rec, err := Spawn(RoleController, "/bin/true", nil, nil, l.Root, l.LogFile(RoleController))
	if err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if err := l.WriteRecord(rec); err != nil {
		t.Fatal(err)
	}
	c = l.Inspect("", true)
	if strings.Join(c.Issues, ",") != IssueStaleRecord || c.Processes[0].State != ProcExited {
		t.Fatalf("stale %+v", c)
	}
	// A live process recorded with another start time (pid reuse) is not
	// ours: not running, and a verified signal does not reach it.
	sleeper := exec.Command("/bin/sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })
	reused := Record{Role: RoleAgent, PID: sleeper.Process.Pid, StartTime: 1, Executable: "/bin/sleep", StartedAt: time.Now()}
	if err := l.WriteRecord(reused); err != nil {
		t.Fatal(err)
	}
	if err := reused.Terminate(); err != ErrProcessReused {
		t.Fatalf("terminate reused: %v", err)
	}
	if err := reused.Drain(); err != ErrProcessReused {
		t.Fatalf("drain reused: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if id, err := procid.Read(sleeper.Process.Pid); err != nil || id.Zombie {
		t.Fatal("unrelated process was signalled")
	}
	if c = l.Inspect("", true); c.Processes[1].State != ProcReused {
		t.Fatalf("reused %+v", c)
	}
	_ = l.RemoveRecord(RoleAgent)
	// An agent lock held by a process without a record.
	if err := os.WriteFile(filepath.Join(l.AgentDir(), "agent.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	holder := exec.Command("/usr/bin/flock", filepath.Join(l.AgentDir(), "agent.lock"), "/bin/sleep", "60")
	if _, err := exec.LookPath("/usr/bin/flock"); err != nil {
		t.Skip("flock(1) not available")
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
	deadline := time.Now().Add(5 * time.Second)
	for {
		if held, _ := l.AgentLockHeld(); held {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lock never observed held")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c = l.Inspect("", true); !strings.Contains(strings.Join(c.Issues, ","), IssueAgentWithoutRecord) {
		t.Fatalf("unrecorded agent %+v", c)
	}
	if c = l.Inspect("", false); strings.Contains(strings.Join(c.Issues, ","), IssueAgentWithoutRecord) {
		t.Fatal("lock probed although disabled")
	}
	// The service lock is exclusive.
	unlock, err := l.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Lock(); err != ErrBusy {
		t.Fatalf("second lock: %v", err)
	}
	unlock()
	if runtime.GOOS != "linux" {
		t.Skip()
	}
}

// TC-377: a decode error says where it is without echoing values: the
// line and column of a syntax error, the line of an unknown field, the line
// near a value of the wrong type, the end of an unfinished file.
func TestConfigDecodeErrorsSayWhere(t *testing.T) {
	for _, c := range []struct {
		name, raw, want string
	}{
		{"missing comma", "{\n  \"schema_version\": \"0.1\"\n  \"listen\": \"127.0.0.1:7331\"\n}", "JSON syntax error at line 3, column 3"},
		{"unknown field", "{\n  \"schema_version\": \"0.1\",\n\n  \"lisen\": \"x\"\n}", `unknown field "lisen" (line 4)`},
		{"wrong type", "{\n  \"schema_version\": \"0.1\",\n  \"offline\": \"yes\"\n}", `field "offline" has the wrong type (near line 3)`},
		{"unfinished", "{\n  \"schema_version\": \"0.1\",\n", "the file ends before the JSON document is complete (line 2)"},
		{"trailing comma", "{\"schema_version\": \"0.1\",}", "JSON syntax error at line 1, column 26"},
	} {
		_, err := Parse([]byte(c.raw), nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("%s: a value is echoed: %v", c.name, err)
		}
	}
}

// TC-377: Load names the file in every error.
func TestLoadNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "none.json")
	if _, err := Load(missing, nil); err == nil || strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "not shown") {
		t.Errorf("missing explicit path: %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	def, _ := DefaultPath()
	if _, err := Load(def, nil); err == nil || !strings.Contains(err.Error(), def) {
		t.Errorf("missing default path: %v", err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{\"schema_version\": \"9\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad, nil); err == nil || !strings.HasPrefix(err.Error(), bad+": config is not valid: schema_version") {
		t.Errorf("invalid: %v", err)
	}
	if _, err := EditFile(bad, nil, ConfigEdit{}); err == nil || !strings.Contains(err.Error(), bad) {
		t.Errorf("edit: %v", err)
	}
}

// TC-377: a --config value is shown only as a plain path of an existing file
// or the default path; a public origin's user and password never are.
func TestConfigValuesAreNotEchoed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	file := filepath.Join(dir, "config.json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	def, _ := DefaultPath()
	for path, shown := range map[string]bool{file: true, def: true, filepath.Join(dir, "none.json"): false, "postgres://u:pw@h/db": false, filepath.Join(dir, "a@b.json"): false, "secret": false} {
		got := PathForMessage(path)
		if (got == path) != shown || (!shown && (strings.Contains(got, "pw") || strings.Contains(got, "secret"))) {
			t.Errorf("%q shown as %q", path, got)
		}
	}
	for _, o := range []string{"https://user:hunter2@codeye.example:7443/path", "user:hunter2@codeye.example:7443/x"} {
		raw := `{"schema_version":"0.1","state_dir":` + q(filepath.Join(dir, "s")) + `,"listen":"0.0.0.0:7443","tls_cert":` + q(filepath.Join(dir, "c.pem")) + `,"tls_key":` + q(filepath.Join(dir, "k.pem")) + `,"public_origins":["` + o + `"]}`
		_, err := Parse([]byte(raw), nil)
		if err == nil || !strings.Contains(err.Error(), "public_origins") || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "user:") {
			t.Errorf("%s: %v", o, err)
		}
	}
	if got := withoutUserinfo("https://u:p@h:1/x@y"); got != "https://h:1/x@y" {
		t.Errorf("%s", got)
	}
}

// TC-377: the line of an unknown field comes from the file's tokens: a string
// value of the same text does not count, and when the name is a key in more
// than one place no line is given rather than a wrong one. Columns count
// characters.
func TestConfigErrorPositionsAreExact(t *testing.T) {
	state := `"state_dir":` + q(filepath.Join(t.TempDir(), "s")) + ``
	parse := func(body string) string {
		_, err := Parse([]byte("{\n"+body+"\n}"), nil)
		if err == nil {
			t.Fatal("accepted")
		}
		return err.Error()
	}
	// "lisen" is a value on line 2 and the unknown key on line 4.
	got := parse(`"schema_version":"0.1","backup_dir":"lisen",` + "\n" + state + `,` + "\n" + `"lisen":"x"`)
	if !strings.Contains(got, `unknown field "lisen" (line 4)`) {
		t.Errorf("a value of the same text confused the line: %s", got)
	}
	// The same unknown key twice: no line.
	got = parse(`"schema_version":"0.1",` + "\n" + `"agent":{"zzz":1},` + "\n" + `"zzz":2,` + state)
	if !strings.Contains(got, `unknown field "zzz"`) || strings.Contains(got, "(line") {
		t.Errorf("an ambiguous key got a line: %s", got)
	}
	// Columns count characters, not bytes.
	got = parse(`"schema_version":"0.1",` + "\n" + `"é한":"x" "y":1`)
	if !strings.Contains(got, "line 3, column 10") {
		t.Errorf("columns: %s", got)
	}
}
