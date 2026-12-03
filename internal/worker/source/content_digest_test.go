package source

import (
	"testing"
	"time"
)

// The content digest leaves out the acquisition times and nothing else
// (A97): two acquisitions of the same content are equal, any change in
// what was acquired is not.
func TestContentDigestIgnoresOnlyAcquisitionTimes(t *testing.T) {
	size := int64(3)
	base := func() Manifest {
		return Manifest{SchemaVersion: "0.1", Kind: "git", Consistency: "git_commit", SourceSHA: "0123456789abcdef0123456789abcdef01234567", SourceBranch: "main",
			RequestedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), FixedAt: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC),
			Entries:     []Entry{{Path: "a.go", Kind: "file", Size: &size, SHA256: "aa", Mode: 0o644}},
			Limitations: []string{}}
	}
	d0, err := ContentDigest(base())
	if err != nil {
		t.Fatal(err)
	}
	later := base()
	later.RequestedAt, later.FixedAt = later.RequestedAt.Add(24*time.Hour), later.FixedAt.Add(24*time.Hour)
	if d, _ := ContentDigest(later); d != d0 {
		t.Fatal("acquisition times must not change the content digest")
	}
	for name, change := range map[string]func(m *Manifest){
		"commit":     func(m *Manifest) { m.SourceSHA = "1123456789abcdef0123456789abcdef01234567" },
		"branch":     func(m *Manifest) { m.SourceBranch = "release" },
		"content":    func(m *Manifest) { m.Entries[0].SHA256 = "bb" },
		"mode":       func(m *Manifest) { m.Entries[0].Mode = 0o755 },
		"path":       func(m *Manifest) { m.Entries[0].Path = "b.go" },
		"excluded":   func(m *Manifest) { m.Entries[0].ExcludedReason = "too_large" },
		"limitation": func(m *Manifest) { m.Limitations = []string{"lfs_objects_not_acquired"} },
	} {
		m := base()
		change(&m)
		if d, _ := ContentDigest(m); d == d0 {
			t.Errorf("%s does not change the content digest", name)
		}
	}
}
