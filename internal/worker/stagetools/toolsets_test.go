package stagetools

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// fakeSpace is a space without processes: it answers what a test sets.
type fakeSpace struct {
	Commands
	offers space.Offers
}

func (f *fakeSpace) Offers() space.Offers { return f.offers }

func names(s Toolset) []string {
	var out []string
	for _, d := range s.Definitions() {
		out = append(out, d.Name)
	}
	return out
}

// The tool table of the stage guide names these tools: a renamed tool would
// leave the guide pointing at one the model does not have.
func TestToolsetsOfferTheGuidesTools(t *testing.T) {
	if got, want := names(NewReadSet(nil)), []string{"list_files", "read_file", "search"}; !slices.Equal(got, want) {
		t.Errorf("read set %v", got)
	}
	all := []string{"run", "output", "stop", "app_start", "database_start", "browser", "load", "write_file"}
	if got := names(NewCommandSet(&fakeSpace{offers: space.Offers{Browser: true, Database: true}})); !slices.Equal(got, all) {
		t.Errorf("command set %v", got)
	}
	guide, err := os.ReadFile(filepath.Join("..", "..", "..", "prompts", "guide", "common.md"))
	if err != nil {
		t.Fatal(err)
	}
	offered := append([]string{"record", "finish"}, append(names(NewReadSet(nil)), all...)...)
	for _, m := range regexp.MustCompile("`codeye_([a-z_]+)").FindAllStringSubmatch(string(guide), -1) {
		if !slices.Contains(offered, m[1]) {
			t.Errorf("the guide names codeye_%s, which no tool set offers", m[1])
		}
	}
	s, err := Serve(t.Context(), NewReadSet(nil), NewCommandSet(&fakeSpace{offers: space.Offers{Browser: true, Database: true}}))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

// A tool the node cannot serve is not in the list: the guide tells the model
// that a tool missing there cannot be used on this computer.
func TestCommandSetLeavesOutWhatTheNodeLacks(t *testing.T) {
	got := names(NewCommandSet(&fakeSpace{}))
	if slices.Contains(got, "browser") || slices.Contains(got, "database_start") || !slices.Contains(got, "run") {
		t.Errorf("%v", got)
	}
}

// The model is told what a command of this step may download. A node that is
// offline does not promise GitHub (TC-1857).
func TestRunSaysWhatMayBeDownloaded(t *testing.T) {
	for _, c := range []struct {
		offers space.Offers
		want   string
	}{
		{space.Offers{Packages: true, Public: true}, "the package registries, Playwright's browser downloads and GitHub"},
		{space.Offers{Packages: true}, "this node's own package registries"},
		{space.Offers{}, "no way to the internet"},
	} {
		about := ""
		for _, d := range NewCommandSet(&fakeSpace{offers: c.offers}).Definitions() {
			if d.Name == ToolRun {
				about = d.Description
			}
		}
		if !strings.Contains(about, c.want) || strings.Contains(about, "GitHub") != c.offers.Public {
			t.Errorf("%+v: %s", c.offers, about)
		}
	}
}

func TestCommandToolNamesOnlyCheckedPrograms(t *testing.T) {
	for _, p := range []*space.ProgramCheck{nil, {Found: []string{"psql"}, Missing: []string{"ffmpeg"}}, {Found: []string{"/private/node"}, Missing: []string{}}} {
		defs := NewCommandSet(&fakeSpace{offers: space.Offers{Programs: p}}).Definitions()
		for _, d := range defs {
			if d.Name != ToolRun {
				continue
			}
			if strings.Contains(d.Description, "/private") || strings.Contains(d.Description, "Found psql.") != p.Valid() || strings.Contains(d.Description, "Missing from PATH were ffmpeg.") != p.Valid() {
				t.Fatal(d.Description)
			}
		}
	}
}
