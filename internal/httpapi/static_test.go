package httpapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// staticServer serves a web directory holding app.js with its gzip copy,
// plain.js without one, an index.html with a gzip copy, and old.js whose
// gzip copy is older than the file.
func staticServer(t *testing.T) (*Server, []byte) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	app := bytes.Repeat([]byte("console.log('CODEYE');\n"), 200)
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("assets/app.js", app)
	write("assets/app.js.gz", gzipped(t, app))
	write("assets/plain.js", app)
	index := []byte("<!doctype html><title>CODEYE</title>" + strings.Repeat("<p>x</p>", 100))
	write("index.html", index)
	write("index.html.gz", gzipped(t, index))
	write("assets/old.js", app)
	write("assets/old.js.gz", gzipped(t, []byte("stale")))
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "assets", "old.js.gz"), past, past); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return &Server{web: root}, app
}

func gzipped(t *testing.T, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := z.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func gunzipped(t *testing.T, data []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func getStatic(s *Server, method, path string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.serveStatic(w, r)
	return w
}

func TestStaticServesGzipCopyOnlyToClientsThatAcceptIt(t *testing.T) {
	s, app := staticServer(t)

	plain := getStatic(s, "GET", "/assets/app.js", nil)
	if plain.Code != 200 || !bytes.Equal(plain.Body.Bytes(), app) || plain.Header().Get("Content-Encoding") != "" {
		t.Fatalf("without Accept-Encoding: %d %q %v", plain.Code, plain.Header().Get("Content-Encoding"), plain.Header())
	}
	if plain.Header().Get("Vary") != "Accept-Encoding" || !strings.Contains(plain.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("identity headers %v", plain.Header())
	}

	for _, accept := range []string{"gzip", "gzip, deflate, br", "identity;q=0, gzip", "*", "br;q=1, gzip;q=0.5", "GZIP"} {
		z := getStatic(s, "GET", "/assets/app.js", map[string]string{"Accept-Encoding": accept})
		if z.Code != 200 || z.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("%q: %d %v", accept, z.Code, z.Header())
		}
		if !bytes.Equal(gunzipped(t, z.Body.Bytes()), app) {
			t.Fatalf("%q: the gzip body is not the file", accept)
		}
		if !strings.Contains(z.Header().Get("Content-Type"), "javascript") || z.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatalf("%q: headers %v", accept, z.Header())
		}
		if z.Header().Get("Cache-Control") != plain.Header().Get("Cache-Control") {
			t.Fatalf("%q: cache %q vs %q", accept, z.Header().Get("Cache-Control"), plain.Header().Get("Cache-Control"))
		}
		etag := z.Header().Get("ETag")
		if etag == "" || etag == plain.Header().Get("ETag") {
			t.Fatalf("%q: the gzip copy must have its own ETag: %q (identity %q)", accept, etag, plain.Header().Get("ETag"))
		}
	}

	for _, accept := range []string{"gzip;q=0", "br", "identity", "deflate", "*;q=0", "gzip;q=0, *"} {
		r := getStatic(s, "GET", "/assets/app.js", map[string]string{"Accept-Encoding": accept})
		if r.Header().Get("Content-Encoding") != "" || !bytes.Equal(r.Body.Bytes(), app) {
			t.Fatalf("%q must get the file itself: %v", accept, r.Header())
		}
	}
}

func TestStaticGzipCopyKeepsRangeConditionalAndHeadWorking(t *testing.T) {
	s, app := staticServer(t)

	// A range is a range of the file itself: the identity body, unchanged.
	part := getStatic(s, "GET", "/assets/app.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-7"})
	if part.Code != 206 || part.Header().Get("Content-Encoding") != "" || !bytes.Equal(part.Body.Bytes(), app[:8]) {
		t.Fatalf("range: %d %v %q", part.Code, part.Header(), part.Body.Bytes())
	}
	whole := getStatic(s, "GET", "/assets/app.js", map[string]string{"Range": "bytes=8-15"})
	if whole.Code != 206 || !bytes.Equal(whole.Body.Bytes(), app[8:16]) {
		t.Fatalf("identity range: %d %q", whole.Code, whole.Body.Bytes())
	}

	z := getStatic(s, "GET", "/assets/app.js", map[string]string{"Accept-Encoding": "gzip"})
	again := getStatic(s, "GET", "/assets/app.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": z.Header().Get("ETag")})
	if again.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match on the gzip copy = %d", again.Code)
	}
	// The gzip copy's ETag never validates the identity body.
	other := getStatic(s, "GET", "/assets/app.js", map[string]string{"If-None-Match": z.Header().Get("ETag")})
	if other.Code != 200 || !bytes.Equal(other.Body.Bytes(), app) {
		t.Fatalf("identity with the gzip ETag = %d", other.Code)
	}

	head := getStatic(s, "HEAD", "/assets/app.js", map[string]string{"Accept-Encoding": "gzip"})
	if head.Code != 200 || head.Header().Get("Content-Encoding") != "gzip" || head.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %v %d", head.Code, head.Header(), head.Body.Len())
	}
}

func TestStaticWithoutUsableGzipCopyServesTheFile(t *testing.T) {
	s, app := staticServer(t)

	none := getStatic(s, "GET", "/assets/plain.js", map[string]string{"Accept-Encoding": "gzip"})
	if none.Code != 200 || none.Header().Get("Content-Encoding") != "" || none.Header().Get("Vary") != "" || !bytes.Equal(none.Body.Bytes(), app) {
		t.Fatalf("missing copy: %d %v", none.Code, none.Header())
	}
	// A copy older than its file is from an earlier build: never served.
	old := getStatic(s, "GET", "/assets/old.js", map[string]string{"Accept-Encoding": "gzip"})
	if old.Code != 200 || old.Header().Get("Content-Encoding") != "" || !bytes.Equal(old.Body.Bytes(), app) {
		t.Fatalf("stale copy: %d %v", old.Code, old.Header())
	}

	index := getStatic(s, "GET", "/", map[string]string{"Accept-Encoding": "gzip"})
	if index.Code != 200 || index.Header().Get("Content-Encoding") != "gzip" || !strings.HasPrefix(index.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("index: %d %v", index.Code, index.Header())
	}
	if index.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(string(gunzipped(t, index.Body.Bytes())), "CODEYE") {
		t.Fatalf("index body or cache: %v", index.Header())
	}
	fallback := getStatic(s, "GET", "/projects/1", map[string]string{"Accept-Encoding": "gzip"})
	if fallback.Code != 200 || fallback.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("client route: %d %v", fallback.Code, fallback.Header())
	}
}
