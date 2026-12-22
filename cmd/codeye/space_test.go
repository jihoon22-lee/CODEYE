package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// The executable is the init of its own spaces. The two commands a space
// uses are not for a user, so the help does not name them (TC-1660).
func TestTheExecutableOpensASpaceWithItself(t *testing.T) {
	var out, stderr bytes.Buffer
	if run(context.Background(), []string{"help"}, &out, &stderr) != 0 || strings.Contains(out.String(), space.InitCommand) || strings.Contains(out.String(), "\n  "+space.LoadCommand+" ") {
		t.Error("the help names a command of the space")
	}
	if code := run(context.Background(), []string{space.InitCommand}, &out, &stderr); code != 2 {
		t.Errorf("without the worker: %d", code)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	switch a := space.Probe(t.Context(), exe); a.Reason {
	case "":
		if !a.Available {
			t.Errorf("%+v", a)
		}
	case space.ReasonUnsupportedOS, space.ReasonNamespaceDenied, space.ReasonMountDenied, space.ReasonProcDenied:
		t.Skipf("no isolated space on this host: %s (%s)", a.Reason, a.Detail)
	default:
		t.Errorf("%+v", a)
	}
}
