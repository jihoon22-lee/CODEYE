package space

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// publicHosts are what the install commands of a project may reach, each on
// 443: the package sources of the languages an analysis meets, Playwright's
// browsers and GitHub.
var publicHosts = []string{
	// proxy.golang.org hands large modules out from storage.googleapis.com.
	"pypi.org", "files.pythonhosted.org",
	"registry.npmjs.org", "registry.yarnpkg.com", "repo.yarnpkg.com", "nodejs.org",
	"proxy.golang.org", "sum.golang.org", "storage.googleapis.com",
	"crates.io", "index.crates.io", "static.crates.io",
	"repo.maven.apache.org", "repo1.maven.org",
	"services.gradle.org", "downloads.gradle.org", "plugins.gradle.org", "plugins-artifacts.gradle.org",
	// Playwright asks the first, up to its release 1.49 the second. Both send
	// it on to the third, for Chrome for Testing to storage.googleapis.com.
	"cdn.playwright.dev", "playwright.azureedge.net", "playwright.download.prss.microsoft.com",
	// github.com sends a release file on to release-assets and a source
	// archive to codeload. Installers look a release up at api and are
	// themselves read from raw.
	"github.com", "release-assets.githubusercontent.com", "codeload.github.com", "api.github.com", "raw.githubusercontent.com",
}

// Reasons of a refused connection.
const (
	refusedHost    = "host_not_listed"
	refusedPrivate = "private_address"
	refusedMethod  = "method_not_allowed"
	refusedDial    = "unreachable"
)

// Connection is one address commands asked the package gateway for.
type Connection struct {
	Host    string `json:"host"`
	Port    string `json:"port"`
	Allowed bool   `json:"allowed"`
	// Reason says why it was not opened.
	Reason string `json:"reason,omitempty"`
	Count  int    `json:"count"`
	// SentBytes left the space for the address and ReceivedBytes came from
	// it, encryption and headers included.
	SentBytes     int64     `json:"sent_bytes"`
	ReceivedBytes int64     `json:"received_bytes"`
	FirstAt       time.Time `json:"first_at"`
	LastAt        time.Time `json:"last_at"`
}

// registry is one address the gateway opens.
type registry struct {
	// operator: the node's operator set it, so it may be on a private
	// network.
	operator bool
	// plain: it is an http:// registry; a proxy client asks for it with the
	// whole URL instead of a tunnel.
	plain bool
}

// gateway is the only way out of a space: an HTTP proxy that opens the
// listed hosts and nothing else.
type gateway struct {
	registries map[string]registry // host:port
	resolve    func(ctx context.Context, host string) ([]netip.Addr, error)
	dial       func(ctx context.Context, network, addr string) (net.Conn, error)
	forward    http.RoundTripper

	server *http.Server
	ctx    context.Context
	stop   context.CancelFunc

	mu   sync.Mutex
	seen map[[2]string]*Connection
	// moving are the reads and writes under way on the lines.
	moving sync.WaitGroup
}

// newGateway is the gateway of a node with those registries, or nil when it
// may reach none (offline, no operator registry).
func newGateway(r Registries) *gateway {
	list := map[string]registry{}
	if !r.Offline {
		for _, h := range publicHosts {
			list[net.JoinHostPort(h, "443")] = registry{}
		}
	}
	for _, raw := range r.urls() {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		port := cmp.Or(u.Port(), map[string]string{"https": "443", "http": "80"}[u.Scheme])
		list[net.JoinHostPort(strings.ToLower(u.Hostname()), port)] = registry{operator: true, plain: u.Scheme == "http"}
	}
	if len(list) == 0 {
		return nil
	}
	g := &gateway{registries: list, seen: map[[2]string]*Connection{},
		resolve: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		dial: (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext}
	g.ctx, g.stop = context.WithCancel(context.Background())
	g.forward = &http.Transport{DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) { return g.open(ctx, addr) },
		DisableCompression: true, ResponseHeaderTimeout: time.Minute, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute}
	return g
}

