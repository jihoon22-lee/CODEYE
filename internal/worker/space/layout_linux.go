package space

import (
	"encoding/xml"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Paths of the platform's own files inside a space.
const (
	insideSelf     = "/opt/codeye/bin/codeye"
	insideLinks    = "/opt/codeye/links"
	insidePostgres = "/opt/codeye/postgres"
	insideDatabase = "/opt/codeye/database"
	insideCA       = "/etc/codeye/ca.pem"
	insideTrust    = "/etc/codeye/ca.jks"
	insideOutput   = "/run/codeye/commands"
	// gatewayPort is above the ports the kernel hands out by itself.
	gatewayPort = 61808
)

// shownEtc are the entries of the node's /etc a program may need: the
// linker's, public certificates, fonts, the languages' own settings. Of a
// directory that may also hold keys or passwords only the harmless part is
// named. The accounts, the hosts and everything else stay out.
var shownEtc = []string{
	"ld.so.cache", "ld.so.conf", "ld.so.conf.d", "alternatives",
	"ssl/certs", "ssl/openssl.cnf", "pki/ca-trust/extracted", "ca-certificates.conf", "crypto-policies",
	"fonts", "localtime", "timezone", "os-release", "debian_version", "redhat-release",
	"mime.types", "magic", "services", "protocols", "locale.alias",
	"java-*", "python3*", "maven/m2.conf", "maven/logging", "php/*/cli", "php/*/mods-available", "php.ini", "php.d", "chromium.d",
}

// showEtc is what a space shows of the /etc at dir: the entries of shownEtc
// that sight allows, and the directories below them named private, which
// are covered whatever they hold.
func showEtc(dir string, sight sight) (binds []bind, covers []string) {
	for _, pattern := range shownEtc {
		found, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, p := range found {
			source, err := filepath.EvalSymlinks(p)
			if err != nil || !sight.allows(source) {
				continue // a dangling link shows nothing
			}
			target := "/etc" + strings.TrimPrefix(p, dir)
			binds = append(binds, bind{Source: source, Target: target})
			_ = filepath.WalkDir(source, func(below string, d fs.DirEntry, err error) error {
				if d != nil && d.IsDir() && d.Name() == privateDir {
					covers = append(covers, target+strings.TrimPrefix(below, source))
					return filepath.SkipDir
				}
				return nil
			})
		}
	}
	return binds, covers
}

// oldMounts lets a test take the way of kernels before 5.12.
var oldMounts bool

// layout is what one stage's space is made of.
type layout struct {
	setup setup
	env   map[string]string
}

// plan decides the content of a space. dir is the space's own directory with
// root, tmp and the control socket; find is the node's browser; packages
// says the gateway is open, and database that the space keeps its database.
func (a *Attempt) plan(dir string, find *browserFinder, packages, database bool) (layout, error) {
	cfg, sight := a.cfg, a.sight()
	tools := viewTools(cfg.Tools, sight)
	s := setup{Root: filepath.Join(dir, "root"), Dirs: []string{WorkDir, HomeDir, "/tmp", "/opt"}, Self: insideSelf, OldMounts: oldMounts}

	real := func(p string) (string, error) { return filepath.EvalSymlinks(p) }
	show := func(source, target string, writable bool) error {
		src, err := real(source)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(source), err)
		}
		s.Binds = append(s.Binds, bind{Source: src, Target: target, Writable: writable})
		return nil
	}
	for _, t := range systemTrees {
		if isDir(t) {
			_ = show(t, t, false)
		}
	}
	for _, l := range systemLinks {
		if to, err := os.Readlink(l); err == nil {
			s.Links = append(s.Links, link{Path: l, To: to})
		} else if isDir(l) {
			_ = show(l, l, false)
		}
	}
	etc, covers := showEtc("/etc", sight)
	s.Binds, s.Covers = append(s.Binds, etc...), covers
	// The writable ones come before the tools: a tool may lie below them.
	for _, w := range [][2]string{{cfg.Workspace, WorkDir}, {a.homeDir(), HomeDir}, {filepath.Join(dir, "tmp"), "/tmp"}, {filepath.Join(dir, "tmp"), "/var/tmp"}} {
		if err := show(w[0], w[1], true); err != nil {
			return layout{}, err
		}
	}
	for _, p := range append(tools.Shown, find.shown()...) {
		if !inSystem(p) && sight.allows(p) && !slices.ContainsFunc(s.Binds, func(b bind) bool { return b.Source == p && b.Target == p }) {
			if err := show(p, p, false); err != nil {
				return layout{}, err
			}
		}
	}
	if err := show(cfg.Self, insideSelf, false); err != nil {
		return layout{}, err
	}
	if err := show(a.OutputDir(), insideOutput, false); err != nil {
		return layout{}, err
	}
	if postgres := a.postgresDir(); postgres != "" {
		if err := show(postgres, insidePostgres, false); err != nil {
			return layout{}, err
		}
		if database {
			if err := show(a.databaseDir(), insideDatabase, true); err != nil {
				return layout{}, err
			}
		}
	}
	if cfg.CABundle != "" {
		if err := show(cfg.CABundle, insideCA, false); err != nil {
			return layout{}, err
		}
		if err := show(a.trustStorePath(), insideTrust, false); err != nil {
			return layout{}, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(tools.Links)) {
		s.Links = append(s.Links, link{Path: insideLinks + "/" + name, To: tools.Links[name]})
	}
	// A system tree is shown whole, so a hidden path in one is covered.
	for _, h := range sight.hidden {
		for _, b := range s.Binds {
			if h != b.Source && below(h, b.Source) && !b.Writable {
				s.Covers = append(s.Covers, filepath.Join(b.Target, strings.TrimPrefix(h, b.Source)))
			}
		}
	}
	uid, gid := os.Getuid(), os.Getgid()
	s.Files = []file{
		{"/etc/passwd", fmt.Sprintf("user:x:%d:%d:user:%s:/bin/sh\n", uid, gid, HomeDir) + unlessRoot(uid, "root:x:0:0:root:/root:/usr/sbin/nologin\n") + "nobody:x:65534:65534:nobody:/:/usr/sbin/nologin\n"},
		{"/etc/group", fmt.Sprintf("user:x:%d:\n", gid) + unlessRoot(gid, "root:x:0:\n") + "nogroup:x:65534:\n"},
		{"/etc/hosts", "127.0.0.1 localhost codeye\n::1 localhost\n"},
		{"/etc/nsswitch.conf", "passwd: files\ngroup: files\nhosts: files dns\n"},
		{"/etc/resolv.conf", ""},
		{"/etc/machine-id", a.machineID + "\n"},
	}
	if packages {
		s.GatewayPort = gatewayPort
	}
	s.HomeFiles = a.homeFiles(packages)
	return layout{setup: s, env: a.environment(tools, find.executable, packages)}, nil
}

