package instance

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"time"
)

// Certificate states shown by `codeye status` and `codeye doctor`.
const (
	// CertValid: more than CertWarnBefore remains.
	CertValid = "valid"
	// CertExpiring: fewer than CertWarnBefore remain.
	CertExpiring = "expiring"
	// CertExpired: the certificate's end date has passed.
	CertExpired = "expired"
	// CertUnreadable: the file is missing or holds no certificate.
	CertUnreadable = "unreadable"
)

// CertWarnBefore is how long before its end date a certificate is reported
// as expiring.
const CertWarnBefore = 14 * 24 * time.Hour

// CertificateStatus is the end date of the certificate the service serves
// with (tls_cert). The running service loads the file when it starts, so a
// renewed file only takes effect after a restart.
type CertificateStatus struct {
	Path  string `json:"path"`
	State string `json:"state"`
	// NotAfter and DaysRemaining are set unless the state is unreadable;
	// DaysRemaining is negative once expired.
	NotAfter      *time.Time `json:"not_after,omitempty"`
	DaysRemaining *int       `json:"days_remaining,omitempty"`
	// Reason is set for the unreadable state.
	Reason string `json:"reason,omitempty"`
}

// maxCertificateFile bounds the PEM file read.
const maxCertificateFile = 1 << 20

// CertificateExpiry reads the first certificate (the leaf) of cfg.TLSCert and
// reports its end date at now; nil when the service is not configured with a
// certificate file.
func CertificateExpiry(cfg *Config, now time.Time) *CertificateStatus {
	if cfg.TLSCert == "" {
		return nil
	}
	st := &CertificateStatus{Path: cfg.TLSCert}
	cert, reason := firstCertificate(cfg.TLSCert)
	if cert == nil {
		st.State, st.Reason = CertUnreadable, reason
		return st
	}
	end := cert.NotAfter.UTC()
	left := end.Sub(now)
	days := int(left / (24 * time.Hour))
	if left < 0 {
		// Round toward the past so "expired 0 days ago" is never printed
		// as -0 and one day late counts as -1.
		days = -int((-left + 24*time.Hour - 1) / (24 * time.Hour))
	}
	st.NotAfter, st.DaysRemaining = &end, &days
	switch {
	case left < 0:
		st.State = CertExpired
	case left < CertWarnBefore:
		st.State = CertExpiring
	default:
		st.State = CertValid
	}
	return st
}

// firstCertificate parses the first CERTIFICATE block of a PEM file. The
// reason, never the file's content, names why there is none.
func firstCertificate(path string) (*x509.Certificate, string) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "file_missing"
		}
		return nil, "file_unreadable"
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCertificateFile+1))
	if err != nil || len(raw) > maxCertificateFile {
		return nil, "file_unreadable"
	}
	for {
		var block *pem.Block
		block, raw = pem.Decode(raw)
		if block == nil {
			return nil, "no_certificate"
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, "certificate_invalid"
		}
		return cert, ""
	}
}

// Text is the one-line description of s for status and doctor output.
func (s CertificateStatus) Text() string {
	switch s.State {
	case CertUnreadable:
		return fmt.Sprintf("certificate %s cannot be read (%s)", s.Path, s.Reason)
	case CertExpired:
		return fmt.Sprintf("certificate %s EXPIRED on %s (%d days ago): renew it and restart the service", s.Path, s.NotAfter.Format("2006-01-02"), -*s.DaysRemaining)
	case CertExpiring:
		return fmt.Sprintf("certificate %s expires on %s (%d days left): renew it before then and restart the service", s.Path, s.NotAfter.Format("2006-01-02"), *s.DaysRemaining)
	}
	return fmt.Sprintf("certificate %s expires on %s (%d days left)", s.Path, s.NotAfter.Format("2006-01-02"), *s.DaysRemaining)
}