// urls are the addresses of the operator's registries.
func (r Registries) urls() []string {
	out := []string{r.NpmRegistry, r.PipIndexURL, r.MavenRepositoryURL}
	for _, p := range strings.FieldsFunc(r.GoProxy, func(c rune) bool { return c == ',' || c == '|' }) {
		out = append(out, strings.TrimSpace(p)) // "direct" and "off" name no host
	}
	// GOSUMDB is off, a name, or a name and key with the address to use.
	if f := strings.Fields(r.GoSumDB); len(f) > 1 {
		out = append(out, f[1])
	} else if len(f) == 1 && f[0] != "off" {
		name, _, _ := strings.Cut(f[0], "+")
		out = append(out, "https://"+name)
	}
	return slices.DeleteFunc(out, func(s string) bool { return s == "" })
}

// serve answers on l until close.
func (g *gateway) serve(l net.Listener) {
	g.server = &http.Server{Handler: g, ReadHeaderTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10}
	go func() { _ = g.server.Serve(l) }()
}

// close ends every line. The record is whole once it returns.
func (g *gateway) close() {
	g.mu.Lock()
	g.stop()
	g.mu.Unlock()
	if g.server != nil {
		_ = g.server.Close()
	}
	if t, ok := g.forward.(*http.Transport); ok {
		t.CloseIdleConnections()
	}
	g.moving.Wait()
}

// connections are the addresses asked for so far, by first request.
func (g *gateway) connections() []Connection {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]Connection, 0, len(g.seen))
	for _, c := range g.seen {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b Connection) int {
		return cmp.Or(a.FirstAt.Compare(b.FirstAt), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Port, b.Port))
	})
	return out
}

// maxSeenHosts bounds the record of a program that asks for ever new names.
// An address on the list has its place whatever else was asked for.
const maxSeenHosts = 500

func (g *gateway) note(hostport, reason string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.record(hostport, reason); c != nil {
		c.Count++
		c.LastAt = time.Now().UTC()
	}
}

// record is the entry of an address, nil when there is no room for one more
// name. g.mu is held.
func (g *gateway) record(hostport, reason string) *Connection {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	host = host[:min(len(host), 253)]
	key := [2]string{net.JoinHostPort(host, port), reason}
	c := g.seen[key]
	if c == nil {
		if reason == refusedHost && len(g.seen) >= maxSeenHosts {
			return nil
		}
		now := time.Now().UTC()
		c = &Connection{Host: host, Port: port, Allowed: reason == "", Reason: reason, FirstAt: now, LastAt: now}
		g.seen[key] = c
	}
	return c
}

// line is an open connection to a listed address. What crosses it is added
// to the record of the address, and it ends with the gateway.
type line struct {
	net.Conn
	g              *gateway
	sent, received *int64
	// untie takes back that the gateway's end closes it.
	untie func() bool
}

func (g *gateway) line(c net.Conn, target string) *line {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.record(target, "")
	return &line{Conn: c, g: g, sent: &r.SentBytes, received: &r.ReceivedBytes, untie: context.AfterFunc(g.ctx, func() { _ = c.Close() })}
}

func (l *line) Read(p []byte) (int, error)  { return l.move(l.Conn.Read, p, l.received) }
func (l *line) Write(p []byte) (int, error) { return l.move(l.Conn.Write, p, l.sent) }

// move does one read or write and adds it to total. None begins once the
// gateway closes, and close waits for those under way.
func (l *line) move(do func([]byte) (int, error), p []byte, total *int64) (int, error) {
	l.g.mu.Lock()
	if l.g.ctx.Err() != nil {
		l.g.mu.Unlock()
		return 0, net.ErrClosed
	}
	l.g.moving.Add(1)
	l.g.mu.Unlock()
	defer l.g.moving.Done()
	n, err := do(p)
	l.g.mu.Lock()
	*total += int64(n)
	l.g.mu.Unlock()
	return n, err
}

func (l *line) CloseWrite() error {
	closeWrite(l.Conn)
	return nil
}

func (l *line) Close() error {
	l.untie()
	return l.Conn.Close()
}

