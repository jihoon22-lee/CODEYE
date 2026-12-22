package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// permFake is a GitHub API whose answers each test case sets: the status of
// a path (default 200 with a small JSON body) and the headers of GET /user.
type permFake struct {
	mu       sync.Mutex
	status   map[string]int
	body     map[string]string
	scopes   *string
	requests []string
	writes   int
}

func newPermFake() *permFake {
	return &permFake{status: map[string]int{}, body: map[string]string{
		"/user":           `{"login":"octo","id":1}`,
		"/repos/o/r":      `{"full_name":"o/r","private":true,"archived":false,"has_issues":true}`,
		"/repos/o/public": `{"full_name":"o/public","private":false,"archived":false,"has_issues":true}`,
	}}
}

func (f *permFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if r.Method != http.MethodGet {
		f.writes++
	}
	if r.URL.Path == "/user" && f.scopes != nil {
		w.Header().Set("X-OAuth-Scopes", *f.scopes)
	}
	status, ok := f.status[r.URL.Path]
	if !ok {
		status = http.StatusOK
	}
	switch status {
	case http.StatusTooManyRequests:
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("Retry-After", "30")
	case -1:
		// A connection that ends without an answer.
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		_ = conn.Close()
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if b, ok := f.body[r.URL.Path]; ok {
		_, _ = w.Write([]byte(b))
	} else if strings.HasSuffix(r.URL.Path, "/permission") {
		_, _ = w.Write([]byte(`{"permission":"write"}`))
	} else {
		_, _ = w.Write([]byte(`[]`))
	}
}

func scopes(s string) *string { return &s }

func states(p PermissionCheck) map[string]string {
	out := map[string]string{}
	for _, c := range p.Capabilities {
		out[c.Name] = c.State + "/" + c.Reason
	}
	return out
}

func TestCheckPermissions(t *testing.T) {
	const token = "ghp_permissionchecktokenvalue000000"
	cases := []struct {
		name  string
		token string
		repo  string
		setup func(*permFake)
		kind  string
		want  map[string]string
	}{
		{
			name: "classic token with repo", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("repo, read:org") },
			want: map[string]string{
				CapReadRepository: "granted/read_request_succeeded", CapReadContents: "granted/read_request_succeeded",
				CapReadPullRequests: "granted/read_request_succeeded", CapWritePullRequestComments: "granted/classic_scope",
				CapWriteIssues: "granted/classic_scope", CapReadCollaboratorPermission: "granted/read_request_succeeded",
			},
		},
		{
			name: "classic token without a repository scope", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("read:org") },
			want: map[string]string{
				CapReadRepository: "granted/read_request_succeeded", CapWritePullRequestComments: "missing/classic_scope_missing",
				CapWriteIssues: "missing/classic_scope_missing",
			},
		},
		{
			// An empty header is not documented as "no scopes": nothing is missing for it.
			name: "empty scopes header", token: token, repo: "o/r", kind: TokenOther,
			setup: func(f *permFake) { f.scopes = scopes("") },
			want: map[string]string{
				CapWriteIssues: "unknown/token_permissions_not_exposed", CapWritePullRequestComments: "unknown/token_permissions_not_exposed",
			},
		},
		{
			name: "token refused during the check", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("repo"); f.status["/repos/o/r/pulls"] = http.StatusUnauthorized },
			want: map[string]string{
				CapReadContents: "granted/read_request_succeeded", CapReadPullRequests: "missing/token_refused", CapWriteIssues: "missing/token_refused",
			},
		},
		{
			name: "classic public_repo on a private repository", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("public_repo") },
			want:  map[string]string{CapWriteIssues: "missing/classic_scope_missing"},
		},
		{
			name: "classic public_repo on a public repository", token: token, repo: "o/public", kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("public_repo") },
			want:  map[string]string{CapWriteIssues: "granted/classic_scope", CapWritePullRequestComments: "granted/classic_scope"},
		},
		{
			name: "classic without a repository scope and no repository", token: token, kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("read:org") },
			want: map[string]string{
				CapReadRepository: "not_checked/repository_not_given", CapWriteIssues: "missing/classic_scope_missing",
				CapWritePullRequestComments: "missing/classic_scope_missing",
			},
		},
		{
			name: "classic with repo and no repository", token: token, kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("repo") },
			want:  map[string]string{CapWriteIssues: "not_checked/repository_not_given"},
		},
		{
			name: "fine-grained token: writes are unknown, never granted", token: token, repo: "o/r", kind: TokenOther,
			want: map[string]string{
				CapReadRepository: "granted/read_request_succeeded", CapReadContents: "granted/read_request_succeeded",
				CapWriteIssues: "unknown/token_permissions_not_exposed", CapWritePullRequestComments: "unknown/token_permissions_not_exposed",
			},
		},
		{
			name: "fine-grained token without Issues and Pull requests", token: token, repo: "o/r", kind: TokenOther,
			setup: func(f *permFake) {
				f.status["/repos/o/r/issues"] = http.StatusForbidden
				f.status["/repos/o/r/pulls"] = http.StatusForbidden
				f.status["/repos/o/r/commits"] = http.StatusForbidden
			},
			want: map[string]string{
				CapReadContents: "missing/github_forbidden", CapReadPullRequests: "missing/github_forbidden",
				CapWriteIssues: "missing/github_forbidden", CapWritePullRequestComments: "missing/github_forbidden",
			},
		},
		{
			name: "fine-grained token without Issues only", token: token, repo: "o/r", kind: TokenOther,
			setup: func(f *permFake) { f.status["/repos/o/r/issues"] = http.StatusForbidden },
			want:  map[string]string{CapWriteIssues: "missing/github_forbidden", CapWritePullRequestComments: "unknown/token_permissions_not_exposed"},
		},
		{
			name: "issues turned off and archived", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) {
				f.scopes = scopes("repo")
				f.body["/repos/o/r"] = `{"full_name":"o/r","private":true,"archived":true,"has_issues":false}`
			},
			want: map[string]string{CapWriteIssues: "missing/repository_archived", CapWritePullRequestComments: "missing/repository_archived"},
		},
		{
			name: "issues turned off", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) {
				f.scopes = scopes("repo")
				f.body["/repos/o/r"] = `{"full_name":"o/r","private":true,"archived":false,"has_issues":false}`
			},
			want: map[string]string{CapWriteIssues: "missing/issues_disabled", CapWritePullRequestComments: "granted/classic_scope"},
		},
		{
			name: "empty repository", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("repo"); f.status["/repos/o/r/commits"] = http.StatusConflict },
			want:  map[string]string{CapReadContents: "unknown/repository_empty", CapReadPullRequests: "granted/read_request_succeeded"},
		},
		{
			name: "repository not visible", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) { f.scopes = scopes("repo"); f.status["/repos/o/r"] = http.StatusNotFound },
			want: map[string]string{
				CapReadRepository: "missing/github_not_found", CapReadContents: "missing/github_not_found", CapWriteIssues: "missing/github_not_found",
			},
		},
		{
			name: "refused token", token: token, repo: "o/r", kind: TokenUnknown,
			setup: func(f *permFake) { f.status["/user"] = http.StatusUnauthorized },
			want:  map[string]string{CapReadRepository: "missing/token_refused", CapWriteIssues: "missing/token_refused"},
		},
		{
			name: "rate limited", token: token, repo: "o/r", kind: TokenClassic,
			setup: func(f *permFake) {
				f.scopes = scopes("repo")
				f.status["/repos/o/r/pulls"] = http.StatusTooManyRequests
			},
			want: map[string]string{
				CapReadContents: "granted/read_request_succeeded", CapReadPullRequests: "not_checked/github_rate_limited",
				CapWriteIssues: "not_checked/github_rate_limited",
			},
		},
		{
			name: "network failure", token: token, repo: "o/r", kind: TokenUnknown,
			setup: func(f *permFake) { f.status["/user"] = -1 },
			want:  map[string]string{CapReadRepository: "not_checked/github_unavailable", CapWriteIssues: "not_checked/github_unavailable"},
		},
		{
			name: "no token: public reads, no writes", repo: "o/public", kind: TokenNone,
			want: map[string]string{
				CapReadRepository: "granted/read_request_succeeded", CapWriteIssues: "missing/no_credential",
				CapWritePullRequestComments: "missing/no_credential", CapReadCollaboratorPermission: "missing/no_credential",
			},
		},
		{
			name: "no token and a repository it cannot see: the writes lack a token", repo: "o/r", kind: TokenNone,
			setup: func(f *permFake) { f.status["/repos/o/r"] = http.StatusNotFound },
			want: map[string]string{
				CapReadRepository: "missing/github_not_found", CapReadContents: "missing/github_not_found", CapWriteIssues: "missing/no_credential",
				CapWritePullRequestComments: "missing/no_credential", CapReadCollaboratorPermission: "missing/no_credential",
			},
		},
		{
			name: "installation covering the repository", token: token, repo: "o/r", kind: TokenAppInstallation,
			setup: func(f *permFake) {
				f.status["/user"] = http.StatusForbidden
				f.body["/installation/repositories"] = `{"total_count":2,"repository_selection":"selected","repositories":[{"full_name":"o/x"},{"full_name":"O/R"}]}`
			},
			want: map[string]string{
				CapReadRepository: "granted/read_request_succeeded", CapWriteIssues: "unknown/token_permissions_not_exposed",
				CapReadCollaboratorPermission: "not_checked/account_unknown",
			},
		},
		{
			name: "installation with partial permissions", token: token, repo: "o/r", kind: TokenAppInstallation,
			setup: func(f *permFake) {
				f.status["/user"] = http.StatusForbidden
				f.status["/repos/o/r/issues"] = http.StatusForbidden
				f.status["/repos/o/r/pulls"] = http.StatusForbidden
				f.body["/installation/repositories"] = `{"total_count":1,"repository_selection":"all","repositories":[{"full_name":"o/r"}]}`
			},
			want: map[string]string{
				CapReadContents: "granted/read_request_succeeded", CapReadPullRequests: "missing/github_forbidden",
				CapWriteIssues: "missing/github_forbidden", CapWritePullRequestComments: "missing/github_forbidden",
			},
		},
		{
			name: "selected installation without the repository", token: token, repo: "o/r", kind: TokenAppInstallation,
			setup: func(f *permFake) {
				f.status["/user"] = http.StatusForbidden
				f.body["/installation/repositories"] = `{"total_count":1,"repository_selection":"selected","repositories":[{"full_name":"o/other"}]}`
			},
			// Reads are still asked (a public repository may be readable); writes are missing.
			want: map[string]string{
				CapReadRepository: "granted/read_request_succeeded", CapWriteIssues: "missing/installation_excludes_repository",
				CapWritePullRequestComments: "missing/installation_excludes_repository",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newPermFake()
			if tc.setup != nil {
				tc.setup(f)
			}
			srv := httptest.NewServer(f)
			defer srv.Close()
			c := New(srv.URL, tc.token)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			got := c.CheckPermissions(ctx, tc.repo)
			if got.TokenKind != tc.kind {
				t.Fatalf("token kind %q, want %q", got.TokenKind, tc.kind)
			}
			if len(got.Capabilities) != len(Capabilities) {
				t.Fatalf("capabilities %v", got.Capabilities)
			}
			s := states(got)
			for name, want := range tc.want {
				if s[name] != want {
					t.Errorf("%s = %s, want %s (all %v)", name, s[name], want, s)
				}
			}
			for _, c := range got.Capabilities {
				if c.State == StateGranted && (c.Reason != ReasonReadSucceeded && c.Reason != ReasonClassicScope) {
					t.Errorf("granted without evidence: %v", c)
				}
			}
			if f.writes != 0 {
				t.Fatalf("the check wrote to GitHub: %v", f.requests)
			}
			if tc.kind == TokenClassic && got.Scopes == nil {
				t.Fatal("classic token without its scope list")
			}
			if tc.kind == TokenAppInstallation && got.Installation == nil {
				t.Fatal("installation token without its coverage")
			}
		})
	}
}

