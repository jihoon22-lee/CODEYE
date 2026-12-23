package space

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

// startGateway serves r's gateway with names resolved from hosts and every
// dial sent to upstream; dialled receives the addresses it was asked for.
func startGateway(t *testing.T, r Registries, hosts map[string]string, upstream string) (*gateway, string, chan string) {
	t.Helper()
	g := newGateway(r)
	if g == nil {
		t.Fatal("no gateway")
	}
	dialled := make(chan string, 32)
	g.resolve = func(_ context.Context, host string) ([]netip.Addr, error) {
		a, ok := hosts[host]
		if !ok {
			return nil, errors.New("no such host")
		}
		return []netip.Addr{netip.MustParseAddr(a)}, nil
	}
	g.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialled <- addr
		return (&net.Dialer{}).DialContext(ctx, network, upstream)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g.serve(l)
	t.Cleanup(g.close)
	return g, l.Addr().String(), dialled
}

// tunnel asks the gateway at addr for a tunnel to target.
func tunnel(t *testing.T, addr, target string) (int, string, net.Conn) {
	t.Helper()
	c, err := net.Dial("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	body := ""
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		body = string(b)
	}
	return resp.StatusCode, body, c
}

// The gateway opens the listed registries on their port and records every
// address with whether it was opened (TC-1661).
func TestGatewayOpensOnlyTheListedRegistries(t *testing.T) {
	up, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	go func() {
		for {
			c, err := up.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				line, _ := bufio.NewReader(c).ReadString('\n')
				fmt.Fprintf(c, "echo %s", line)
			}()
		}
	}()
	g, addr, dialled := startGateway(t, Registries{NpmRegistry: "https://npm.corp.example:8443/repo/"},
		map[string]string{"pypi.org": "151.101.0.223", "proxy.golang.org": "10.0.0.7", "npm.corp.example": "10.1.2.3", "files.pythonhosted.org": "::ffff:127.0.0.1"}, up.Addr().String())

	code, _, c := tunnel(t, addr, "PyPI.org:443")
	if code != http.StatusOK || <-dialled != "151.101.0.223:443" {
		t.Fatalf("pypi: %d", code)
	}
	fmt.Fprint(c, "hello\n")
	if got, _ := io.ReadAll(c); string(got) != "echo hello\n" {
		t.Errorf("tunnel gave %q", got)
	}
	if code, _, _ := tunnel(t, addr, "npm.corp.example:8443"); code != http.StatusOK || <-dialled != "10.1.2.3:8443" {
		t.Errorf("the operator's registry: %d", code)
	}
	for target, reason := range map[string]string{
		"example.com:443": refusedHost, "pypi.org:80": refusedHost, "npm.corp.example:443": refusedHost, "10.1.2.3:8443": refusedHost,
		"proxy.golang.org:443": refusedPrivate, "files.pythonhosted.org:443": refusedPrivate, "crates.io:443": refusedDial,
	} {
		code, body, _ := tunnel(t, addr, target)
		if code == http.StatusOK || !strings.Contains(body, reason) {
			t.Errorf("%s: %d %q, want %s", target, code, body, reason)
		}
	}
	select {
	case a := <-dialled:
		t.Errorf("a refused address was dialled: %s", a)
	default:
	}
	seen := map[string]Connection{}
	for _, x := range g.connections() {
		seen[x.Host+":"+x.Port] = x
	}
	if len(seen) != 9 || !seen["pypi.org:443"].Allowed || seen["example.com:443"].Allowed || seen["example.com:443"].Reason != refusedHost || seen["example.com:443"].Count != 1 {
		t.Errorf("recorded %+v", seen)
	}
}