func (g *gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	target, plain := r.Host, false
	if r.Method != http.MethodConnect {
		// The request of a proxy client for an http:// address.
		if r.URL.Host == "" || r.URL.Scheme != "http" {
			http.Error(w, "codeye: this port is the package gateway", http.StatusBadRequest)
			return
		}
		target, plain = net.JoinHostPort(r.URL.Hostname(), cmp.Or(r.URL.Port(), "80")), true
	}
	target = strings.ToLower(strings.Replace(target, ".:", ":", 1))
	reg, listed := g.registries[target]
	switch {
	case !listed || reg.plain != plain:
		g.refuse(w, target, refusedHost)
		return
	case plain && r.Method != http.MethodGet && r.Method != http.MethodHead:
		g.refuse(w, target, refusedMethod)
		return
	case plain:
		g.pass(w, r, target)
		return
	}
	up, err := g.open(r.Context(), target)
	if err != nil {
		g.refuse(w, target, openReason(err))
		return
	}
	defer up.Close()
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "codeye: no tunnel", http.StatusInternalServerError)
		return
	}
	inner, buffered, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer inner.Close()
	g.note(target, "")
	if _, err := inner.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		return
	}
	stop := context.AfterFunc(g.ctx, func() { _ = inner.Close() })
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(up, buffered)
		closeWrite(up)
	}()
	_, _ = io.Copy(inner, up)
	closeWrite(inner)
	<-done
}

func closeWrite(c net.Conn) {
	if t, ok := c.(interface{ CloseWrite() error }); ok {
		_ = t.CloseWrite()
	}
}

// pass forwards one read of an http:// registry the operator set.
func (g *gateway) pass(w http.ResponseWriter, r *http.Request, target string) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.URL.Host = target // the address that was checked
	for _, h := range []string{"Connection", "Proxy-Connection", "Proxy-Authorization", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade"} {
		out.Header.Del(h)
	}
	resp, err := g.forward.RoundTrip(out)
	if err != nil {
		g.refuse(w, target, openReason(err))
		return
	}
	defer resp.Body.Close()
	g.note(target, "")
	for k, v := range resp.Header {
		if k != "Connection" && k != "Transfer-Encoding" {
			w.Header()[k] = v
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (g *gateway) refuse(w http.ResponseWriter, target, reason string) {
	g.note(target, reason)
	status := http.StatusForbidden
	if reason == refusedDial {
		status = http.StatusBadGateway
	}
	http.Error(w, "codeye: "+target+" refused by the package gateway ("+reason+"); only the hosts on its list can be reached", status)
}

var errPrivate = errors.New("the name leads to a private address")

func openReason(err error) string {
	if errors.Is(err, errPrivate) {
		return refusedPrivate
	}
	return refusedDial
}

// open connects to a listed address. The addresses are looked up once and
// the checked one is dialled, so a name cannot answer differently between
// the check and the connection.
func (g *gateway) open(ctx context.Context, target string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	if !g.registries[target].operator {
		addrs = slices.DeleteFunc(addrs, func(a netip.Addr) bool { return !publicAddr(a) })
		if len(addrs) == 0 {
			return nil, errPrivate
		}
	}
	err = errors.New("no address")
	for _, a := range addrs[:min(len(addrs), 4)] {
		var c net.Conn
		if c, err = g.dial(ctx, "tcp", net.JoinHostPort(a.String(), port)); err == nil {
			return g.line(c, target), nil
		}
	}
	return nil, err
}

func (g *gateway) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap()}, nil
	}
	found, err := g.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	out := make([]netip.Addr, 0, len(found))
	for _, a := range found {
		out = append(out, a.Unmap())
	}
	return out, nil
}

// notPublic are ranges netip's own classes leave out: carrier-grade NAT,
// protocol assignments, benchmarks, documentation, reserved space and the
// IPv6 forms that carry an IPv4 address.
var notPublic = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32", "2001:db8::/32"} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

func publicAddr(a netip.Addr) bool {
	return a.IsValid() && a.IsGlobalUnicast() && !a.IsPrivate() && a.Zone() == "" &&
		!slices.ContainsFunc(notPublic, func(p netip.Prefix) bool { return p.Contains(a) })
}
