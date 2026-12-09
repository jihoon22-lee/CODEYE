package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// tlsFake serves the fake GitHub API (githubtest) over HTTPS under
// "localhost:PORT/api/v3", as an enterprise host does, with a certificate
// of its own; caBundle is the PEM file that trusts it. No real host is
// called.
func tlsFake(t *testing.T, fake *githubtest.Server) (host, caBundle string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	inner := fake.Config.Handler
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/api/v3")
		inner.ServeHTTP(w, r)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	return "localhost:" + port, ca
}

// TC-1063: what the service start does with a token an administrator saved
// in the web, by what the start itself supplies. The saved token is kept and
// checked like a supplied one when the start supplies none (no token_env or
// token_file, an empty variable, a missing file); the account is refreshed;
// a token GitHub refuses is removed; a host GitHub cannot be asked about
// keeps it, unchecked; a token supplied by token_env or token_file replaces
// it; github.enabled=false and a host no longer in git_hosts remove it. No
// token is printed. Only the fake GitHub API (githubtest) was called.
func TestStartKeepsAdministratorSavedToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths and modes")
	}
	saved := "gh" + "p_" + strings.Repeat("s", 36)
	supplied := "gh" + "p_" + strings.Repeat("e", 36)
	fake := githubtest.New(supplied, "from-config")
	fake.Users = map[string]string{saved: "saved-by-admin"}
	defer fake.Close()
	host, ca := tlsFake(t, fake)
	base := t.TempDir()
	state := filepath.Join(base, "state")
	layout := instance.Layout{Root: state}
	api := func(_ context.Context, h string) (string, error) { return "https://" + h + "/api/v3", nil }
	file := github.PlatformCredentialFile(state)
	config := func(gh instance.GitHub, hosts ...string) *instance.Config {
		return &instance.Config{StateDir: state, GitHosts: hosts, CABundle: ca, GitHub: gh}
	}
	store := func(login string) {
		t.Helper()
		creds := github.PlatformCredentials{host: {SchemaVersion: github.CredentialSchema, Host: host, Token: saved, Source: github.SourceAdministrator, Login: login}}
		if err := github.WritePlatformCredentials(file, creds); err != nil {
			t.Fatal(err)
		}
	}
	stored := func() github.PlatformCredentials {
		t.Helper()
		creds, err := github.ReadPlatformCredentials(file)
		if err != nil {
			t.Fatal(err)
		}
		return creds
	}
	start := func(cfg *instance.Config) string {
		t.Helper()
		var out bytes.Buffer
		if _, err := writePlatformGitHub(context.Background(), cfg, layout, &out, api); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{saved, supplied} {
			if strings.Contains(out.String(), secret) {
				t.Fatalf("a token is printed:\n%s", out.String())
			}
		}
		return out.String()
	}
	tokenFile := filepath.Join(base, "github-token")
	t.Setenv("CODEYE_TEST_EMPTY_TOKEN", "")
	t.Setenv("CODEYE_TEST_SUPPLIED_TOKEN", supplied)
	empty := instance.GitHub{TokenEnv: map[string]string{host: "CODEYE_TEST_EMPTY_TOKEN"}}
	missingFile := instance.GitHub{TokenFile: map[string]string{host: tokenFile}}

	// Nothing supplied (no source, an empty variable, a missing file): the saved token stays and is checked.
	for name, gh := range map[string]instance.GitHub{"no source": {}, "empty variable": empty, "missing file": missingFile} {
		store("old-account")
		before := len(fake.Requests())
		text := start(config(gh, host))
		got := stored()[host]
		if got.Token != saved || got.Source != github.SourceAdministrator || got.Login != "saved-by-admin" || got.Unchecked || len(stored()) != 1 {
			t.Fatalf("%s: %+v\n%s", name, got, text)
		}
		if reqs := fake.Requests()[before:]; len(reqs) != 1 || reqs[0].Path != "/user" || reqs[0].Login != "saved-by-admin" {
			t.Fatalf("%s: GitHub requests %+v", name, reqs)
		}
		if !strings.Contains(text, "saved by an administrator") {
			t.Fatalf("%s: the start does not say it kept the token:\n%s", name, text)
		}
	}

	// The states shown by status and doctor name the administrator and, when the configuration has a source, what replaces it.
	states := instance.GitHubCredentialStates(config(empty, host))
	if len(states) != 1 || states[0].Source != "administrator" || states[0].ConfigSource != "env CODEYE_TEST_EMPTY_TOKEN" || !states[0].Administrator || !states[0].GitHost || states[0].State != instance.GitHubConfigured {
		t.Fatalf("%+v", states)
	}

	// GitHub refuses the saved token: it is removed.
	refusing := githubtest.New(supplied, "from-config")
	defer refusing.Close()
	refusingHost, refusingCA := tlsFake(t, refusing)
	creds := github.PlatformCredentials{refusingHost: {SchemaVersion: github.CredentialSchema, Host: refusingHost, Token: saved, Source: github.SourceAdministrator, Login: "x"}}
	if err := github.WritePlatformCredentials(file, creds); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cfg := &instance.Config{StateDir: state, GitHosts: []string{refusingHost}, CABundle: refusingCA}
	if _, err := writePlatformGitHub(context.Background(), cfg, layout, &out, func(_ context.Context, h string) (string, error) { return "https://" + h + "/api/v3", nil }); err != nil {
		t.Fatal(err)
	}
	if len(stored()) != 0 || !strings.Contains(out.String(), "token_refused") || !strings.Contains(out.String(), "the token saved by an administrator was refused and is removed") {
		t.Fatalf("a refused saved token stays: %v\n%s", stored(), out.String())
	}

	// GitHub cannot be asked: the saved token is kept, unchecked, with its account.
	store("old-account")
	fake.FailPrefix, fake.FailStatus, fake.FailBody = "/user", http.StatusServiceUnavailable, "down"
	text := start(config(instance.GitHub{}, host))
	if got := stored()[host]; got.Token != saved || got.Source != github.SourceAdministrator || got.Login != "old-account" || !got.Unchecked {
		t.Fatalf("unreachable: %+v\n%s", got, text)
	}
	fake.FailPrefix = ""

	// A token the configuration supplies replaces it (config wins).
	store("old-account")
	start(config(instance.GitHub{TokenEnv: map[string]string{host: "CODEYE_TEST_SUPPLIED_TOKEN"}}, host))
	if got := stored()[host]; got.Token != supplied || got.Source != github.SourcePlatform || got.Login != "from-config" {
		t.Fatalf("config token did not replace the saved one: %+v", got)
	}
	// A token the configuration supplies and GitHub refuses does not bring the saved one back.
	store("old-account")
	t.Setenv("CODEYE_TEST_SUPPLIED_TOKEN", "gh"+"p_"+strings.Repeat("r", 36))
	refusedText := start(config(instance.GitHub{TokenEnv: map[string]string{host: "CODEYE_TEST_SUPPLIED_TOKEN"}}, host))
	if len(stored()) != 0 {
		t.Fatalf("a refused configured token left %v", stored())
	}
	// The start says which token was refused: the configuration's, not the
	// administrator's, whose entry is not used while the configuration supplies one.
	if !strings.Contains(refusedText, "the token from the configuration was refused") || strings.Contains(refusedText, "the token saved by an administrator was refused") {
		t.Fatalf("refused configured token message:\n%s", refusedText)
	}

	// Disabled, or a host that is no longer configured: removed.
	store("old-account")
	start(config(instance.GitHub{Enabled: ptr(false)}, host))
	if len(stored()) != 0 {
		t.Fatal("github.enabled=false kept the saved token")
	}
	store("old-account")
	start(config(instance.GitHub{}, "other.example.test"))
	if _, ok := stored()[host]; ok {
		t.Fatal("a host removed from git_hosts kept the saved token")
	}
}

func ptr[T any](v T) *T { return &v }