// What a project's own commands download comes the way its hosts hand it out:
// GitHub and Playwright answer with another host's address. The hosts beside
// them stay closed (TC-1855).
func TestGatewayOpensWhatInstallCommandsDownload(t *testing.T) {
	sends := map[string]string{
		"github.com/o/app/releases/download/v1/app":                                "release-assets.githubusercontent.com/app",
		"github.com/o/app/archive/refs/tags/v1.zip":                                "codeload.github.com/o/app/zip/refs/tags/v1",
		"github.com/o/app/raw/main/install.sh":                                     "raw.githubusercontent.com/o/app/main/install.sh",
		"api.github.com/repos/o/app/releases/assets/1":                             "release-assets.githubusercontent.com/app",
		"cdn.playwright.dev/builds/cft/1/linux64/chrome-linux64.zip":               "storage.googleapis.com/chrome-for-testing-public/1/linux64/chrome-linux64.zip",
		"cdn.playwright.dev/dbazure/download/playwright/builds/ffmpeg/1/linux.zip": "playwright.download.prss.microsoft.com/dbazure/download/playwright/builds/ffmpeg/1/linux.zip",
		"playwright.azureedge.net/builds/chromium/1/chromium-linux.zip":            "playwright.download.prss.microsoft.com/dbazure/download/playwright/builds/chromium/1/chromium-linux.zip",
	}
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to := sends[r.Host+r.URL.Path]; to != "" {
			http.Redirect(w, r, "https://"+to, http.StatusTemporaryRedirect)
			return
		}
		fmt.Fprint(w, r.Host+r.URL.Path)
	}))
	defer up.Close()
	names := map[string]string{}
	for from, to := range sends {
		for _, u := range []string{from, to} {
			host, _, _ := strings.Cut(u, "/")
			names[host] = "140.82.112.3"
		}
	}
	g, addr, _ := startGateway(t, Registries{}, names, up.Listener.Addr().String())
	trusted := x509.NewCertPool()
	trusted.AddCert(up.Certificate())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: addr}),
		TLSClientConfig: &tls.Config{RootCAs: trusted, ServerName: "example.com"}}} // whom the test server's certificate names
	defer client.CloseIdleConnections()
	for from, to := range sends {
		resp, err := client.Get("https://" + from)
		if err != nil {
			t.Errorf("%s: %v", from, err)
			continue
		}
		got, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(got) != to {
			t.Errorf("%s gave %q, want %q", from, got, to)
		}
	}
	for _, target := range []string{"github.com:22", "github.com:80", "gist.github.com:443", "download.cypress.io:443"} {
		if code, body, _ := tunnel(t, addr, target); code != http.StatusForbidden || !strings.Contains(body, refusedHost) {
			t.Errorf("%s: %d %q", target, code, body)
		}
	}
	for _, c := range g.connections() {
		if _, listed := names[c.Host]; c.Allowed != (listed && c.Port == "443") {
			t.Errorf("recorded %+v", c)
		}
	}
}

// An http:// registry the operator set is read through whole-URL requests;
// nothing else is.
func TestGatewayForwardsReadsOfAPlainOperatorRegistry(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s %s %q", r.Method, r.Host, r.URL.Path, r.Header.Get("Proxy-Authorization"))
	}))
	defer up.Close()
	_, addr, _ := startGateway(t, Registries{Offline: true, PipIndexURL: "http://pip.corp.example:8081/simple"}, map[string]string{"pip.corp.example": "192.168.1.5"}, up.Listener.Addr().String())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: addr, User: url.UserPassword("a", "b")})}}
	resp, err := client.Get("http://pip.corp.example:8081/simple/x")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if want := `GET pip.corp.example:8081 /simple/x ""`; string(b) != want {
		t.Errorf("%q, want %q", b, want)
	}
	for _, c := range []struct{ method, url string }{{http.MethodPost, "http://pip.corp.example:8081/simple/x"}, {http.MethodGet, "http://pip.corp.example/simple/x"}, {http.MethodGet, "http://example.com/"}} {
		req, _ := http.NewRequest(c.method, c.url, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: %d", c.method, c.url, resp.StatusCode)
		}
	}
	// Offline, no public host is on the list.
	for _, target := range []string{"pypi.org:443", "cdn.playwright.dev:443", "github.com:443"} {
		if code, _, _ := tunnel(t, addr, target); code != http.StatusForbidden {
			t.Errorf("%s offline: %d", target, code)
		}
	}
}

func TestGatewayListFollowsTheOperatorsSettings(t *testing.T) {
	if g := newGateway(Registries{Offline: true, GoProxy: "off", GoSumDB: "off"}); g != nil {
		t.Errorf("an offline node without a registry has a gateway to %v", g.registries)
	}
	g := newGateway(Registries{Offline: true, GoProxy: "https://go.corp.example/goproxy|https://second.corp.example,direct", GoSumDB: "sum.corp.example+abc+key https://sums.corp.example/db", MavenRepositoryURL: "https://maven.corp.example/repo"})
	for _, h := range []string{"go.corp.example:443", "second.corp.example:443", "sums.corp.example:443", "maven.corp.example:443"} {
		if !g.registries[h].operator {
			t.Errorf("%s is not listed", h)
		}
	}
	if len(g.registries) != 4 {
		t.Errorf("%v", g.registries)
	}
	g = newGateway(Registries{GoSumDB: "sum.golang.google.cn"})
	if !g.registries["sum.golang.google.cn:443"].operator || g.registries["pypi.org:443"].operator || len(g.registries) != len(publicHosts)+1 {
		t.Errorf("%v", g.registries)
	}
}

func TestPublicAddressesOnly(t *testing.T) {
	for a, want := range map[string]bool{"151.101.0.223": true, "2606:4700::6810": true, "10.0.0.1": false, "172.16.3.4": false, "192.168.0.1": false, "127.0.0.1": false, "169.254.169.254": false,
		"100.100.100.200": false, "0.0.0.0": false, "224.0.0.1": false, "255.255.255.255": false, "::1": false, "fe80::1": false, "fd00::1": false, "64:ff9b::a00:1": false, "2002:a00:1::": false, "198.18.0.1": false} {
		if got := publicAddr(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s: %v", a, got)
		}
	}
}
