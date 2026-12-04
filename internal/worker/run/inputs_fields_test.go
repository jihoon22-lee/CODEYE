package run

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// Every job field is decided for the analysis input key (A97): a new field
// fails here until jobFields says whether it counts.
func TestJobFieldsDecided(t *testing.T) {
	typ := reflect.TypeFor[workerproto.Job]()
	seen := map[string]bool{}
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		seen[name] = true
		if jobFields[name] == "" {
			t.Errorf("Job.%s is not decided for the analysis input key", name)
		}
	}
	for name := range jobFields {
		if !seen[name] {
			t.Errorf("Job has no field %s any more", name)
		}
	}
}

// The per-attempt fields do not count; a kept field does.
func TestJobInputsZeroPerAttemptFields(t *testing.T) {
	env := json.RawMessage(`{"worker_build":"x"}`)
	job := func(attempt string, epoch int64, version int64, protected []string, branch string) *workerproto.Job {
		return &workerproto.Job{Header: workerproto.Header{Type: "job", ID: attempt}, Attempt: workerproto.AttemptRef{ID: attempt, RunID: "r" + attempt, Epoch: epoch},
			Profile: "deep-review", Resources: json.RawMessage(`{"cpu":1}`), RunVersion: version,
			Source: workerproto.JobSource{Kind: "git", RepositoryURL: "https://git.example/r", Branch: branch, ProtectedDirs: protected}}
	}
	a, err := environmentDigest(env, job("a", 1, 3, nil, "main"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := environmentDigest(env, job("b", 2, 9, []string{"/state"}, "main"), nil); b != a {
		t.Fatal("per-attempt fields entered the digest")
	}
	if c, _ := environmentDigest(env, job("a", 1, 3, nil, "release"), nil); c == a {
		t.Fatal("the branch must enter the digest")
	}
}
