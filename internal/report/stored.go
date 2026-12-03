package report

import (
	"errors"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// ErrDigestMismatch is a stored body that does not hash to the SHA-256 stored
// beside it: the bytes changed after they were written, and nothing of them
// is used.
var ErrDigestMismatch = errors.New("digest_mismatch")

// Reasons OpenStoredReason gives for a stored revision that does not open.
const (
	StoredDigestMismatch = "digest_mismatch"
	StoredInvalid        = "invalid"
)

// OpenStored is the one way a stored revision is read: the body must hash
// to the digest stored with it before it is decoded and checked with the
// read-time validation (ValidateStored). Every reader of a stored report body
// goes through it, so a body altered under the database's immutability
// guard is refused as a whole, never partly used.
func OpenStored(body []byte, digest string) (Report, error) {
	if err := CheckStoredDigest(body, digest); err != nil {
		return Report{}, err
	}
	return Unmarshal(body)
}

// CheckStoredDigest is the digest half of OpenStored, for a reader that takes
// only a few fields of a stored body (a skip decision, the language list) and
// does not decode the whole report: ErrDigestMismatch unless the body hashes
// to the digest stored with it.
func CheckStoredDigest(body []byte, digest string) error {
	if domain.Digest(body) != digest {
		return ErrDigestMismatch
	}
	return nil
}

// OpenStoredReason is the closed reason code for an OpenStored error, for a
// log line or an operator report.
func OpenStoredReason(err error) string {
	if errors.Is(err, ErrDigestMismatch) {
		return StoredDigestMismatch
	}
	return StoredInvalid
}
