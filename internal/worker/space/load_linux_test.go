package space

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func load(t *testing.T, r LoadRequest) (LoadResult, int, string) {
	t.Helper()
	in, _ := json.Marshal(r)
	var out, stderr bytes.Buffer
	code := LoadMain(t.Context(), bytes.NewReader(in), &out, &stderr)
	var res LoadResult
	if code == 0 {
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
	}
	return res, code, stderr.String()
}

// The load tool counts every request once, by its status or by why it got
// no answer, and measures the answered ones (TC-1679).
func TestLoadCountsAndTimesRequests(t *testing.T) {
	t.Parallel()
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch i := n.Add(1); {
		case r.URL.Path == "/moved":
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		case r.URL.Path != "/mixed":
			fmt.Fprint(w, "ok")
		case i%4 == 0:
			w.WriteHeader(http.StatusInternalServerError)
		case i%4 == 1:
			w.WriteHeader(http.StatusNotFound)
		case i%4 == 2:
			panic(http.ErrAbortHandler)
		default:
			b := new(bytes.Buffer)
			_, _ = b.ReadFrom(r.Body)
			if r.Method != "POST" || b.String() != `{"a":1}` || r.Header.Get("X-A") != "b" || r.Host != "app.example" {
				w.WriteHeader(http.StatusBadRequest)
			}
		}
	}))
	defer srv.Close()
	res, code, stderr := load(t, LoadRequest{URL: srv.URL + "/mixed", Method: "post", Body: `{"a":1}`, Headers: map[string]string{"X-A": "b", "host": "app.example"}, Requests: 40})
	if code != 0 || res.Requests != 40 || res.ByStatus["500"] != 10 || res.ByStatus["404"] != 10 || res.ByStatus["connection_closed"] != 10 || res.ByStatus["200"] != 10 || res.Failures != 20 {
		t.Errorf("%d %s %+v", code, stderr, res)
	}
	if res.P50 == nil || *res.P50 > *res.P95 || *res.P95 > *res.P99 || *res.P99 > *res.Max || res.RequestsPerSecond <= 0 {
		t.Errorf("times %+v", res)
	}
	// A redirect is an answer of the app; it is not followed.
	if res, _, _ := load(t, LoadRequest{URL: srv.URL + "/moved", Requests: 3, Concurrency: 3}); res.ByStatus["302"] != 3 || res.Failures != 0 {
		t.Errorf("%+v", res)
	}
	begin := time.Now()
	if res, _, _ := load(t, LoadRequest{URL: srv.URL, Concurrency: 4, Seconds: 1}); res.Requests < 10 || time.Since(begin) < 900*time.Millisecond || time.Since(begin) > 5*time.Second {
		t.Errorf("for one second: %+v", res)
	}
	srv.Close()
	res, code, _ = load(t, LoadRequest{URL: srv.URL, Requests: 5})
	if code != 0 || res.ByStatus["connection_refused"] != 5 || res.Failures != 5 || res.P50 != nil {
		t.Errorf("nothing there: %d %+v", code, res)
	}
}

func TestLoadReachesOnlyThisComputer(t *testing.T) {
	for _, r := range []LoadRequest{{URL: "https://example.com/"}, {URL: "http://127.0.0.1.example.com/"}, {URL: "http://192.168.0.1/"}, {URL: "ftp://127.0.0.1/"}, {URL: ""}, {URL: "http://[::ffff:10.0.0.1]/"},
		{URL: "http://127.0.0.1:1/", Concurrency: 65}, {URL: "http://127.0.0.1:1/", Seconds: 61}, {URL: "http://127.0.0.1:1/", Requests: -1}, {URL: "http://127.0.0.1:1/", Method: "GE T"}} {
		if _, code, stderr := load(t, r); code != 2 || stderr == "" {
			t.Errorf("%+v: %d %q", r, code, stderr)
		}
	}
	for _, u := range []string{"http://localhost:3000/a?b=c", "http://127.0.0.1/", "https://[::1]:8443/", "http://app.localhost:80/", "http://0.0.0.0:8000", "http://[::ffff:127.0.0.1]:80/"} {
		if err := appURL(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
}

func TestPercentileIsTheNearestRank(t *testing.T) {
	v := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	for p, want := range map[int]float64{50: 5, 95: 10, 99: 10, 100: 10, 1: 1} {
		if got := percentile(v, p); *got != want {
			t.Errorf("p%d %v, want %v", p, *got, want)
		}
	}
}

// Java reads the operator's CA from the store the space makes of it.
func TestTrustStoreIsWhatJavaReads(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	store := trustStore(append([]byte("# a comment\n"), append(cert, cert...)...), time.Now())
	if trustStore([]byte("no certificate"), time.Now()) != nil {
		t.Error("a store without a certificate")
	}
	keytool, err := exec.LookPath("keytool")
	if err != nil {
		t.Skip("no keytool to read the store with")
	}
	p := filepath.Join(t.TempDir(), "ca.jks")
	if err := os.WriteFile(p, store, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(keytool, "-list", "-keystore", p, "-storepass", trustStorePassword)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "JAVA_TOOL_OPTIONS=-Duser.language=en")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "2 entries") || !strings.Contains(string(out), "trustedCertEntry") {
		t.Errorf("%v\n%s", err, out)
	}
}
