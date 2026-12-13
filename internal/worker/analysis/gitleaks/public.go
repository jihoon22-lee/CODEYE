package gitleaks

import (
	"crypto/ecdh"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Public-by-design values (decision A158). gitleaks' generic-api-key rule
// reports any long assigned token, and three kinds of value it reports are
// public by their design, not secrets: the "key" of a browser extension
// manifest (a DER public key, or a value framed as an RSA
// SubjectPublicKeyInfo), an uncompressed P-256 point (a Web Push VAPID
// public key or a subscription's p256dh key, recognised by its shape alone),
// and a sequential alphabet string (a base64 or hex alphabet, a Trim set).
//
// Only the exact value gitleaks matched is classified: the last value token
// inside the reported column span of a single-line generic-api-key
// detection. A span that cuts a token, a detection without columns or over
// several lines, and every other rule are left as reported. The value is
// read in this process from the snapshot file and never recorded.
//
// The classification decides what the report shows, never what reaches a
// model: the gitleaks configuration is unchanged (the head scan, its read
// check, the merge-base scan of a pull request and the scan of withheld
// files read the same rules). A detection is dropped only after every scan
// finished, the task did not fail and the read check (A117) proved the file
// was read; a file whose every detection is such a value is left out of
// processed_paths (UnitPublicValue) and listed in the envelope's
// withheld_from_model, which the model-input screening and the report's
// excerpts withhold whatever the task's other results say.

// UnitPublicValue counts the files whose every detection is a public value:
// read and flagged, not claimed processed, not reported.
const UnitPublicValue = "flagged_public_value"

// LimPublicValuesNotReported: a detection was classified as a public value
// and not reported (UnitPublicValue counts its files).
const LimPublicValuesNotReported = "public_values_not_reported"

// publicRule is the only rule whose detections are classified.
const publicRule = "generic-api-key"

// maxPublicFile bounds the file a classification reads.
const maxPublicFile = 1 << 20

var (
	manifestKeyLine = regexp.MustCompile(`^"key"\s*:\s*"([A-Za-z0-9+/=]+)"\s*,?$`)
)

// publicValues classifies detections against the snapshot text. A file it
// cannot read whole, or whose bytes do not match the manifest, classifies
// nothing.
type publicValues struct {
	snapshot string
	files    map[string]source.Entry
	lines    map[string][]string
}

func newPublicValues(snapshot string, files []source.Entry) *publicValues {
	p := &publicValues{snapshot: snapshot, files: map[string]source.Entry{}, lines: map[string][]string{}}
	for _, f := range files {
		p.files[f.Path] = f
	}
	return p
}

// text is the lines of a selected file, nil when it cannot be read whole.
func (p *publicValues) text(file string) []string {
	if l, ok := p.lines[file]; ok {
		return l
	}
	var lines []string
	if e, ok := p.files[file]; ok && e.Size != nil && *e.Size <= maxPublicFile {
		if b, err := govet.ReadSnapshotFile(p.snapshot, file); err == nil && obsdoc.SHA256Hex(b) == e.SHA256 {
			lines = strings.Split(string(b), "\n")
		}
	}
	p.lines[file] = lines
	return lines
}

// Public reports a detection of rule on line start, columns col..endCol
// as gitleaks reported them, whose matched value is public by design. The
// value is the last token of the matched span (generic-api-key captures the
// value after the key name and the assignment); it is read in this process
// only. A detection without columns, over more than one line, or whose span
// does not hold one whole token is not classified.
func (p *publicValues) Public(file, rule string, start, end, col, endCol int) bool {
	if p == nil || rule != publicRule || start != end || start < 1 || col < 1 || endCol < col {
		return false
	}
	lines := p.text(file)
	if start > len(lines) {
		return false
	}
	raw := strings.TrimSuffix(lines[start-1], "\r")
	value, ok := matchedValue(raw, col, endCol)
	if !ok {
		return false
	}
	return manifestKey(file, lines, raw, value) || pushPublicKey(value) || sequential(value)
}

// matchedValue is the value of a match at 1-based byte columns col..endCol
// of line. gitleaks 8.30.1 reports columns one too high on every line after
// a file's first (LimColumnsNotRecorded), so the span starts one byte
// earlier; one byte more at either end is a delimiter of the match, never a
// part of the value. The value is the span's last token of ten or more
// value bytes, and it must end inside the span and not be cut at its start.
func matchedValue(line string, col, endCol int) (string, bool) {
	lo, hi := max(col-2, 0), endCol
	if hi > len(line)+1 || lo >= len(line) {
		return "", false
	}
	hi = min(hi, len(line))
	spans := valueToken.FindAllStringIndex(line[lo:hi], -1)
	if len(spans) == 0 {
		return "", false
	}
	a, b := lo+spans[len(spans)-1][0], lo+spans[len(spans)-1][1]
	if (a > 0 && valueByte(line[a-1])) || (b < len(line) && valueByte(line[b])) {
		// The span cuts a longer token: not the value gitleaks matched.
		return "", false
	}
	return line[a:b], true
}

var valueToken = regexp.MustCompile(`[A-Za-z0-9+/=_.-]{10,}`)

func valueByte(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("+/=_.-", c) >= 0
}

// manifestKey: the top-level "key" of a browser extension manifest (a file
// manifest.json with a numeric manifest_version), on its own line, whose
// value is a DER public key.
func manifestKey(file string, lines []string, line, value string) bool {
	m := manifestKeyLine.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil || m[1] != value || path.Base(file) != "manifest.json" {
		return false
	}
	var doc struct {
		ManifestVersion *json.Number `json:"manifest_version"`
		Key             *string      `json:"key"`
	}
	d := json.NewDecoder(strings.NewReader(strings.Join(lines, "\n")))
	d.UseNumber()
	if d.Decode(&doc) != nil || doc.ManifestVersion == nil || doc.Key == nil || *doc.Key != value {
		return false
	}
	der, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return false
	}
	if _, err = x509.ParsePKIXPublicKey(der); err == nil {
		return true
	}
	return spkiShaped(der)
}

