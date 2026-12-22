package checklist

import (
	"regexp"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// A recipe is kept with its project and shown to its members, so it names a
// setting and never holds its value. What follows a name that says secret is
// taken for a value unless it is a reference ($NAME), a <placeholder>, empty
// or already masked.
var (
	secretName = `[\w.-]*(?:password|passwd|passphrase|secret|token|credentials?|_pwd|(?:secret|api|access|private|encryption|signing|auth|session|master|client|license|jwt)[_-]?key)`
	// assigned is NAME=value, wherever it stands: before a command, as
	// --name=value, in the query of an address.
	assigned = regexp.MustCompile(`(?i)(\b` + secretName + `=)("[^"]*"|'[^']*'|[^\s"'&;|]+)`)
	// option is --name value.
	option = regexp.MustCompile(`(?i)(--` + secretName + `\s+)("[^"]*"|'[^']*'|[^\s"'&;|-][^\s"'&;|]*)`)
	// login is the password of an address: scheme://user:password@host.
	login = regexp.MustCompile(`(://[^\s:/@"']*:)([^\s/@"']+)(@)`)
)

// maskCommand hides the secret values of a command. Masking twice changes
// nothing more.
func maskCommand(s string) string {
	s = string(credshape.Mask([]byte(s)))
	for _, p := range []*regexp.Regexp{assigned, option, login} {
		s = p.ReplaceAllStringFunc(s, func(m string) string {
			part := p.FindStringSubmatch(m)
			value, quote := part[2], ""
			if len(value) > 1 && (value[0] == '"' || value[0] == '\'') {
				quote = value[:1]
				value = value[1 : len(value)-1]
			}
			if reference(value) {
				return m
			}
			return part[1] + quote + credshape.Masked + quote + strings.Join(part[3:], "")
		})
	}
	return s
}

func reference(v string) bool {
	return v == "" || strings.HasPrefix(v, "$") || strings.HasPrefix(v, "<") || v == credshape.Masked
}

// setting is the name of a setting without the value a model wrote behind
// it.
func setting(s string) string {
	if i := strings.IndexAny(s, "=:"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// clean is a text as it is stored: no NUL, which the database refuses, and
// no space around it.
func clean(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\x00", "")) }

// maskText is a text an analysis wrote as it is stored.
func maskText(s string) string { return string(credshape.Mask([]byte(clean(s)))) }
