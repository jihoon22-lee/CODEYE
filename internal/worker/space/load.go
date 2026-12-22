package space

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// LoadCommand is the hidden subcommand of the codeye executable that puts
// load on an app of the space. It reads a LoadRequest as JSON on its
// standard input and prints a LoadResult.
const LoadCommand = "load"

// Limits and defaults of one load run.
const (
	maxLoadConcurrency = 64
	maxLoadSeconds     = 60
	maxLoadRequests    = 200000
	maxLoadBody        = 1 << 20
	defaultConcurrency = 1
	defaultLoadSeconds = 10
	loadAnswerWait     = 30 * time.Second
)

// LoadRequest is one load run against an app of the space. It ends after
// Requests requests or after Seconds, whichever comes first.
type LoadRequest struct {
	URL         string            `json:"url"`
	Method      string            `json:"method,omitempty"`
	Body        string            `json:"body,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Concurrency int               `json:"concurrency,omitempty"`
	Seconds     int               `json:"seconds,omitempty"`
	Requests    int               `json:"requests,omitempty"`
}

// LoadResult is what one load run measured. A failure is a request without
// an answer or with a 5xx one; every answer is counted by its status and
// every missing one by its cause. The times are of answered requests; there
// are none when nothing answered.
type LoadResult struct {
	URL               string         `json:"url"`
	Method            string         `json:"method"`
	Concurrency       int            `json:"concurrency"`
	Seconds           float64        `json:"seconds"`
	Requests          int            `json:"requests"`
	Failures          int            `json:"failures"`
	ByStatus          map[string]int `json:"by_status"`
	RequestsPerSecond float64        `json:"requests_per_second"`
	P50               *float64       `json:"p50_ms,omitempty"`
	P95               *float64       `json:"p95_ms,omitempty"`
	P99               *float64       `json:"p99_ms,omitempty"`
	Max               *float64       `json:"max_ms,omitempty"`
}

// check fills the defaults in and says what is wrong with a request.
func (r *LoadRequest) check() error {
	if err := appURL(r.URL); err != nil {
		return err
	}
	r.Method = strings.ToUpper(cmp.Or(r.Method, http.MethodGet))
	r.Concurrency = cmp.Or(r.Concurrency, defaultConcurrency)
	if r.Seconds == 0 {
		r.Seconds = defaultLoadSeconds
		if r.Requests > 0 {
			r.Seconds = maxLoadSeconds
		}
	}
	switch {
	case r.Concurrency < 1 || r.Concurrency > maxLoadConcurrency:
		return fmt.Errorf("concurrency is 1 to %d", maxLoadConcurrency)
	case r.Seconds < 1 || r.Seconds > maxLoadSeconds:
		return fmt.Errorf("seconds is 1 to %d", maxLoadSeconds)
	case r.Requests < 0 || r.Requests > maxLoadRequests:
		return fmt.Errorf("requests is 1 to %d", maxLoadRequests)
	case len(r.Body) > maxLoadBody:
		return fmt.Errorf("the body is longer than %d bytes", maxLoadBody)
	}
	_, err := http.NewRequest(r.Method, r.URL, nil)
	return err
}

// appURL accepts an http or https URL on this computer's loopback: the only
// place an app of the space can be.
func appURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("the URL has to be http://127.0.0.1:PORT/... of an app started here")
	}
	if len(loopbackAddrs(u)) == 0 {
		return errors.New("only an app started here can be reached, on 127.0.0.1 or localhost")
	}
	return nil
}

// loopbackAddrs are the addresses u's host stands for, or none when it is
// not the loopback. localhost may be served on either family; 0.0.0.0 is
// what many servers print for "every address".
func loopbackAddrs(u *url.URL) []string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	switch {
	case host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return []string{net.JoinHostPort("127.0.0.1", port), net.JoinHostPort("::1", port)}
	case host == "0.0.0.0" || host == "::":
		return []string{net.JoinHostPort("127.0.0.1", port), net.JoinHostPort("::1", port)}
	}
	if a, err := netip.ParseAddr(host); err == nil && a.Unmap().IsLoopback() {
		return []string{net.JoinHostPort(a.Unmap().String(), port)}
	}
	return nil
}

// LoadMain runs the subcommand.
func LoadMain(ctx context.Context, in io.Reader, out, stderr io.Writer) int {
	var r LoadRequest
	raw, err := io.ReadAll(io.LimitReader(in, 8*maxLoadBody))
	if err == nil {
		err = json.Unmarshal(raw, &r)
	}
	if err == nil {
		err = r.check()
	}
	if err != nil {
		fmt.Fprintln(stderr, "load:", err)
		return 2
	}
	res := r.run(ctx)
	b, _ := json.Marshal(res)
	fmt.Fprintf(out, "%s\n", b)
	return 0
}

func (r LoadRequest) run(ctx context.Context) LoadResult {
	u, _ := url.Parse(r.URL)
	addrs := loopbackAddrs(u)
	client := &http.Client{Timeout: loadAnswerWait, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{Proxy: nil, MaxIdleConnsPerHost: r.Concurrency, DisableCompression: true, TLSClientConfig: loopbackTLS(),
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dialAny(ctx, addrs, tcpDial) }}}
	var (
		mu      sync.Mutex
		times   []float64
		status  = map[string]int{}
		started atomic.Int64
		wg      sync.WaitGroup
		failed  int
	)
	begin := time.Now()
	end := begin.Add(time.Duration(r.Seconds) * time.Second)
	for range r.Concurrency {
		wg.Go(func() {
			for time.Now().Before(end) && ctx.Err() == nil {
				if n := started.Add(1); r.Requests > 0 && n > int64(r.Requests) {
					return
				}
				at := time.Now()
				code, err := r.once(ctx, client)
				took := float64(time.Since(at)) / float64(time.Millisecond)
				mu.Lock()
				if err != nil {
					status[failureCause(err)]++
				} else {
					status[strconv.Itoa(code)]++
					times = append(times, took)
				}
				if err != nil || code >= 500 {
					failed++
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(begin).Seconds()
	res := LoadResult{URL: r.URL, Method: r.Method, Concurrency: r.Concurrency, Seconds: round(elapsed), Failures: failed, ByStatus: status}
	for _, n := range status {
		res.Requests += n
	}
	res.RequestsPerSecond = round(float64(res.Requests) / elapsed)
	if len(times) > 0 {
		slices.Sort(times)
		res.P50, res.P95, res.P99, res.Max = percentile(times, 50), percentile(times, 95), percentile(times, 99), percentile(times, 100)
	}
	return res
}

func (r LoadRequest) once(ctx context.Context, client *http.Client) (int, error) {
	req, err := http.NewRequestWithContext(ctx, r.Method, r.URL, bytes.NewReader([]byte(r.Body)))
	if err != nil {
		return 0, err
	}
	for k, v := range r.Headers {
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	// The answer has arrived when its body has.
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return 0, err
	}
	return resp.StatusCode, nil
}

// failureCause names why a request got no answer.
func failureCause(err error) string {
	var t interface{ Timeout() bool }
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "connection_closed"
	case errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &t) && t.Timeout():
		return "timeout"
	}
	return "no_answer"
}

// percentile is the nearest-rank percentile p of sorted times.
func percentile(sorted []float64, p int) *float64 {
	i := int(math.Ceil(float64(p)/100*float64(len(sorted)))) - 1
	v := round(sorted[max(i, 0)])
	return &v
}

func round(v float64) float64 { return math.Round(v*100) / 100 }

func tcpDial(ctx context.Context, addr string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", addr)
}

// loopbackTLS accepts any certificate: an app started here for a test has
// one of its own making, and the connection never leaves the computer.
func loopbackTLS() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }

// dialAny connects to the first of addrs that answers.
func dialAny(ctx context.Context, addrs []string, dial func(context.Context, string) (net.Conn, error)) (net.Conn, error) {
	err := errors.New("no address")
	for _, a := range addrs {
		c, derr := dial(ctx, a)
		if derr == nil {
			return c, nil
		}
		err = derr
	}
	return nil, err
}
