package main

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-1019: `codeye up` with a pull-request address pins the pull request of
// a project whose owner keeps a personal token with that token, and a token
// GitHub refuses fails the command and marks the token rejected without
// asking with the platform token.
func TestUpPullRequestUsesTheOwnersPersonalToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	isolatedStore(t)
	ctx := context.Background()
	store, err := openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	platformToken, personal := "gh"+"p_"+strings.Repeat("q", 36), "gh"+"p_"+strings.Repeat("u", 36)
	fake := githubtest.New(platformToken, "platform-bot")
	defer fake.Close()
	fake.Users = map[string]string{personal: "alice"}
	fake.Private = map[string]string{"acme/widget": "alice"}
	fake.AddPullRequest("acme/widget", githubtest.PullRequest{Number: 7, Title: "Fix", State: "open", BaseRef: "main", BaseSHA: strings.Repeat("a", 40),
		HeadRef: "fix", HeadSHA: strings.Repeat("b", 40), HeadRepo: "acme/widget"})
	state := t.TempDir()
	platform := github.Platform{PublicAPI: fake.URL, Hosts: []string{github.Host}, CredentialFile: github.PlatformCredentialFile(state), UserCredentialDir: github.UserCredentialDir(state)}
	if err := github.WritePlatformCredentials(platform.CredentialFile, github.PlatformCredentials{github.Host: {SchemaVersion: github.CredentialSchema, Host: github.Host, Token: platformToken, Source: github.SourcePlatform}}); err != nil {
		t.Fatal(err)
	}
	owner, err := store.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	prov, _, err := store.EnsureProvider(ctx, github.Host)
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.RegisterProject(ctx, owner, postgres.ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveGitCredential(ctx, owner, github.Host, "alice", "classic"); err != nil {
		t.Fatal(err)
	}
	if err := github.UpdateUserCredentials(filepath.Join(platform.UserCredentialDir, owner+".json"), func(c github.PlatformCredentials) (bool, error) {
		c[github.Host] = github.Credential{SchemaVersion: github.CredentialSchema, Host: github.Host, Token: personal, Source: github.SourcePersonal, Login: "alice"}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	up := &running{store: store, user: owner}
	target := &upTarget{repoURL: "https://github.com/acme/widget", host: github.Host, pullRequest: 7}
	var out bytes.Buffer
	if _, err := queuePullRequest(ctx, up, platform, p.ID, target, pullOptions{}, &out); err != nil {
		t.Fatalf("pin with the owner's token: %v", err)
	}
	for _, r := range fake.Requests() {
		if r.Login != "alice" {
			t.Fatalf("a request without the owner's token %+v", r)
		}
	}
	delete(fake.Users, personal)
	n := len(fake.Requests())
	_, err = queuePullRequest(ctx, up, platform, p.ID, target, pullOptions{}, &out)
	if err == nil || !strings.Contains(err.Error(), "refused the project owner's personal token") {
		t.Fatalf("refused token: %v", err)
	}
	for _, r := range fake.Requests()[n:] {
		if r.Login == "platform-bot" {
			t.Fatal("the platform token was asked in place of the refused personal token")
		}
	}
	if c, err := store.GitCredentialOf(ctx, owner, github.Host); err != nil || c.State != postgres.GitCredentialRejected {
		t.Fatalf("not marked rejected: %+v %v", c, err)
	}
	if strings.Contains(out.String(), personal) {
		t.Fatal("the token reached the output")
	}
}
