package gitleaks

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Public look-alikes are generated at test time: a DER public key, a P-256
// point and an alphabet put together from its ranges. Nothing key-shaped is
// committed.
type lookAlikes struct {
	extensionKey, pushKey, pushPrivate, alphabet, hexAlphabet, randomToken string
	// shapedKey is RSA SubjectPublicKeyInfo framing around random bytes
	// with a length that disagrees with its size;
	// privateKey a PKCS#8 private key.
	shapedKey, privateKey string
}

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
	body := make([]byte, 270)
	if _, err := rand.Read(body); err != nil {
		t.Fatal(err)
	}
	// The declared length is one byte more than the value holds, as in a
	// truncated or hand-made key.
	shaped := append([]byte{0x30, 0x82, 0x01, byte(len(rsaSPKI) + len(body) + 1 - 256)}, rsaSPKI...)
	shaped = append(shaped, body...)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(rk)
	if err != nil {
		t.Fatal(err)
	}
	return lookAlikes{shapedKey: base64.StdEncoding.EncodeToString(shaped), privateKey: base64.StdEncoding.EncodeToString(pkcs8), hexAlphabet: hexAlphabet, extensionKey: base64.StdEncoding.EncodeToString(der), pushKey: base64.RawURLEncoding.EncodeToString(ek.PublicKey().Bytes()),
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

// spanOf is the 1-based columns of a generic-api-key match on line: from
// the key name to the byte after the value, as gitleaks reports them on a
// file's first line (shift 0) or one too high on a later one (shift 1).
func spanOf(t *testing.T, line, name, value string, shift int) (int, int) {
	t.Helper()
	a, v := strings.Index(line, name), strings.Index(line, value)
	if a < 0 || v < a {
		t.Fatalf("no %q before the value on %q", name, line)
	}
	return a + 1 + shift, v + len(value) + 1 + shift
}

// TC-1358: the classification reads the exact value gitleaks matched (the
// last token of the reported span), never the rest of the line: a browser
// extension manifest's key, a Web Push public key and an alphabet are
// public; a token in a manifest without manifest_version, a private push
// key and a random token are not. A real secret on a line that also holds a
// public value, a span that cuts a longer token, a detection without
// columns, another rule and a match over two lines are not classified.
func TestPublicValuesAreNarrow(t *testing.T) {
	v := newLookAlikes(t)
	files := lookAlikeFiles(v)
	mixed := "const options = { applicationServerKey: \"" + v.pushKey + "\", api_key: \"" + v.randomToken + "\" };"
	files["web/mixed.ts"] = []byte(mixed + "\n")
	files["web/bare.ts"] = []byte("const KEY = \"" + v.pushKey + "\";\n")
	manifest := func(key string) []byte {
		return []byte("{\n  \"manifest_version\": 3,\n  \"key\": \"" + key + "\"\n}\n")
	}
	files["shaped/manifest.json"], files["private/manifest.json"] = manifest(v.shapedKey), manifest(v.privateKey)
	fx := packtest.NewFixture(t, "", toStrings(files), domain.Scope{})
	var entries []source.Entry
	for _, e := range fx.Job.Snapshot.Manifest.Entries {
		if e.Kind == "file" {
			entries = append(entries, e)
		}
	}
	p := newPublicValues(fx.Job.Snapshot.SnapshotDir, entries)
	lineOf := func(file string, n int) string { return strings.Split(string(files[file]), "\n")[n-1] }
	for _, c := range []struct {
		file, rule, name, value string
		line, shift             int
		want                    bool
	}{
		{"extension/manifest.json", publicRule, "key", v.extensionKey, 4, 1, true},
		{"extension/manifest.json", publicRule, "key", v.extensionKey, 4, 0, true},
		{"extension/manifest.json", "aws-access-token", "key", v.extensionKey, 4, 1, false},
		{"web/push.ts", publicRule, "applicationServerKey", v.pushKey, 1, 0, true},
		{"web/codec.go", publicRule, "token", v.hexAlphabet, 4, 1, true},
		{"other/manifest.json", publicRule, "key", v.randomToken, 3, 1, false},
		{"server/push_private.ts", publicRule, "vapidPrivateKey", v.pushPrivate + v.pushPrivate, 1, 0, false},
		{"server/config.py", publicRule, "api_key", v.randomToken, 1, 0, false},
		// The real secret next to a public value on one line, and the
		// public value of that line by its own span.
		{"web/mixed.ts", publicRule, "api_key", v.randomToken, 1, 0, false},
		{"web/mixed.ts", publicRule, "applicationServerKey", v.pushKey, 1, 0, true},
		// A P-256 point is public by its shape; a manifest key framed as an
		// RSA public key is public, a private key there is not.
		{"web/bare.ts", publicRule, "KEY", v.pushKey, 1, 0, true},
		{"shaped/manifest.json", publicRule, "key", v.shapedKey, 3, 1, true},
		{"private/manifest.json", publicRule, "key", v.privateKey, 3, 1, false},
	} {
		col, end := spanOf(t, lineOf(c.file, c.line), c.name, c.value, c.shift)
		if got := p.Public(c.file, c.rule, c.line, c.line, col, end); got != c.want {
			t.Errorf("%s:%d %s %s public %v, want %v", c.file, c.line, c.rule, c.name, got, c.want)
		}
	}
	col, end := spanOf(t, mixed, "applicationServerKey", v.pushKey, 0)
	if p.Public("web/mixed.ts", publicRule, 1, 1, col, end+len(", api_key: \"")+len(v.randomToken)) {
		t.Error("a span that ends on the secret is classified by the public value before it")
	}
	if p.Public("web/push.ts", publicRule, 1, 1, col, end-3) {
		t.Error("a span that cuts the value is classified")
	}
	if p.Public("web/push.ts", publicRule, 1, 1, 0, 0) || p.Public("extension/manifest.json", publicRule, 4, 5, 3, 9) || p.Public("missing.txt", publicRule, 1, 1, 1, 20) {
		t.Error("a detection without columns, over two lines or in an unknown file is classified")
	}
	if sequential(v.randomToken) || !sequential(v.hexAlphabet) || sequential("abcdef") {
		t.Error("sequential")
	}
}

// TC-1360: public values are dropped only after a complete scan whose read
// check proved the file read; the file is then recorded in
// withheld_from_model, which the secrets screen and the report excerpts
// withhold. When the read check fails, the detection stays an observation.
func TestPublicValuesOnlyAfterAProvenRead(t *testing.T) {
	v := newLookAlikes(t)
	files := map[string][]byte{"extension/manifest.json": lookAlikeFiles(v)["extension/manifest.json"], "README.md": []byte("# demo\n")}
	line := strings.Split(string(files["extension/manifest.json"]), "\n")[3]
	col, end := spanOf(t, line, "key", v.extensionKey, 1)
	record := fmt.Sprintf(`{"rule":"generic-api-key","file":"extension/manifest.json","symlink":"","start_line":4,"end_line":4,"start_column":%d,"end_column":%d,"entropy":5.5000}`, col, end) + "\n"
	scans := map[string]anypacktest.Recorded{".": {Exit: ExitCodeLeaks, Stdout: []byte(record + `{"codeye_end":true,"findings":1}` + "\n"),
		Stderr: []byte("10:11PM INF scanned ~300 bytes (300 bytes) in 4.4ms\n10:11PM WRN leaks found: 1\n")}}
	p := replay(t, replayCase{files: files, scans: scans})
	d := p.doc
	if p.res.Status != domain.TaskSucceeded || len(d.Observations) != 0 || !slices.Equal(d.WithheldFromModel, []string{"extension/manifest.json"}) ||
		slices.Contains(d.Coverage.ProcessedPaths, "extension/manifest.json") || d.Coverage.Units[UnitPublicValue] != 1 {
		t.Fatalf("%s/%s observations %d withheld %v coverage %+v", p.res.Status, p.res.Reason, len(d.Observations), d.WithheldFromModel, d.Coverage)
	}
	p = replay(t, replayCase{files: files, scans: scans, mutate: func(s executor.Spec, r *executor.Result) {
		if isReadScan(s) {
			r.Status, r.ExitCode = executor.StatusTimedOut, nil
		}
	}})
	if p.res.Status == domain.TaskSucceeded || len(p.doc.Observations) != 1 || p.doc.WithheldFromModel != nil {
		t.Fatalf("failed read check: %s/%s observations %d withheld %v", p.res.Status, p.res.Reason, len(p.doc.Observations), p.doc.WithheldFromModel)
	}
}

func toStrings(m map[string][]byte) map[string]string {
	out := map[string]string{}
	for k, b := range m {
		out[k] = string(b)
	}
	return out
}

// TC-1359: with the real gitleaks a public value is never reported; a file
// whose only detections were public values is read but not claimed
// processed and is recorded in withheld_from_model, so the secrets screen
// withholds it from every model input; every other detection is reported.
// gitleaks' generic rule skips some random values by its own filters, so
// the expectation follows the files its scan reported.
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
	public := []string{"extension/manifest.json", "web/codec.go", "web/push.ts"}
	var flagged []string
	for _, e := range res.Executions {
		if e.Name == execScan {
			for _, f := range parseStdout(e.Result.Stdout.Data).Findings {
				flagged = append(flagged, f.File)
			}
		}
	}
	slices.Sort(flagged)
	flagged = slices.Compact(flagged)
	var reported, withheld []string
	for _, f := range flagged {
		if slices.Contains(public, f) {
			withheld = append(withheld, f)
		} else {
			reported = append(reported, f)
		}
	}
	var places []string
	for _, o := range doc.Observations {
		places = append(places, o.Unit)
	}
	slices.Sort(places)
	places = slices.Compact(places)
	if !slices.Equal(places, reported) || !slices.Equal(doc.WithheldFromModel, withheld) || !slices.Contains(withheld, "web/codec.go") {
		t.Fatalf("flagged %v: reported %v withheld %v", flagged, places, doc.WithheldFromModel)
	}
	for _, f := range withheld {
		if slices.Contains(doc.Coverage.ProcessedPaths, f) {
			t.Fatalf("%s claimed processed", f)
		}
	}
	if doc.Coverage.Units[UnitPublicValue] != len(withheld) || !slices.Contains(doc.Limitations, LimPublicValuesNotReported) || !slices.Contains(doc.Coverage.ProcessedPaths, "README.md") {
		t.Fatalf("units %+v limitations %v processed %v", doc.Coverage.Units, doc.Limitations, doc.Coverage.ProcessedPaths)
	}
}

