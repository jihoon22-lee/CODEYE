package run

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-1013: a personal-token fetch reads only the owner's file the agent
// named for the job. Without a file (another node) it fails with
// personal_token_not_available_on_node; with a missing or unreadable entry
// with git_personal_token_unavailable; a host that refuses the token fails
// with git_personal_token_rejected and a repository the token's account
// cannot see with git_personal_token_no_access. The header git receives
// carries the personal token, never the platform token, and only in the
// environment. A fetch without a personal credential keeps its reasons.
func TestPersonalTokenFetch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake git")
	}
	dir := t.TempDir()
	personal := "gh" + "p_" + strings.Repeat("u", 36)
	platform := "gh" + "p_" + strings.Repeat("v", 36)
	userFile := filepath.Join(dir, "github-users", "0195f3a0-0000-7000-8000-000000000001.json")
	platformFile := filepath.Join(dir, "github-platform.json")
	if err := github.WritePlatformCredentials(platformFile, github.PlatformCredentials{"github.com": {SchemaVersion: github.CredentialSchema, Host: "github.com", Token: platform, Source: github.SourcePlatform}}); err != nil {
		t.Fatal(err)
	}
	src := workerproto.JobSource{Kind: "git", AllowedHost: "github.com", CredentialKind: workerproto.CredentialPersonal}
	// With the platform file holding the host, a personal job without its
	// own entry still never gets the platform token.
	if tok, why := fetchToken(src, platformFile); tok != "" || why != nodeproto.ReasonPersonalTokenNotAvailableOnNode {
		t.Fatalf("personal job without a file fell back: %q", why)
	}
	if tok, why := fetchToken(workerproto.JobSource{Kind: "git", AllowedHost: "github.com"}, platformFile); tok != platform || why != "" {
		t.Fatalf("platform job: %q", why)
	}
	if _, why := personalToken(src); why != nodeproto.ReasonPersonalTokenNotAvailableOnNode {
		t.Fatalf("no file: %q", why)
	}
	src.CredentialFile = userFile
	if tok, why := fetchToken(src, platformFile); tok != "" || why != nodeproto.ReasonGitPersonalTokenUnavailable {
		t.Fatalf("missing file: %q", why)
	}
	if err := github.UpdateUserCredentials(userFile, func(c github.PlatformCredentials) (bool, error) {
		c["ghe.example.test"] = github.Credential{SchemaVersion: github.CredentialSchema, Host: "ghe.example.test", Token: personal, Source: github.SourcePersonal}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if tok, why := fetchToken(src, platformFile); tok != "" || why != nodeproto.ReasonGitPersonalTokenUnavailable {
		t.Fatalf("entry of another host: %q", why)
	}
	if err := github.UpdateUserCredentials(userFile, func(c github.PlatformCredentials) (bool, error) {
		c["github.com"] = github.Credential{SchemaVersion: github.CredentialSchema, Host: "github.com", Token: personal, Source: github.SourcePersonal}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	token, why := fetchToken(src, platformFile)
	if why != "" || token != personal {
		t.Fatalf("personal token: %q", why)
	}

	record := filepath.Join(dir, "calls")
	fetch := func(stderr string) error {
		t.Helper()
		fake := filepath.Join(dir, "git")
		script := "#!/bin/sh\n{ printf 'ARGV'; for a in \"$@\"; do printf ' %s' \"$a\"; done; printf '\\n'; env | sort; printf 'END\\n'; } >> " + record + "\n" +
			"case \"$*\" in *\" fetch \"*|*\" ls-remote \"*) printf '%s\\n' '" + stderr + "' >&2; exit 128;; esac\nexit 0\n"
		if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := source.AcquireGit(context.Background(), "https://github.com/acme/widget", "main", filepath.Join(dir, "data"), source.DefaultLimits(),
			source.GitOptions{Executable: fake, AllowedHost: "github.com", Timeout: 10 * time.Second, Token: token})
		return err
	}
	err := fetch("fatal: Authentication failed for https://github.com/acme/widget/")
	if got := personalReason(err, sourceReason(err)); got != nodeproto.ReasonGitPersonalTokenRejected {
		t.Fatalf("refused token: %q (%v)", got, err)
	}
	if got := sourceReason(err); got != nodeproto.ReasonSourceAuthRequired {
		t.Fatalf("the platform's reason changed: %q", got)
	}
	err = fetch("remote: Repository not found.")
	if got := personalReason(err, sourceReason(err)); got != nodeproto.ReasonGitPersonalTokenNoAccess {
		t.Fatalf("no access: %q (%v)", got, err)
	}
	err = fetch("fatal: unable to access https://github.com/acme/widget/: Could not resolve host: github.com")
	if got := personalReason(err, sourceReason(err)); got != nodeproto.ReasonSourceUnreachable {
		t.Fatalf("unreachable: %q", got)
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	header := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+personal))
	platformHeader := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + platform))
	for _, call := range strings.Split(string(raw), "END\n") {
		if strings.TrimSpace(call) == "" {
			continue
		}
		argv, _, _ := strings.Cut(call, "\n")
		if strings.Contains(argv, personal) || strings.Contains(argv, "Authorization") {
			t.Fatalf("credential in argv %s", argv)
		}
		if !strings.Contains(call, "GIT_CONFIG_VALUE_0="+header+"\n") || strings.Contains(call, platformHeader) || strings.Contains(call, platform) {
			t.Fatalf("git did not get the personal header only: %s", argv)
		}
	}
	// The job's credential is not part of the analysis inputs.
	env := json.RawMessage(`{"worker_build":"x"}`)
	job := &workerproto.Job{Profile: "deep-review", Source: workerproto.JobSource{Kind: "git", RepositoryURL: "https://github.com/acme/widget", AllowedHost: "github.com"}}
	plain, err := environmentDigest(env, job, nil)
	if err != nil {
		t.Fatal(err)
	}
	job.Source.CredentialKind, job.Source.CredentialFile = workerproto.CredentialPersonal, userFile
	if withCredential, _ := environmentDigest(env, job, nil); withCredential != plain {
		t.Fatal("the credential entered the analysis input key")
	}
}