// rsaSPKI is the start of an RSA SubjectPublicKeyInfo after its outer
// header: the rsaEncryption algorithm identifier with NULL parameters and
// the BIT STRING tag.
var rsaSPKI = []byte{0x30, 0x0d, 0x06, 0x09, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x01, 0x01, 0x05, 0x00, 0x03, 0x82}

// spkiShaped: DER whose outer SEQUENCE length is the whole value and which
// starts as an RSA public key (SubjectPublicKeyInfo) does. A manifest key
// is a public key by the extension format; one whose key material does not
// parse is a public key all the same, never a private one (a PKCS#1 or
// PKCS#8 private key starts with a version INTEGER).
func spkiShaped(der []byte) bool {
	if len(der) < 4+len(rsaSPKI) || der[0] != 0x30 || der[1] != 0x82 {
		return false
	}
	n := int(der[2])<<8 | int(der[3])
	return n == len(der)-4 && string(der[4:4+len(rsaSPKI)]) == string(rsaSPKI)
}

// pushPublicKey: a value that is an uncompressed point on P-256 in
// base64url (65 bytes, 0x04, on the curve): a Web Push VAPID public key or a
// subscription's p256dh key. A private key is a 32-byte scalar and random
// bytes lie on the curve with negligible probability, so the shape alone
// tells a public key; the name on the line is not needed.
func pushPublicKey(value string) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(value, "="))
	if err != nil || len(b) != 65 || b[0] != 4 {
		return false
	}
	_, err = ecdh.P256().NewPublicKey(b)
	return err == nil
}

// sequential: a value of at least ten bytes in runs of consecutive byte
// values (a base64 or hex alphabet), few runs for its length and one of six
// or more.
func sequential(v string) bool {
	if len(v) < 10 {
		return false
	}
	runs, longest, run := 1, 1, 1
	for i := 1; i < len(v); i++ {
		if v[i] == v[i-1]+1 {
			run++
		} else {
			runs, run = runs+1, 1
		}
		longest = max(longest, run)
	}
	return longest >= 6 && runs <= 1+len(v)/8
}
