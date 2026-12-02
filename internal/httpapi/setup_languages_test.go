package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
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

// languagesDown fails the language lookup only, as a database error would.
type languagesDown struct{ *postgres.Store }

func (languagesDown) ProjectLanguages(context.Context, string) ([]string, error) {
	return nil, errors.New("database unavailable")
}

// A failed language lookup leaves the field out (the tools screen then shows
// every group in the fixed order) and never fails the setup answer.
func TestSetupWithoutLanguagesWhenTheLookupFails(t *testing.T) {
	e := newEnv(t)
	u := e.newUser()
	srv, hs := e.extraServer(StreamConfig{}, languagesDown{Store: e.store})
	defer func() { srv.StopStreams(); hs.Close() }()
	get := func(path string) map[string]any {
		t.Helper()
		req, err := http.NewRequest("GET", hs.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = strings.TrimPrefix(hs.URL, "http://")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: u.cookie})
		res, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body map[string]any
		if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&body) != nil {
			t.Fatalf("%s: status %d", path, res.StatusCode)
		}
		return body
	}
	with, without := get("/api/v1/setup?include=project_languages"), get("/api/v1/setup")
	if _, ok := with["project_languages"]; ok {
		t.Fatalf("project_languages after a failed lookup: %v", with["project_languages"])
	}
	if len(with) != len(without) {
		t.Fatalf("the answer lost more than the languages: %d fields, %d without the parameter", len(with), len(without))
	}
}
