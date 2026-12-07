// Package modelid defines the one language for a model identity: the
// PROVIDER/MODEL text an operator selects, a managed call is made with and a
// call record keeps. It has no dependencies so every validator can share it.
package modelid

import (
	"regexp"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// pattern is a PROVIDER/MODEL identifier. The model part may hold
// further slashes (routers name models by vendor/model) but no "." or ".."
// segment. It may hold single spaces between other characters (a model a
// server registers under a two-word name); it has no leading or trailing
// space, no run of spaces and no other whitespace or control character. The
// provider part is lower-case letters, digits, ".", "_" and "-". The whole
// identifier is at most MaxLength characters.
var pattern = regexp.MustCompile(`^([a-z0-9][a-z0-9._-]{0,63})/([A-Za-z0-9][A-Za-z0-9._:@+/ -]{0,127})$`)

// MaxLength bounds a whole PROVIDER/MODEL identifier. A call record and the
// report schema keep the same bound.
const MaxLength = 160

// Valid reports whether id is a PROVIDER/MODEL identifier the managed profile
// accepts. A name shaped like a credential is refused here, at configuration
// time, because a call record refuses the same name and every review that
// used it would end invalid.
func Valid(id string) bool {
	if len(id) > MaxLength || credshape.Credential([]byte(id)) {
		return false
	}
	m := pattern.FindStringSubmatch(id)
	if m == nil {
		return false
	}
	if strings.HasSuffix(m[2], " ") || strings.Contains(m[2], "  ") {
		return false
	}
	for _, seg := range strings.Split(m[2], "/") {
		if seg == "" || seg == "." || seg == ".." || seg != strings.TrimSpace(seg) {
			return false
		}
	}
	return true
}
