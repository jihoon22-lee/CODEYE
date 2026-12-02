package httpapi

import (
	"context"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// GET /setup?include=project_languages names the languages of the latest
// published report of each project the signed-in user may read, and nothing
// of projects they may not read (another user, an administrator who is not
// a member). Without the parameter the field is absent; with no report it is
// empty. Skips (NOT executed) without CODEYE_TEST_DATABASE_URL.
func TestSetupProjectLanguagesFollowAccess(t *testing.T) {
	e := newEnv(t)
	run := e.drive(nil, driveOpts{taskStatus: "succeeded"})
	e.publishRun(run)
	owner := run.f.user
	viewer, stranger := e.newUser(), e.newUser()
	admin := e.login(e.newAdminAccount("languages-admin"))
	if err := e.store.SetMember(context.Background(), owner.id, run.f.projectID, viewer.id, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	languages := func(u user) []any {
		t.Helper()
		v := e.do("GET", "/api/v1/setup?include=project_languages", nil, u.o()).want(t, 200, "")
		got, ok := v.body["project_languages"].([]any)
		if !ok {
			t.Fatalf("no project_languages array: %s", v.raw)
		}
		return got
	}
	// The go vet run's report names its analyzer group (go).
	for _, u := range []user{owner, viewer} {
		if got := languages(u); len(got) != 1 || got[0] != "go" {
			t.Fatalf("languages of a member: %v", got)
		}
	}
	for _, u := range []user{stranger, admin} {
		if got := languages(u); len(got) != 0 {
			t.Fatalf("languages leaked to a non-member: %v", got)
		}
	}
	if v := e.do("GET", "/api/v1/setup", nil, owner.o()).want(t, 200, ""); v.body["project_languages"] != nil {
		t.Fatalf("project_languages without the parameter: %s", v.raw)
	}
	e.do("GET", "/api/v1/setup?include=everything", nil, owner.o()).want(t, 400, "INVALID_REQUEST")
	// An archived project no longer counts.
	if _, err := e.store.SetProjectArchived(context.Background(), owner.id, run.f.projectID, true); err != nil {
		t.Fatal(err)
	}
	if got := languages(owner); len(got) != 0 {
		t.Fatalf("languages of an archived project: %v", got)
	}
}
