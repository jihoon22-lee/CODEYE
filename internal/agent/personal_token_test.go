package agent

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-1012: only the agent the service starts on its own machine
// (--controller-sources with --git-user-credential-dir and git) advertises
// that it reads personal tokens; the directory needs --controller-sources.
// A personal-token job gets the path of the owner's one file there, never a
// token; on any other agent, or for an invalid account, the job carries the
// personal kind without a file, so the worker fails it instead of using
// another credential. A job without a credential is unchanged.
func TestPersonalTokenJobsOnlyOnTheServiceAgent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "secrets", "github-users")
	if _, err := New(Config{StateDir: t.TempDir(), GitUserCredentialDir: dir}); err == nil {
		t.Fatal("a personal token directory without --controller-sources")
	}
	if _, err := New(Config{StateDir: t.TempDir(), GitUserCredentialDir: "relative", ControllerSources: true}); err == nil {
		t.Fatal("a relative personal token directory")
	}
	// The capabilities only ask whether a git executable is configured: an
	// absolute path under the test's directory serves on every OS.
	git := filepath.Join(t.TempDir(), "git")
	service := &Agent{cfg: Config{ControllerSources: true, GitUserCredentialDir: dir, GitExecutable: git}}
	if caps := service.capabilities(); !slices.Contains(caps, nodeproto.UserGitCredentialsCapability) || !slices.Contains(caps, nodeproto.ControllerSourcesCapability) {
		t.Fatalf("service agent %v", caps)
	}
	for _, other := range []*Agent{
		{cfg: Config{ControllerSources: true, GitExecutable: git}},
		{cfg: Config{ControllerSources: true, GitUserCredentialDir: dir}},
		{cfg: Config{GitExecutable: git, GitHosts: []string{"github.com"}}},
	} {
		if slices.Contains(other.capabilities(), nodeproto.UserGitCredentialsCapability) {
			t.Fatalf("%+v advertises personal tokens", other.cfg)
		}
	}
	owner := domain.NewID()
	a := activeAttempt{}
	a.job.Source = nodeproto.JobSource{Kind: "git", RepositoryURL: "https://github.com/acme/widget", Host: "github.com",
		Credential: &nodeproto.JobCredential{Kind: nodeproto.CredentialPersonal, UserID: owner}}
	j := service.buildJob(&a)
	if j.Source.CredentialKind != workerproto.CredentialPersonal || j.Source.CredentialFile != filepath.Join(dir, owner+".json") || j.Source.AllowedHost != "github.com" {
		t.Fatalf("service job %+v", j.Source)
	}
	remote := &Agent{cfg: Config{GitExecutable: git, GitHosts: []string{"github.com"}}}
	if j := remote.buildJob(&a); j.Source.CredentialKind != workerproto.CredentialPersonal || j.Source.CredentialFile != "" {
		t.Fatalf("remote job %+v", j.Source)
	}
	a.job.Source.Credential.UserID = "../" + owner
	if j := service.buildJob(&a); j.Source.CredentialKind != workerproto.CredentialPersonal || j.Source.CredentialFile != "" {
		t.Fatalf("crafted account %+v", j.Source)
	}
	a.job.Source.Credential = &nodeproto.JobCredential{Kind: "delegated", UserID: owner}
	if j := service.buildJob(&a); j.Source.CredentialKind != workerproto.CredentialPersonal || j.Source.CredentialFile != "" {
		t.Fatalf("unknown kind %+v", j.Source)
	}
	a.job.Source.Credential = nil
	if j := service.buildJob(&a); j.Source.CredentialKind != "" || j.Source.CredentialFile != "" {
		t.Fatalf("plain job %+v", j.Source)
	}
}
