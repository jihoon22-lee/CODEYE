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

// Content policy codes: what today's build-time content policy would refuse
// in a stored revision (closed list, docs/OPERATIONS.md#저장-보고서-확인).
const (
	// PolicySecretInText: model prose or a documentation gap's quoted
	// default matches today's secret patterns. (A requirement constraint is
	// screened only for the code-free projection, which a stored body is not.)
	PolicySecretInText = "secret_in_text"
	// PolicyCredentialInToolNote: a tool note fails the credential screen.
	PolicyCredentialInToolNote = "credential_in_tool_note"
	// PolicyCredentialInExcerpt: a shown source excerpt fails the excerpt
	// credential screen.
	PolicyCredentialInExcerpt = "credential_in_excerpt"
	// PolicyCredentialPath: a shown excerpt's path is a conventional
	// credential file or carries a credential pattern.
	PolicyCredentialPath = "credential_path"
)

// PolicyCodes are the content policy codes in a fixed order.
var PolicyCodes = []string{PolicySecretInText, PolicyCredentialInToolNote, PolicyCredentialInExcerpt, PolicyCredentialPath}

// ContentPolicy runs today's build-time content policy (secret patterns, the
// credential screen of tool notes and excerpts, credential file names) over
// a stored revision that opens, and returns the codes of what it would refuse
// now, in PolicyCodes order. It never fails the revision: reading stays
// structural (docs/DECISIONS.md A107), and no derived value is recomputed.
// The codes only; never the matched text, path or excerpt.
func ContentPolicy(r Report) []string { return contentPolicy(r, currentRules()) }

func contentPolicy(r Report, x *rules) []string {
	found := map[string]bool{}
	x.audit = func(code string) { found[code] = true }
	if validateReport(r, x) != nil {
		return nil
	}
	var out []string
	for _, code := range PolicyCodes {
		if found[code] {
			out = append(out, code)
		}
	}
	return out
}
