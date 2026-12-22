// Package credshape recognises text shaped like a credential. It has no
// dependencies so the call record, the model-name language and every
// configuration check can share one definition.
package credshape

import (
	"bytes"
	"regexp"
)

var sensitive = regexp.MustCompile(`(?i)(-----BEGIN [A-Z ]*PRIVATE KEY-----|\bsk-[A-Za-z0-9_-]{12,}|\bgh[pousr]_[A-Za-z0-9_]{16,}|authorization\s*[:=]\s*["']?(bearer|basic)\s+[^\s"']{8,}|(?:api[_-]?key|password|client_secret)\s*[:=]\s*["'][A-Za-z0-9+/_.=-]{12,}["'])`)

// Masked stands where Mask removed a value.
const Masked = "[REDACTED]"

// The value of each shape Credential knows, as Mask replaces it: what names
// the value stays, so the text still says what was there, and the masked
// text is no credential to Credential any more. A private key goes up to its END line or the end of the text.
// value is the pattern's group that holds the value alone, 0 for all of it.
var values = []struct {
	pattern *regexp.Regexp
	with    string
	value   int
}{
	{regexp.MustCompile(`(?is)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\z)`), Masked, 0},
	{regexp.MustCompile(`(?i)\bsk-[A-Za-z0-9_-]{12,}`), Masked, 0},
	{regexp.MustCompile(`(?i)\bgh[pousr]_[A-Za-z0-9_]{16,}`), Masked, 0},
	{regexp.MustCompile(`(?i)(authorization\s*[:=]\s*["']?)(?:bearer|basic)\s+([^\s"']{8,})`), "${1}" + Masked, 2},
	{regexp.MustCompile(`(?i)((?:api[_-]?key|password|client_secret)\s*[:=]\s*["'])([A-Za-z0-9+/_.=-]{12,})(["'])`), "${1}" + Masked + "${3}", 2},
}

// Found is one credential-like value of a text: the bytes from Start to End
// hold it and what names it.
type Found struct {
	Start, End int
	Value      string
}

// Find lists the credential-like values of b, those Mask replaces.
func Find(b []byte) []Found {
	if !Credential(b) {
		return nil
	}
	var out []Found
	for _, v := range values {
		for _, m := range v.pattern.FindAllSubmatchIndex(b, -1) {
			out = append(out, Found{Start: m[0], End: m[1], Value: string(b[m[2*v.value]:m[2*v.value+1]])})
		}
	}
	return out
}

// Mask replaces every credential-like value in b and leaves b as it is when
// there is none.
func Mask(b []byte) []byte {
	if !Credential(b) {
		return b
	}
	for _, v := range values {
		b = v.pattern.ReplaceAll(b, []byte(v.with))
	}
	return b
}

// Credential reports credential-like content that must not reach a model,
// record or report.
func Credential(b []byte) bool {
	if len(b) < len("sk-")+12 {
		return false
	}
	// The scanner handles ASCII case pairs. Go's regexp case folding also
	// admits long s and Kelvin sign for ASCII s and k, respectively.
	if bytes.Contains(b, []byte("ſ")) || bytes.Contains(b, []byte("K")) {
		return sensitive.Match(b)
	}
	for i, c := range b {
		switch c {
		case '-':
			if i+5 <= len(b) && string(b[i:i+5]) == "-----" ||
				i >= 2 && b[i-2]|0x20 == 's' && b[i-1]|0x20 == 'k' {
				return sensitive.Match(b)
			}
		case '_':
			if i >= 3 && b[i-3]|0x20 == 'g' && b[i-2]|0x20 == 'h' {
				return sensitive.Match(b)
			}
		case ':', '=':
			if credentialName(b[:i]) {
				return sensitive.Match(b)
			}
		}
	}
	return false
}

// The original regexp still decides whether a candidate is a credential.
// Each recognized assignment form ends in one of these ASCII suffixes.
func credentialName(name []byte) bool {
	name = bytes.TrimRight(name, " \t\n\f\r")
	if len(name) == 0 {
		return false
	}
	switch name[len(name)-1] | 0x20 {
	case 'n':
		return credentialNameSuffix(name, "authorization")
	case 'd':
		return credentialNameSuffix(name, "password")
	case 't':
		return credentialNameSuffix(name, "client_secret")
	case 'y':
		return credentialNameSuffix(name, "apikey") || credentialNameSuffix(name, "api_key") || credentialNameSuffix(name, "api-key")
	}
	return false
}

func credentialNameSuffix(name []byte, suffix string) bool {
	return len(name) >= len(suffix) && bytes.EqualFold(name[len(name)-len(suffix):], []byte(suffix))
}
