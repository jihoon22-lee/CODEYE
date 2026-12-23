package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/github/githubtest"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-1005, TC-1019: `codeye up` with a pull-request address pins the pull request of
// a project whose owner keeps a personal token with that token, and a token
// GitHub refuses fails the command and marks the token rejected without
// asking with the platform token. A member running `codeye up URL` gets a
// project of its own.
func TestUpPullRequestUsesTheOwnersPersonalToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private file modes")
	}
	pool, _ := isolatedStore(t)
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
	off := false
	if _, err := store.PatchProjectAnalysis(ctx, owner, p.ID, domain.AnalysisChoicesPatch{FetchDependencies: &off}); err != nil {
		t.Fatal(err)
	}
	queued, err := queuePullRequest(ctx, up, platform, p.ID, target, pullOptions{comment: optionalBool{set: true, value: true}}, &out)
	if err != nil {
		t.Fatalf("pin with the owner's token: %v", err)
	}
	// TC-1881: --comment is remembered and the other choices stay as they are stored.
	if got, err := store.GetProjectSummary(ctx, owner, p.ID); err != nil || got.Analysis != (domain.AnalysisChoices{SendSourceToModel: true, RunBuildScripts: true, CommentOnPullRequest: true}) {
		t.Fatalf("choices after --comment: %+v %v", got.Analysis, err)
	}
	// TC-1771: the command names no profile of its own.
	var profile string
	if err := pool.QueryRow(ctx, "SELECT request->>'profile' FROM runs WHERE id=$1", queued).Scan(&profile); err != nil || profile != domain.ProfileStages {
		t.Fatalf("run %s profile %q %v", queued, profile, err)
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

	// `codeye up URL` run by a member of the owner's project reuses only a
	// project the member owns: the member gets a project of its own, which
	// the owner's token never reads.
	member, err := store.CreateUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetMember(ctx, owner, p.ID, member, domain.RoleManager); err != nil {
		t.Fatal(err)
	}
	cfg := &instance.Config{Agent: instance.Agent{Git: filepath.Join(t.TempDir(), "git")}}
	plain := &upTarget{repoURL: "https://github.com/acme/widget", host: github.Host}
	mine, _, err := analyzeTarget(ctx, &running{store: store, user: member}, cfg, instance.Layout{}, plain, pullOptions{}, &out)
	if err != nil || mine == p.ID {
		t.Fatalf("member's up reused the owner's project: %s %v", mine, err)
	}
	if again, _, err := analyzeTarget(ctx, &running{store: store, user: member}, cfg, instance.Layout{}, plain, pullOptions{}, &out); err != nil || again != mine {
		t.Fatalf("member's second up %s %v", again, err)
	}
	if c, err := store.ProjectSourceCredential(ctx, member, mine, github.Host); err != nil || c.Personal || c.OwnerID != member {
		t.Fatalf("member's project credential %+v %v", c, err)
	}
}

// TC-1010: codeye up/start marks the node of its agent's node.json as the
// service's agent (nodes.service_agent) and clears any earlier mark; without
// a readable node.json it says so on stderr and marks nothing.
func TestStartMarksItsAgentAsTheServiceAgent(t *testing.T) {
	check, _ := isolatedStore(t)
	ctx := context.Background()
	store, err := openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	enroll := func(name string) string {
		token, secret := strings.Repeat("a", 63)+name[:1], strings.Repeat("b", 63)+name[:1]
		if _, err := store.IssueEnrollmentToken(ctx, "default", nil, token, time.Minute); err != nil {
			t.Fatal(err)
		}
		n, err := store.EnrollNode(ctx, postgres.Enrollment{TokenSHA256: token, SecretSHA256: secret, Name: name, OS: "linux", Arch: "amd64", Protocol: "0.1"})
		if err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	earlier, local := enroll("1-earlier"), enroll("2-local")
	if err := store.MarkServiceAgent(ctx, earlier); err != nil {
		t.Fatal(err)
	}
	layout := instance.Layout{Root: t.TempDir()}
	var stderr bytes.Buffer
	markServiceAgent(ctx, store, layout, &stderr)
	if !strings.Contains(stderr.String(), "cannot record the local agent") {
		t.Fatalf("no node.json: %q", stderr.String())
	}
	if err := os.MkdirAll(layout.AgentDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.AgentNodeFile(), []byte(`{"node_id":"`+local+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	markServiceAgent(ctx, store, layout, &stderr)
	if stderr.Len() != 0 {
		t.Fatalf("stderr %q", stderr.String())
	}
	var marked []string
	rows, err := check.Query(ctx, "SELECT id::text FROM nodes WHERE service_agent")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		marked = append(marked, id)
	}
	rows.Close()
	if len(marked) != 1 || marked[0] != local {
		t.Fatalf("marked %v, want only %s", marked, local)
	}
	// The local agent enrolled again under a new node ID: the next start
	// marks the new node in place of the old one.
	renewed := enroll("3-renewed")
	if err := os.WriteFile(layout.AgentNodeFile(), []byte(`{"node_id":"`+renewed+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	markServiceAgent(ctx, store, layout, &stderr)
	var only string
	if err := check.QueryRow(ctx, "SELECT string_agg(id::text,',') FROM nodes WHERE service_agent").Scan(&only); err != nil || only != renewed || stderr.Len() != 0 {
		t.Fatalf("after a new enrollment marked %q, want %s (%v, %q)", only, renewed, err, stderr.String())
	}
	// A revoked node is not marked, and the start says what that means in one line.
	if err := store.RevokeNode(ctx, renewed); err != nil {
		t.Fatal(err)
	}
	markServiceAgent(ctx, store, layout, &stderr)
	if line := stderr.String(); strings.Count(line, "\n") != 1 || !strings.Contains(line, "revoked") || !strings.Contains(line, "wait until a later codeye start") {
		t.Fatalf("revoked node: %q", line)
	}
}
