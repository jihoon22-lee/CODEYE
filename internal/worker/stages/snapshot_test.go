package stages

import "testing"

// TC-1703: a location is checked against the project as it was received, by
// the lines a file has, also in a file the read tools keep from the model.
func TestPlacesOfTheSnapshot(t *testing.T) {
	f := newPlaces(testSnapshot(t, map[string]string{
		"app/config.py": "import os\nregion = \"kr\"\n", "deploy/id": "first\nlast", "app/logo.png": "\x89PNG\x00\x01", "empty": "",
	}))
	for p, want := range map[string]int{"app/config.py": 2, "deploy/id": 2, "empty": 0} {
		if n, ok := f.Lines(p); !ok || n != want {
			t.Errorf("%s has %d lines, want %d", p, n, want)
		}
	}
	for range 2 {
		if _, ok := f.Lines("app/logo.png"); ok {
			t.Error("a picture has no lines")
		}
	}
	if _, ok := f.Lines("nowhere.py"); ok || !f.Dir("app") || !f.Dir(".") || f.Dir("lib") || !f.original("empty") || f.original("app") {
		t.Error("a directory is one that holds files, and only files are the project's own")
	}
	if sha, ok := f.sha("deploy/id"); !ok || len(sha) != 64 || len(f.paths()) != 4 {
		t.Error("a file has its content hash")
	}
}
