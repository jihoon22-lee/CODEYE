package github

import "unicode"

// CredentialSchema is the schema_version of a credential file.
const CredentialSchema = "0.1"

// Sources of a stored credential. SourcePlatform is a token the service start
// read from github.token_env or github.token_file; SourceAdministrator is a
// token an administrator saved in the web. An older binary ignores the field
// and treats both alike: its next start drops an administrator-saved entry
// when the configuration supplies no token for the host.
const (
	SourcePlatform      = "platform"
	SourceAdministrator = "administrator"
)

// Credential is the installation token and account for one Git host.
type Credential struct {
	SchemaVersion string `json:"schema_version"`
	Host          string `json:"host"`
	Token         string `json:"token"`
	// Source is SourcePlatform or SourceAdministrator (SourcePlatform when
	// the file predates the field).
	Source string `json:"source"`
	// Login is the token's account; "" when GitHub could not be asked.
	Login string `json:"login,omitempty"`
	// Unchecked marks a credential an earlier start stored that the latest
	// start kept because it was given no token: it was not checked again.
	Unchecked bool `json:"unchecked,omitempty"`
}

// ValidToken reports a single-line printable token of a sane length.
func ValidToken(t string) bool {
	if len(t) < 8 || len(t) > 512 {
		return false
	}
	for _, r := range t {
		if r > unicode.MaxASCII || !unicode.IsPrint(r) || r == ' ' {
			return false
		}
	}
	return true
}
