package stages

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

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

// TC-1870, TC-1872: a stage without commands finds a line of a document of
// several megabytes, reads the lines around it, and a record may cite them.
func TestLargeDocumentIsReadAndCited(t *testing.T) {
	const promise = "주문을 취소하면 재고가 돌아온다"
	var manual strings.Builder
	for n := 1; n <= 60000; n++ {
		line := fmt.Sprintf("%d번째 줄은 화면 하나를 어떻게 쓰는지 길게 설명한다", n)
		if n == 55000 {
			line = promise
		}
		manual.WriteString(line + "\n")
	}
	if manual.Len() < 4<<20 {
		t.Fatalf("the document has %d bytes", manual.Len())
	}
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		if tools := c.tools(); slices.Contains(tools, "run") {
			c.model.t.Errorf("the stage has commands: %v", tools)
		}
		if text := c.use("search", object{"pattern": promise}); !strings.Contains(text, "docs/manual.md\n  55000: "+promise+"\n") {
			c.model.t.Errorf("found %.200q", text)
		}
		if text := c.use("read_file", object{"path": "docs/manual.md", "start_line": 54999, "end_line": 55001}); !strings.Contains(text, "\n55000| "+promise+"\n55001| 55001번째 줄") {
			c.model.t.Errorf("read %.200q", text)
		}
		c.record("files", object{"path": "docs/manual.md", "result": "read", "note": "화면마다 쓰는 법"})
		c.record("promises", object{"id": "cancel-restores-stock", "kind": "feature", "text": promise, "location": "docs/manual.md:55000-55001"})
		return c.finish("done", "", "")
	})
	r.project(map[string]string{"app/main.py": "x = 1\n", "docs/manual.md": manual.String()})
	r.run(stageTask("documents"))
	if p := r.parts["documents"]; p.Status != "done" || len(p.Lists["promises"]) != 1 || p.Lists["promises"][0]["location"] != "docs/manual.md:55000-55001" {
		t.Errorf("%s, %s: %v", p.Status, p.Reason, p.Lists)
	}
}
