package httpapi

import (
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
)

// serveStatic serves the built web app from WebDir through os.Root, so paths
// and symlinks cannot escape the directory. Directory listings are never
// produced. Extension-less paths fall back to index.html (client routing);
// missing files with an extension are 404.
func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.web == nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("CODEYE web assets are not built. The API is available under /api/v1.\n"))
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	name := strings.TrimPrefix(clean, "/")
	if name == "" || strings.HasSuffix(r.URL.Path, "/") {
		name = "index.html"
	}
	if s.serveFile(w, r, name) {
		return
	}
	if path.Ext(name) != "" {
		http.NotFound(w, r)
		return
	}
	if !s.serveFile(w, r, "index.html") {
		http.NotFound(w, r)
	}
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	f, st, ok := s.openRegular(name)
	if !ok {
		return false
	}
	defer f.Close()
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if z, zst, ok := s.openRegular(name + ".gz"); ok {
		defer z.Close()
		// The build writes the gzip copy after the file; an older copy is from an earlier build.
		if !zst.ModTime().Before(st.ModTime()) {
			w.Header().Add("Vary", "Accept-Encoding")
			// A range always addresses the file itself, so a range request gets the identity body.
			if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Get("Accept-Encoding")) {
				h := w.Header()
				ctype := mime.TypeByExtension(path.Ext(name))
				if ctype == "" {
					ctype = "application/octet-stream"
				}
				h.Set("Content-Type", ctype)
				h.Set("Content-Encoding", "gzip")
				// The identity body has no ETag; this one is the gzip copy's own.
				h.Set("ETag", fmt.Sprintf(`"gzip-%x-%x"`, zst.Size(), zst.ModTime().UnixNano()))
				http.ServeContent(w, r, name, st.ModTime(), z)
				return true
			}
		}
	}
	http.ServeContent(w, r, name, st.ModTime(), f)
	return true
}

// openRegular opens name in the web root when it is a regular file.
func (s *Server) openRegular(name string) (*os.File, fs.FileInfo, bool) {
	f, err := s.web.Open(name)
	if err != nil {
		return nil, nil, false
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, nil, false
	}
	return f, st, true
}

// acceptsGzip reads an Accept-Encoding header (RFC 9110 section 12.5.3): gzip
// (or x-gzip) with a non-zero weight, or a non-zero "*" when gzip is not named.
func acceptsGzip(header string) bool {
	named, star := -1.0, -1.0
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(part, ";")
		coding := strings.ToLower(strings.TrimSpace(fields[0]))
		q := 1.0
		for _, p := range fields[1:] {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = n
				} else {
					q = 0
				}
			}
		}
		switch coding {
		case "gzip", "x-gzip":
			named = max(named, q)
		case "*":
			star = max(star, q)
		}
	}
	if named >= 0 {
		return named > 0
	}
	return star > 0
}
