//go:build !windows

package gitleaks

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// lockProject is a project with a typical go.sum (modules whose names hold
// a keyword of the generic rule, such as oauth2), a package-lock.json
// larger than one piece and many small source files. Hashes are digests
// of the names, made at run time.
func lockProject() map[string][]byte {
	h := func(s string) string { d := sha256.Sum256([]byte(s)); return base64.StdEncoding.EncodeToString(d[:]) }
	var sum strings.Builder
	for _, m := range []string{"golang.org/x/oauth2", "cloud.google.com/go/auth", "cloud.google.com/go/auth/oauth2adapt", "github.com/golang-jwt/jwt/v5",
		"github.com/aws/aws-sdk-go-v2/credentials", "github.com/hashicorp/vault/api", "golang.org/x/crypto", "github.com/google/uuid"} {
		for _, v := range []string{"v0.21.0", "v0.30.0", "v1.4.2"} {
			fmt.Fprintf(&sum, "%s %s h1:%s\n%s %s/go.mod h1:%s\n", m, v, h(m+v), m, v, h(m+v+"/go.mod"))
		}
	}
	names := []string{"oauth", "auth-header", "keycloak-js", "api-client", "jsonwebtoken", "passport", "token-types", "credential-provider", "react", "lodash"}
	type pkg struct {
		Version   string            `json:"version"`
		Resolved  string            `json:"resolved"`
		Integrity string            `json:"integrity"`
		License   string            `json:"license"`
		Deps      map[string]string `json:"dependencies"`
	}
	packages := map[string]pkg{}
	lock := map[string]any{"name": "app", "lockfileVersion": 3, "requires": true, "packages": packages}
	for i := 0; ; i++ {
		n := fmt.Sprintf("%s-%d", names[i%len(names)], i)
		d := sha512.Sum512([]byte(n))
		packages["node_modules/"+n] = pkg{Version: fmt.Sprintf("%d.%d.%d", i%7, i%31, i%5), Resolved: "https://registry.npmjs.org/" + n + "/-/" + n + "-1.0.0.tgz",
			Integrity: "sha512-" + base64.StdEncoding.EncodeToString(d[:]), License: "MIT", Deps: map[string]string{names[(i+3)%len(names)]: "^1.0.0"}}
		if i%200 == 0 {
			if b, _ := json.MarshalIndent(lock, "", "  "); len(b) > 3*pieceText {
				break
			}
		}
	}
	b, _ := json.MarshalIndent(lock, "", "  ")
	files := map[string][]byte{"go.mod": []byte("module example.test/app\n\ngo 1.22\n"), "go.sum": []byte(sum.String()), "web/package-lock.json": append(b, '\n')}
	for i := range 320 {
		files[fmt.Sprintf("pkg/p%03d/f.go", i)] = []byte(fmt.Sprintf("package p%03d\n\n// F returns %d.\nfunc F() int { return %d }\n", i, i, i))
	}
	files["vendor/github.com/acme/conf/config.go"] = []byte("package conf\n\nconst apiKey = \"" + genericValue() + "\"\n")
	return files
}

// genericValue is a made-up value of the generic rule's shape (a keyword,
// then a high-entropy token), the same in every call.
func genericValue() string {
	r := rand.New(rand.NewPCG(3, 5))
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 40)
	for i := range b {
		b[i] = alphabet[r.IntN(len(alphabet))]
	}
	return string(b)
}

// TC-838 (real tool): a typical go.sum and a lock file larger than one
// piece pass the screen of the default allowlist files (the generic rule
// matches go.sum's hashes and is not used on checksum manifests): both are
// processed. A generic-shaped value in a vendored source file, also on
// the default allowlist, flags that file: not processed, no finding. Two runs over the same input store the same read
// check bytes (the records are ordered), and the random read mark is in
// nothing stored.
func TestRealGitleaksLockFilesPassTheScreenAndStoreOneOrder(t *testing.T) {
	exe := testGitleaks(t)
	a, err := New(Settings{Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	var reads []string
	for run := range 2 {
		fx := anypacktest.New(t, "", lockProject(), domain.Scope{})
		res := packtest.RunTask(t, a, fx.Job, Name, &executor.Executor{})
		doc, raw := anypacktest.ReadEnvelope(t, fx.Job, res)
		anypacktest.AssertAbsent(t, genericValue(), "envelope", raw)
		if res.Status != domain.TaskSucceeded || len(doc.Observations) != 0 || doc.Coverage.Units[UnitFlaggedAllowlist] != 1 ||
			!slices.Contains(doc.Coverage.ProcessedPaths, "go.sum") || !slices.Contains(doc.Coverage.ProcessedPaths, "web/package-lock.json") ||
			slices.Contains(doc.Coverage.ProcessedPaths, "vendor/github.com/acme/conf/config.go") ||
			!slices.Contains(doc.Limitations, LimAllowlistFlagged) || !slices.Contains(doc.Limitations, LimPiecesRead) {
			t.Fatalf("run %d: %s/%s coverage %+v limitations %v", run, res.Status, res.Reason, doc.Coverage, doc.Limitations)
		}
		var sums []string
		for _, e := range doc.Executions {
			if strings.HasPrefix(e.Name, execRead) {
				sums = append(sums, e.Name+":"+e.Stdout.SHA256)
			}
		}
		if len(sums) == 0 {
			t.Fatalf("run %d: no read check execution", run)
		}
		reads = append(reads, strings.Join(sums, ","))
		anypacktest.AssertTreeAbsent(t, "codeyereadmark", fx.Job.Scratch)
	}
	if reads[0] != reads[1] {
		t.Fatalf("the stored read check streams differ:\n%s\n%s", reads[0], reads[1])
	}
}
