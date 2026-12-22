package space

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Of the node's /etc a space shows public certificates and settings, never a
// key, a password file or a directory named private (TC-1681).
func TestEtcShowsCertificatesAndNoKeys(t *testing.T) {
	n := newNode(t)
	etc := filepath.Join(n.home, "etc")
	for _, p := range []string{"ssl/certs/ca.pem", "ssl/certs/private/inner.key", "ssl/private/server.key", "ssl/openssl.cnf", "pki/ca-trust/extracted/pem/tls.pem", "pki/tls/private/host.key", "pki/nssdb/key4.db",
		"ca-certificates.conf", "maven/m2.conf", "maven/settings.xml", "php/8.3/cli/php.ini", "php/8.3/fpm/pool.d/www.conf", "java-21/security/java.policy", "java-21/private/x",
		"shadow", "passwd", "hosts", "fonts/fonts.conf", "gradle/init.gradle", "letsencrypt/live/x/privkey.pem", "service/state/token"} {
		n.file("etc/"+p, "x", 0o600)
	}
	n.link("etc/timezone", etc+"/missing")
	n.link("etc/crypto-policies", etc+"/ssl/private")
	n.link("etc/ld.so.conf.d", etc+"/service/state")
	binds, covers := showEtc(etc, newSight(n.home+"/account", []string{etc + "/service/state", etc + "/fonts/hidden"}))
	var shown []string
	for _, b := range binds {
		if b.Writable || b.Source != etc+strings.TrimPrefix(b.Target, "/etc") {
			t.Errorf("%+v", b)
		}
		shown = append(shown, b.Target)
	}
	if want := []string{"/etc/ssl/certs", "/etc/ssl/openssl.cnf", "/etc/pki/ca-trust/extracted", "/etc/ca-certificates.conf", "/etc/java-21", "/etc/maven/m2.conf", "/etc/php/8.3/cli"}; !slices.Equal(shown, want) {
		t.Errorf("shown %v, want %v", shown, want)
	}
	if want := []string{"/etc/ssl/certs/private", "/etc/java-21/private"}; !slices.Equal(covers, want) {
		t.Errorf("covered %v, want %v", covers, want)
	}
}

// Every other path of the node a space shows is a system tree, an allowed
// /etc entry or one of the attempt's own (TC-1660).
func TestPlanShowsNothingElseOfTheNode(t *testing.T) {
	n := newNode(t)
	tool := n.exe("srv/tool/bin/tool")
	self, work := n.exe("codeye"), filepath.Dir(n.file("work/a", "x", 0o600))
	hidden, source := filepath.Dir(n.file("srv/other/state", "x", 0o600)), filepath.Dir(n.file("srv/project/main.go", "x", 0o600))
	a, err := NewAttempt(Config{Self: self, Workspace: work, Dir: n.home + "/state", Tools: []string{tool, hidden, source}, Hidden: []string{hidden}, ProtectedRoots: []string{source}, PostgresDir: filepath.Dir(n.file("srv/pg/bin/x", "x", 0o600))})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(n.file("state/spaces/1/tmp/x", "", 0o600))
	l, err := a.plan(filepath.Dir(dir), &browserFinder{dir: n.home + "/srv/other"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]string{WorkDir: work, HomeDir: n.home + "/state/home", "/tmp": dir, "/var/tmp": dir, n.home + "/srv/tool": n.home + "/srv/tool", insideSelf: self, insideOutput: a.OutputDir(), insidePostgres: n.home + "/srv/pg/bin"}
	for _, b := range l.setup.Binds {
		if want, ok := own[b.Target]; ok {
			if b.Source != want || b.Writable != (b.Target == WorkDir || b.Target == HomeDir || strings.HasSuffix(b.Target, "tmp")) {
				t.Errorf("%+v, want %s", b, want)
			}
			delete(own, b.Target)
			continue
		}
		if !strings.HasPrefix(b.Target, "/etc/") && !(inSystem(b.Target) && b.Source == b.Target) {
			t.Errorf("%s is shown at %s", b.Source, b.Target)
		}
		if b.Writable {
			t.Errorf("%s is writable", b.Target)
		}
	}
	if len(own) != 0 {
		t.Errorf("not shown: %v", own)
	}
}
