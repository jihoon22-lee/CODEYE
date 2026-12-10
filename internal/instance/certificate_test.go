package instance

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// writeCertificate writes a self-signed certificate that ends at notAfter.
func writeCertificate(t *testing.T, path string, notAfter time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "codeye.example"}, DNSNames: []string{"codeye.example"},
		NotBefore: notAfter.Add(-90 * 24 * time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TC-376, TC-1125: the certificate file's end date is reported with a
// warning below 30 days, an expired state, and an unreadable state that names no content.
func TestCertificateExpiry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths")
	}
	dir := t.TempDir()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(dir, "cert.pem")
	cfg := &Config{TLSCert: path}
	if got := CertificateExpiry(&Config{}, now); got != nil {
		t.Fatalf("no certificate configured: %+v", got)
	}
	for _, c := range []struct {
		name  string
		end   time.Time
		state string
		days  int
	}{
		{"far", now.Add(60*24*time.Hour + time.Hour), CertValid, 60},
		{"exactly the warning window", now.Add(CertWarnBefore), CertValid, 30},
		{"just inside", now.Add(CertWarnBefore - time.Hour), CertExpiring, 29},
		{"twenty days", now.Add(20*24*time.Hour + time.Hour), CertExpiring, 20},
		{"tomorrow", now.Add(36 * time.Hour), CertExpiring, 1},
		{"today", now.Add(3 * time.Hour), CertExpiring, 0},
		{"an hour ago", now.Add(-time.Hour), CertExpired, -1},
		{"ten days ago", now.Add(-10 * 24 * time.Hour), CertExpired, -10},
	} {
		writeCertificate(t, path, c.end)
		got := CertificateExpiry(cfg, now)
		if got == nil || got.State != c.state || got.DaysRemaining == nil || *got.DaysRemaining != c.days || got.NotAfter == nil {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	writeCertificate(t, path, now.Add(5*24*time.Hour))
	if text := CertificateExpiry(cfg, now).Text(); !strings.Contains(text, "expires on 2026-12-06 (5 days left)") || !strings.Contains(text, "restart the service") {
		t.Errorf("text: %s", text)
	}
	// A chain: the first block is the leaf; a key block ahead of it is skipped.
	leaf, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append([]byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"), leaf...), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := CertificateExpiry(cfg, now); got.State != CertExpiring {
		t.Errorf("chain with a key block first: %+v", got)
	}
	for name, content := range map[string]string{"empty": "", "garbage": "secret-looking text\n", "bad der": "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		got := CertificateExpiry(cfg, now)
		if got.State != CertUnreadable || got.Reason == "" || got.NotAfter != nil || strings.Contains(got.Text(), "secret-looking") {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := CertificateExpiry(&Config{TLSCert: filepath.Join(dir, "none.pem")}, now); got.State != CertUnreadable || got.Reason != "file_missing" {
		t.Errorf("missing: %+v", got)
	}
}

// TC-376: a chain file is judged by the certificate that expires first, and
// the report says which one it is.
func TestCertificateChainReportsTheEarliestExpiry(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var chain []byte
	for _, c := range []struct {
		cn   string
		days int
	}{{"leaf.example", 60}, {"Intermediate CA", 5}, {"Root CA", 90}} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: c.cn}, NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(time.Duration(c.days)*24*time.Hour + time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		chain = append(chain, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	path := filepath.Join(dir, "chain.pem")
	if err := os.WriteFile(path, chain, 0o644); err != nil {
		t.Fatal(err)
	}
	got := CertificateExpiry(&Config{TLSCert: path}, now)
	if got.State != CertExpiring || got.Position != 2 || got.ChainLength != 3 || !strings.Contains(got.Subject, "Intermediate CA") || *got.DaysRemaining != 5 {
		t.Fatalf("%+v", got)
	}
	if text := got.Text(); !strings.Contains(text, "certificate 2 of 3 in the file, CN=Intermediate CA") {
		t.Fatalf("%s", text)
	}
}
