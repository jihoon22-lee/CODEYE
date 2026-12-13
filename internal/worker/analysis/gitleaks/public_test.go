package gitleaks

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Public look-alikes are generated at test time: a DER public key, a P-256
// point and an alphabet put together from its ranges. Nothing key-shaped is
// committed.
type lookAlikes struct{ extensionKey, pushKey, pushPrivate, alphabet, hexAlphabet, randomToken string }

func newLookAlikes(t *testing.T) lookAlikes {
	t.Helper()
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&rk.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	ek, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var alphabet []byte
	for _, r := range [][2]byte{{'A', 'Z'}, {'a', 'z'}, {'0', '9'}} {
		for c := r[0]; c <= r[1]; c++ {
			alphabet = append(alphabet, c)
		}
	}
	hexAlphabet := string(alphabet[52:62]) + string(alphabet[26:32])
	return lookAlikes{hexAlphabet: hexAlphabet, extensionKey: base64.StdEncoding.EncodeToString(der), pushKey: base64.RawURLEncoding.EncodeToString(ek.PublicKey().Bytes()),
		pushPrivate: base64.RawURLEncoding.EncodeToString(ek.Bytes()), alphabet: string(alphabet) + "-_", randomToken: strings.TrimPrefix(anypacktest.Secret(t), "AKIA") + "Zq81" + strings.ToLower(strings.TrimPrefix(anypacktest.Secret(t), "AKIA"))}
}

func lookAlikeFiles(v lookAlikes) map[string][]byte {
	return map[string][]byte{
		"extension/manifest.json": []byte("{\n  \"manifest_version\": 3,\n  \"name\": \"demo\",\n  \"key\": \"" + v.extensionKey + "\",\n  \"version\": \"1.0\"\n}\n"),
		"web/push.ts":             []byte("const options = { applicationServerKey: \"" + v.pushKey + "\" };\n"),
		"web/codec.go":            []byte("package codec\n\nfunc hex(token string) string {\n\ttokenHex := strings.Trim(token, \"" + v.hexAlphabet + "\")\n\treturn tokenHex\n}\n"),
		"other/manifest.json":     []byte("{\n  \"name\": \"no extension\",\n  \"key\": \"" + v.randomToken + "\"\n}\n"),
		"server/push_private.ts":  []byte("export const vapidPrivateKey = \"" + v.pushPrivate + v.pushPrivate + "\";\n"),
		"server/config.py":        []byte("api_key = \"" + v.randomToken + "\"\n"),
		"server/mixed.py":         []byte("token_alphabet = \"" + v.alphabet + "\"; api_key = " + v.randomToken + "\n"),
		"README.md":               []byte("# demo\n"),
	}
}

// TC-1358: the classification of public-by-design values reads the line of
// a generic-api-key detection: a browser extension manifest's key, a Web
// Push public key and an alphabet are public; a token in a manifest without
// manifest_version, a private push key, a random token and a line that
// holds a token next to an alphabet are not, nor is another rule or a match
// over two lines.
func TestPublicValuesAreNarrow(t *testing.T) {
	v := newLookAlikes(t)
	fx := packtest.NewFixture(t, "", toStrings(lookAlikeFiles(v)), domain.Scope{})
	var files []source.Entry
	for _, e := range fx.Job.Snapshot.Manifest.Entries {
		if e.Kind == "file" {
			files = append(files, e)
		}
	}
	p := newPublicValues(fx.Job.Snapshot.SnapshotDir, files)
	for _, c := range []struct {
		file, rule string
		line       int
		want       bool
	}{
		{"extension/manifest.json", publicRule, 4, true},
		{"extension/manifest.json", publicRule, 3, false},
		{"extension/manifest.json", "aws-access-token", 4, false},
		{"web/push.ts", publicRule, 1, true},
		{"web/codec.go", publicRule, 4, true},
		{"other/manifest.json", publicRule, 3, false},
		{"server/push_private.ts", publicRule, 1, false},
		{"server/config.py", publicRule, 1, false},
		{"server/mixed.py", publicRule, 1, false},
		{"missing.txt", publicRule, 1, false},
		{"web/push.ts", publicRule, 9, false},
	} {
		if got := p.Public(c.file, c.rule, c.line, c.line); got != c.want {
			t.Errorf("%s:%d %s public %v, want %v", c.file, c.line, c.rule, got, c.want)
		}
	}
	if p.Public("extension/manifest.json", publicRule, 4, 5) {
		t.Error("a match over two lines is classified")
	}
	if sequential(v.randomToken) || !sequential("0123456789abcdefABCDEF") || sequential("abcdef") {
		t.Error("sequential")
	}
}

func toStrings(m map[string][]byte) map[string]string {
	out := map[string]string{}
	for k, b := range m {
		out[k] = string(b)
	}
	return out
}

// TC-1359: with the real gitleaks the public values are not reported and
// their files are read but not claimed processed (flagged_public_value), so
// the read proof still withholds them from every model input (A117,
// TestFilesTheSecretsScanDidNotReadAreWithheld); the real tokens next to
// them are reported.
func TestRealGitleaksDropsPublicValues(t *testing.T) {
	a, err := New(Settings{Executable: testGitleaks(t)})
	if err != nil {
		t.Fatal(err)
	}
	v := newLookAlikes(t)
	fx := anypacktest.New(t, filepath.Join(t.TempDir(), "src"), lookAlikeFiles(v), domain.Scope{})
	res := packtest.RunTask(t, a, fx.Job, Name, &executor.Executor{})
	doc, raw := anypacktest.ReadEnvelope(t, fx.Job, res)
	for _, s := range []string{v.extensionKey, v.pushKey, v.randomToken} {
		anypacktest.AssertAbsent(t, s, "envelope", raw)
	}
	if res.Status != domain.TaskSucceeded || !doc.ReadProven() {
		t.Fatalf("%s/%s %+v", res.Status, res.Reason, doc.Outcome)
	}
	var places []string
	for _, o := range doc.Observations {
		places = append(places, o.Unit)
	}
	slices.Sort(places)
	places = slices.Compact(places)
	if want := []string{"other/manifest.json", "server/config.py", "server/mixed.py", "server/push_private.ts"}; !slices.Equal(places, want) {
		t.Fatalf("reported %v, want %v", places, want)
	}
	for _, f := range []string{"extension/manifest.json", "web/push.ts", "web/codec.go"} {
		if slices.Contains(doc.Coverage.ProcessedPaths, f) {
			t.Fatalf("%s claimed processed", f)
		}
	}
	if doc.Coverage.Units[UnitPublicValue] != 3 || !slices.Contains(doc.Limitations, LimPublicValuesNotReported) || !slices.Contains(doc.Coverage.ProcessedPaths, "README.md") {
		t.Fatalf("units %+v limitations %v processed %v", doc.Coverage.Units, doc.Limitations, doc.Coverage.ProcessedPaths)
	}
}
