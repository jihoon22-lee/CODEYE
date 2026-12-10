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
const CertWarnBefore = 30 * 24 * time.Hour

// CertificateStatus is the end date of the certificate in the file the service
// serves with (tls_cert); for a chain file, the one that expires first. The
// running service loads the file when it starts, so a renewed file takes
// effect only after a restart.
type CertificateStatus struct {
	Path  string `json:"path"`
	State string `json:"state"`
	// NotAfter and DaysRemaining are set unless the state is unreadable;
	// DaysRemaining is negative once expired.
	NotAfter      *time.Time `json:"not_after,omitempty"`
	DaysRemaining *int       `json:"days_remaining,omitempty"`
	// Subject names the certificate the date is of, Position and ChainLength
	// where it stands in the file (1 is the leaf). Set unless unreadable.
	Subject     string `json:"subject,omitempty"`
	Position    int    `json:"position,omitempty"`
	ChainLength int    `json:"chain_length,omitempty"`
	// Reason is set for the unreadable state.
	Reason string `json:"reason,omitempty"`
}

// maxCertificateFile bounds the PEM file read.
const maxCertificateFile = 1 << 20

// CertificateExpiry reads the first certificate (the leaf) of cfg.TLSCert and
// reports its end date at now; nil when the service is not configured with a
// certificate file.
func CertificateExpiry(cfg *Config, now time.Time) *CertificateStatus {
	return CertificateFileExpiry(cfg.TLSCert, now)
}

// CertificateFileExpiry is CertificateExpiry of the certificate file at path
// (nil for "").
func CertificateFileExpiry(path string, now time.Time) *CertificateStatus {
	if path == "" {
		return nil
	}
	st := &CertificateStatus{Path: path}
	cert, position, total, reason := earliestCertificate(path)
	if cert == nil {
		st.State, st.Reason = CertUnreadable, reason
		return st
	}
	st.Subject, st.Position, st.ChainLength = cert.Subject.String(), position, total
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

// earliestCertificate parses the CERTIFICATE blocks of a PEM file and returns
// the one whose end date is first, with its 1-based position and the number of
// certificates. The reason, never the file's content, names why there is none.
func earliestCertificate(path string) (best *x509.Certificate, position, total int, reason string) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, 0, "file_missing"
		}
		return nil, 0, 0, "file_unreadable"
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCertificateFile+1))
	if err != nil || len(raw) > maxCertificateFile {
		return nil, 0, 0, "file_unreadable"
	}
	invalid := false
	for {
		var block *pem.Block
		block, raw = pem.Decode(raw)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			invalid = true
			continue
		}
		total++
		if best == nil || cert.NotAfter.Before(best.NotAfter) {
			best, position = cert, total
		}
	}
	switch {
	case invalid:
		return nil, 0, 0, "certificate_invalid"
	case best == nil:
		return nil, 0, 0, "no_certificate"
	}
	return best, position, total, ""
}

// Text is the one-line description of s for status and doctor output.
func (s CertificateStatus) Text() string {
	switch s.State {
	case CertUnreadable:
		return fmt.Sprintf("certificate %s cannot be read (%s)", s.Path, s.Reason)
	case CertExpired:
		return fmt.Sprintf("certificate %s EXPIRED on %s (%d days ago)%s: renew it and restart the service", s.Path, s.NotAfter.Format("2006-01-02"), -*s.DaysRemaining, s.which())
	case CertExpiring:
		return fmt.Sprintf("certificate %s expires on %s (%d days left)%s: renew it before then and restart the service", s.Path, s.NotAfter.Format("2006-01-02"), *s.DaysRemaining, s.which())
	}
	return fmt.Sprintf("certificate %s expires on %s (%d days left)%s", s.Path, s.NotAfter.Format("2006-01-02"), *s.DaysRemaining, s.which())
}

// which names the certificate of a chain file the date is of ("" for a file
// with one certificate).
func (s CertificateStatus) which() string {
	if s.ChainLength < 2 {
		return ""
	}
	return fmt.Sprintf(" [certificate %d of %d in the file, %s]", s.Position, s.ChainLength, s.Subject)
}
