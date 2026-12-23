package space

import (
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// tlsRegistry is a package registry on this computer's loopback with a
// certificate of its own CA file. Its answers name the path; /hold sends
// heldBytes first and then keeps the connection open.
type tlsRegistry struct{ url, ca string }

const heldBytes = 200_000

func newTLSRegistry(t *testing.T) tlsRegistry {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/hold" {
			_, _ = w.Write(make([]byte, heldBytes))
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
			return
		}
		fmt.Fprintf(w, "package %s", r.URL.Path)
	}))
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return tlsRegistry{srv.URL, ca}
}
