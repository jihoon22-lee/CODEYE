package instance

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TC-1884: Saved runs once, while the changed file is in place. When it
// fails the previous file comes back byte for byte. A refused edit and one
// that leaves the values as they are never run it.
func TestConfigEditStaysOnlyWhenSavedSucceeds(t *testing.T) {
	dir := t.TempDir()
	path, oldGo, newGo := filepath.Join(dir, "config.json"), filepath.Join(dir, "old-go"), filepath.Join(dir, "new-go")
	// The operator's own spacing and key order, which an edit rewrites.
	original := `{"schema_version": "0.1",   "agent": {"go":` + q(oldGo) + `, "auto_detect" : true},` + "\n" + `"state_dir":` + q(filepath.Join(dir, "state")) + `}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	text := func() string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	noRow := errors.New("no audit row")
	var seen []string
	edit := func(goPath string, result error) error {
		_, err := EditFile(path, tools, ConfigEdit{RuntimePaths: map[string]string{"go": goPath}, Saved: func() error {
			seen = append(seen, text())
			return result
		}})
		return err
	}

	var unrecorded *UnrecordedError
	if err := edit(newGo, noRow); !errors.As(err, &unrecorded) || unrecorded.Undo != nil || !errors.Is(err, noRow) {
		t.Fatalf("an unrecorded edit = %v", err)
	}
	if len(seen) != 1 || !strings.Contains(seen[0], "new-go") || text() != original {
		t.Fatalf("Saved saw %q; the file is now %s", seen, text())
	}
	if err := edit("relative/go", noRow); err == nil || errors.As(err, &unrecorded) || text() != original {
		t.Fatalf("a refused edit = %v, the file is now %s", err, text())
	}
	if err := edit(oldGo, noRow); err != nil || len(seen) != 1 {
		t.Fatalf("an edit that changes nothing = %v, recorded %d times", err, len(seen))
	}
	if err := edit(newGo, nil); err != nil || len(seen) != 2 || !strings.Contains(text(), "new-go") {
		t.Fatalf("a recorded edit = %v, recorded %d times, the file is now %s", err, len(seen), text())
	}

	// A file that cannot be put back is reported: the change stayed.
	_, err := EditFile(path, tools, ConfigEdit{RuntimePaths: map[string]string{"go": ""}, Saved: func() error {
		if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
			t.Error(err)
		}
		return noRow
	}})
	if !errors.As(err, &unrecorded) || unrecorded.Undo == nil || !errors.Is(err, noRow) {
		t.Fatalf("an edit that could not be undone = %v", err)
	}
}