// accountHome is the home whose directories stay out of sight and whose
// caches may hold a browser.
func (a *Attempt) accountHome() string {
	if a.cfg.Home != "" {
		return a.cfg.Home
	}
	if u, err := user.Current(); err == nil {
		return u.HomeDir
	}
	return ""
}

// sight is what of the node the spaces of this attempt may show. The
// project's source and the attempt's own directories are out of sight
// without being named: what a stage needs of them has its place inside.
func (a *Attempt) sight() sight {
	return newSight(a.accountHome(), slices.Concat([]string{a.cfg.Dir, a.cfg.Workspace, a.cfg.TempParent}, a.cfg.ProtectedRoots, a.cfg.Hidden))
}

// postgresDir is the PostgreSQL a space shows, or "" for none. It may lie in
// a hidden installation of the service, but must not hold a hidden path.
func (a *Attempt) postgresDir() string {
	if a.cfg.PostgresDir == "" || a.sight().holdsHidden(resolved(a.cfg.PostgresDir)) {
		return ""
	}
	return a.cfg.PostgresDir
}

func unlessRoot(id int, line string) string {
	if id == 0 {
		return ""
	}
	return line
}

// environment is what every command of a space starts with. Nothing of the
// worker's own environment is in it.
func (a *Attempt) environment(tools toolView, browser string, packages bool) map[string]string {
	path := []string{HomeDir + "/.local/bin", HomeDir + "/.cargo/bin", HomeDir + "/go/bin"}
	path = append(append(append(path, insideLinks), tools.Path...), systemPath...)
	env := map[string]string{
		"HOME": HomeDir, "USER": "user", "LOGNAME": "user", "SHELL": "/bin/sh", "LANG": "C.UTF-8", "TERM": "dumb", "TMPDIR": "/tmp",
		"NO_COLOR": "1", "PYTHONUNBUFFERED": "1", "PYTHONDONTWRITEBYTECODE": "1",
		// The working copy and the home are thrown away after the analysis:
		// an install into the account's own directory needs no environment.
		"PIP_BREAK_SYSTEM_PACKAGES": "1", "PIP_DISABLE_PIP_VERSION_CHECK": "1", "PIP_NO_INPUT": "1",
		"npm_config_prefix": HomeDir + "/.local", "npm_config_update_notifier": "false", "npm_config_audit": "false", "npm_config_fund": "false",
		"YARN_ENABLE_TELEMETRY": "0", "NEXT_TELEMETRY_DISABLED": "1", "DO_NOT_TRACK": "1",
		"GOTELEMETRY": "off",
		// What these packages download while they are installed can be missing
		// for this system or on a host that is not open, and the whole install
		// would fail with it. The commands of Playwright and Puppeteer that
		// install a browser do so whatever is set here.
		"PUPPETEER_SKIP_DOWNLOAD": "1", "PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD": "1", "CYPRESS_INSTALL_BINARY": "0", "SENTRYCLI_SKIP_DOWNLOAD": "1",
	}
	if a.postgresDir() != "" {
		path = append(path, insidePostgres+"/bin")
	}
	env["PATH"] = strings.Join(path, ":")
	if java := tools.Roots["java"]; java != "" {
		env["JAVA_HOME"] = java
	}
	if browser != "" {
		// The project's own browser tests find it too.
		env["CHROME_BIN"], env["PUPPETEER_EXECUTABLE_PATH"] = browser, browser
	}
	r := a.cfg.Registries
	for k, v := range map[string]string{
		"npm_config_registry": r.NpmRegistry, "YARN_NPM_REGISTRY_SERVER": r.NpmRegistry, "PIP_INDEX_URL": r.PipIndexURL, "UV_DEFAULT_INDEX": r.PipIndexURL,
		"GOSUMDB": r.GoSumDB, "GOPRIVATE": r.GoPrivate, "GONOPROXY": r.GoNoProxy, "GONOSUMDB": r.GoNoSumDB,
	} {
		if v != "" {
			env[k] = v
		}
	}
	if !packages {
		// Without a way out a tool says at once that a package is missing,
		// instead of trying the network until it gives up.
		maps.Copy(env, map[string]string{"npm_config_offline": "true", "PIP_NO_INDEX": "1", "UV_OFFLINE": "1", "CARGO_NET_OFFLINE": "true", "GOPROXY": "off"})
	} else {
		proxy := "http://127.0.0.1:" + strconv.Itoa(gatewayPort)
		for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "npm_config_https_proxy", "npm_config_proxy", "YARN_HTTPS_PROXY", "YARN_HTTP_PROXY"} {
			env[k] = proxy
		}
		// Node's own fetch and Electron's installer take the proxy only when
		// they are told to.
		env["NODE_USE_ENV_PROXY"], env["ELECTRON_GET_USE_PROXY"] = "1", "1"
		// The Go proxy has every public module. For any other the space has no
		// credentials, so asking its source would not help.
		env["GOPROXY"] = "https://proxy.golang.org"
		if r.GoProxy != "" {
			env["GOPROXY"] = r.GoProxy
		}
	}
	if packages && !r.Offline {
		// Of the two places uv takes a Python from, the one that is open.
		env["UV_PYTHON_INSTALL_MIRROR"] = "https://github.com/astral-sh/python-build-standalone/releases/download"
	} else {
		// Both would come from GitHub.
		env["ELECTRON_SKIP_BINARY_DOWNLOAD"], env["UV_PYTHON_DOWNLOADS"] = "1", "never"
	}
	env["NO_PROXY"], env["no_proxy"] = "localhost,127.0.0.1,::1", "localhost,127.0.0.1,::1"
	if a.cfg.CABundle != "" {
		maps.Copy(env, executor.CAEnv(insideCA))
		env["MAVEN_OPTS"] = "-Djavax.net.ssl.trustStore=" + insideTrust + " -Djavax.net.ssl.trustStorePassword=" + trustStorePassword
	}
	return env
}