// The scopes are those GitHub lists, sorted and without repeats; an
// installation listing that names the repository says so.
func TestCheckPermissionsDetails(t *testing.T) {
	f := newPermFake()
	f.scopes = scopes("workflow, repo,repo, Bad Scope,<b>")
	srv := httptest.NewServer(f)
	defer srv.Close()
	got := New(srv.URL, "ghp_permissionchecktokenvalue000000").CheckPermissions(context.Background(), "o/r")
	if strings.Join(got.Scopes, " ") != "repo workflow" || got.Account != "octo" {
		t.Fatalf("scopes %v account %q", got.Scopes, got.Account)
	}

	f = newPermFake()
	f.status["/user"] = http.StatusForbidden
	f.body["/installation/repositories"] = `{"total_count":1,"repository_selection":"selected","repositories":[{"full_name":"o/r"}]}`
	srv2 := httptest.NewServer(f)
	defer srv2.Close()
	got = New(srv2.URL, "ghs_installationtokenvalue0000000000").CheckPermissions(context.Background(), "o/r")
	if got.Installation == nil || got.Installation.RepositorySelection != "selected" || got.Installation.TotalCount != 1 ||
		got.Installation.IncludesRepository == nil || !*got.Installation.IncludesRepository {
		t.Fatalf("installation %+v", got.Installation)
	}
}