// treeAdapter runs the gitleaks tree scan for an acquisition, as the
// worker's treeScanner does.
type treeAdapter struct {
	a      *Analyzer
	runner executor.Runner
}

func (t treeAdapter) Reads(p string) bool { return t.a.Reads(p) }
func (t treeAdapter) MaxFileBytes() int64 { return t.a.MaxFileBytes() }
func (t treeAdapter) Scan(ctx context.Context, work, tree string, timeout time.Duration) source.BaseScanRun {
	return t.a.ScanTree(ctx, t.runner, work, tree, timeout)
}

// TC-1363: with the real gitleaks, a key in a committed .env that the
// snapshot withholds is found by the acquisition's scan and carried into
// the envelope's secret_named_files (rule and lines, never the value),
// while the file reaches neither the snapshot, the work copy nor an
// observation; a clean withheld file is clean.
func TestRealGitleaksScansSecretNamedFiles(t *testing.T) {
	a, err := New(Settings{Executable: testGitleaks(t)})
	if err != nil {
		t.Fatal(err)
	}
	secret := anypacktest.Secret(t)
	files := map[string][]byte{
		"main.go":              []byte("package main\n\nfunc main() {}\n"),
		"README.md":            []byte("# demo\n"),
		"app/.env":             []byte("PORT=8080\nAWS_ACCESS_KEY_ID=" + secret + "\n"),
		"config/.env.local":    []byte("PORT=8081\n"),
		"deploy/settings.yaml": []byte("name: demo\n"),
	}
	runner := &executor.Executor{}
	fx := anypacktest.NewScanned(t, filepath.Join(t.TempDir(), "src"), files, domain.Scope{}, treeAdapter{a: a, runner: runner})
	for _, dir := range []string{fx.Job.Snapshot.SnapshotDir, fx.Job.Snapshot.WorkspaceDir} {
		anypacktest.AssertTreeAbsent(t, secret, dir)
	}
	anypacktest.AssertTreeAbsent(t, secret, fx.Job.Snapshot.Root)
	res := packtest.RunTask(t, a, fx.Job, Name, runner)
	doc, raw := anypacktest.ReadEnvelope(t, fx.Job, res)
	anypacktest.AssertAbsent(t, secret, "envelope", raw)
	if res.Status != domain.TaskSucceeded || len(doc.Observations) != 0 || len(doc.SecretNamedFiles) != 2 {
		t.Fatalf("%s/%s observations %d secret-named %+v", res.Status, res.Reason, len(doc.Observations), doc.SecretNamedFiles)
	}
	env, local := doc.SecretNamedFiles[0], doc.SecretNamedFiles[1]
	if env.Path != "app/.env" || env.State != source.BaseFlagged || len(env.Findings) != 1 || env.Findings[0].Rule != "aws-access-token" || env.Findings[0].StartLine != 2 {
		t.Fatalf(".env %+v", env)
	}
	if local.Path != "config/.env.local" || local.State != source.BaseClean {
		t.Fatalf(".env.local %+v", local)
	}
	if !slices.Contains(doc.Limitations, LimSecretNamedFlagged) || slices.Contains(doc.Limitations, LimSecretNamedNotScanned) {
		t.Fatalf("limitations %v", doc.Limitations)
	}
}
