package gitleaks

import (
	"bytes"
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
// manifest (the extension's public key), a Web Push VAPID public key or a
// subscription's p256dh key (a P-256 point the browser is given), and a
// sequential alphabet string (a base64 or hex alphabet, a Trim set).
//
// The classification decides what the report shows, never what reaches a
// model: the gitleaks configuration is unchanged (the head scan, its read
// check and the merge-base scan of a pull request read the same rules), and
// a file whose every detection is such a value is left out of
// processed_paths (UnitPublicValue), so a scan that proves its reading
// (A117) still withholds it from every model input. Only generic-api-key
// on a single line is classified; the value is read in this process and
// never recorded.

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
	quoted          = regexp.MustCompile("\"([^\"\\\\]*)\"|'([^'\\\\]*)'|`([^`]*)`")
	token           = regexp.MustCompile(`[A-Za-z0-9+/=_.-]{16,}`)
	digit           = regexp.MustCompile(`[0-9]`)
	letter          = regexp.MustCompile(`[A-Za-z]`)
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

// Public reports a detection of rule on lines start..end of file whose
// value is public by design.
func (p *publicValues) Public(file, rule string, start, end int) bool {
	if p == nil || rule != publicRule || start != end || start < 1 {
		return false
	}
	lines := p.text(file)
	if start > len(lines) {
		return false
	}
	line := strings.TrimSpace(strings.TrimSuffix(lines[start-1], "\r"))
	return manifestKey(file, lines, line) || pushPublicKey(line) || alphabetOnly(line)
}

// manifestKey: the top-level "key" of a browser extension manifest (a file
// manifest.json with a numeric manifest_version), on its own line, whose
// value is a DER public key.
func manifestKey(file string, lines []string, line string) bool {
	m := manifestKeyLine.FindStringSubmatch(line)
	if m == nil || path.Base(file) != "manifest.json" {
		return false
	}
	var doc struct {
		ManifestVersion *json.Number `json:"manifest_version"`
		Key             *string      `json:"key"`
	}
	d := json.NewDecoder(strings.NewReader(strings.Join(lines, "\n")))
	d.UseNumber()
	if d.Decode(&doc) != nil || doc.ManifestVersion == nil || doc.Key == nil || *doc.Key != m[1] {
		return false
	}
	der, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		return false
	}
	_, err = x509.ParsePKIXPublicKey(der)
	return err == nil
}

// pushPublicKey: a line that names a Web Push public key (VAPID public key,
// applicationServerKey, p256dh) and no private one, whose every long string
// is an uncompressed P-256 point in base64url.
func pushPublicKey(line string) bool {
	lower := strings.ToLower(line)
	named := strings.Contains(lower, "applicationserverkey") || strings.Contains(lower, "p256dh") ||
		strings.Contains(lower, "vapid") && strings.Contains(lower, "public")
	if !named || strings.Contains(lower, "private") || strings.Contains(lower, "secret") || bareToken(line) {
		return false
	}
	values := literals(line)
	found := false
	for _, v := range values {
		if len(v) < 20 {
			continue
		}
		if !p256Point(v) {
			return false
		}
		found = true
	}
	return found
}

func p256Point(v string) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil || len(b) != 65 || b[0] != 4 {
		return false
	}
	_, err = ecdh.P256().NewPublicKey(b)
	return err == nil
}

// alphabetOnly: every string of eight or more characters on the line is a
// sequential alphabet (runs of consecutive characters such as
// "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/").
func alphabetOnly(line string) bool {
	if bareToken(line) {
		return false
	}
	found := false
	for _, v := range literals(line) {
		if len(v) < 8 {
			continue
		}
		if !sequential(v) {
			return false
		}
		found = true
	}
	return found
}

// sequential: at least ten bytes in runs of consecutive byte values, few
// runs for the length and one of six or more.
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

// bareToken: outside its quoted strings the line holds a long token of
// letters and digits, which the match may have been (identifiers without
// digits are names, not values).
func bareToken(line string) bool {
	if !quoted.MatchString(line) {
		return false
	}
	for _, t := range token.FindAllString(quoted.ReplaceAllString(line, " "), -1) {
		if digit.MatchString(t) && letter.MatchString(t) {
			return true
		}
	}
	return false
}

// literals are the quoted strings of a line or, when it has none, the value
// after its first "=" or ":".
func literals(line string) []string {
	var out []string
	for _, m := range quoted.FindAllStringSubmatch(line, -1) {
		out = append(out, m[1]+m[2]+m[3])
	}
	if len(out) > 0 {
		return out
	}
	if i := strings.IndexAny(line, "=:"); i >= 0 {
		v := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line[i+1:]), ",;"))
		if v != "" && !bytes.ContainsAny([]byte(v), " \t") {
			out = append(out, v)
		}
	}
	return out
}
