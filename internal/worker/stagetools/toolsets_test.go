package stagetools

import (
	"slices"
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
