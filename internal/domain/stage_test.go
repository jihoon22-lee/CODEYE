package domain

import (
	"slices"
	"testing"
)

func TestStageValid(t *testing.T) {
	for _, s := range TaskStages {
		if !s.Valid() {
			t.Fatalf("%q must be valid", s)
		}
	}
	if len(TaskStages) != 13 {
		t.Fatalf("task stages = %d", len(TaskStages))
	}
	for _, s := range ReviewStages {
		if !slices.Contains(TaskStages, s) {
			t.Fatalf("%q is no task stage", s)
		}
	}
	if len(ReviewStages) != 6 {
		t.Fatalf("review stages = %d", len(ReviewStages))
	}
	for _, s := range []Stage{"", "source", "report", "Environment", "code-review"} {
		if s.Valid() {
			t.Fatalf("%q must be invalid", s)
		}
	}
}

// The staged analysis is a run like any other (TC-1690), one of a pull
// request too (TC-1758). The runs of pull requests the platform makes by
// itself have a profile of their own (TC-1771).
func TestStagesProfile(t *testing.T) {
	r := RunRequest{Profile: ProfileStages, SourcePolicy: "latest_at_acquire", Scope: Scope{Kind: "full"}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	r.Scope = Scope{Kind: "paths", Paths: []string{"src"}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	r.PullRequest = &PullRequestRef{Number: 3}
	for _, r.Profile = range Profiles {
		if err := r.Validate(); err != nil {
			t.Fatalf("%s: %v", r.Profile, err)
		}
	}
	if !slices.Contains(Profiles, PullRequestProfile) {
		t.Fatalf("%q is no profile", PullRequestProfile)
	}
	r.Profile, r.PullRequest = "stage", nil
	if r.Validate() == nil {
		t.Fatal("an unknown profile was accepted")
	}
}