// homeFiles are the settings of the tools that read no environment. They
// are written anew for every space: the way out may have closed.
func (a *Attempt) homeFiles(packages bool) []file {
	var m, g strings.Builder
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	port := strconv.Itoa(gatewayPort)
	m.WriteString("<settings>\n")
	g.WriteString("org.gradle.daemon=false\n")
	if packages {
		m.WriteString("  <proxies>\n")
		for _, scheme := range []string{"https", "http"} {
			fmt.Fprintf(&m, "    <proxy><id>gateway-%s</id><active>true</active><protocol>%s</protocol><host>127.0.0.1</host><port>%s</port><nonProxyHosts>localhost|127.*</nonProxyHosts></proxy>\n", scheme, scheme, port)
			fmt.Fprintf(&g, "systemProp.%s.proxyHost=127.0.0.1\nsystemProp.%s.proxyPort=%s\n", scheme, scheme, port)
		}
		m.WriteString("  </proxies>\n")
		g.WriteString("systemProp.http.nonProxyHosts=localhost|127.*\n")
	} else {
		m.WriteString("  <offline>true</offline>\n")
	}
	if u := a.cfg.Registries.MavenRepositoryURL; u != "" {
		fmt.Fprintf(&m, "  <mirrors><mirror><id>operator</id><mirrorOf>central</mirrorOf><url>%s</url><blocked>false</blocked></mirror></mirrors>\n", esc(u))
	}
	m.WriteString("</settings>\n")
	if a.cfg.CABundle != "" {
		fmt.Fprintf(&g, "systemProp.javax.net.ssl.trustStore=%s\nsystemProp.javax.net.ssl.trustStorePassword=%s\n", insideTrust, trustStorePassword)
	}
	return []file{{".m2/settings.xml", m.String()}, {".gradle/gradle.properties", g.String()}}
}
