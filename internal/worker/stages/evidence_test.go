package stages

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// fakeSpaces stands in for a node's isolated spaces: a command answers with
// the output its line is listed with and starts no process.
type fakeSpaces struct {
	dir      string
	refuse   error
	answers  map[string]string
	code     map[string]int
	opened   []space.Stage
	closed   int
	commands []space.Command
	// asked are the addresses the package gateway was asked for.
	asked  []space.Connection
	status executor.Status
	onRun  func(line string)
	// blind: the node has no browser.
	blind bool
}

func newFakeSpaces(t *testing.T) *fakeSpaces {
	return &fakeSpaces{dir: t.TempDir(), answers: map[string]string{}, code: map[string]int{}}
}

func (f *fakeSpaces) Open(_ context.Context, _ executor.Runner, s space.Stage) (Space, error) {
	if f.refuse != nil {
		return nil, f.refuse
	}
	f.opened = append(f.opened, s)
	return &fakeSpace{f: f, stage: s}, nil
}
func (f *fakeSpaces) Commands() []space.Command       { return append([]space.Command(nil), f.commands...) }
func (f *fakeSpaces) Connections() []space.Connection { return slices.Clone(f.asked) }
func (f *fakeSpaces) OutputDir() string               { return f.dir }

type fakeSpace struct {
	f     *fakeSpaces
	stage space.Stage
}

func (s *fakeSpace) add(kind space.Kind, line, purpose, output string, change func(*space.Command)) space.Reply {
	now := time.Now()
	c := space.Command{ID: fmt.Sprintf("C%d", len(s.f.commands)+1), Stage: s.stage.ID, Kind: kind, Purpose: purpose, Command: line, State: space.StateExited, StartedAt: now, EndedAt: &now, OutputBytes: int64(len(output))}
	code := s.f.code[line]
	c.ExitCode = &code
	if output != "" {
		c.Output = c.ID + ".log"
		if err := os.WriteFile(filepath.Join(s.f.dir, c.Output), []byte(output), 0o600); err != nil {
			panic(err)
		}
	}
	if change != nil {
		change(&c)
	}
	s.f.commands = append(s.f.commands, c)
	return space.Reply{Command: c, Output: output}
}

func (s *fakeSpace) Offers() space.Offers {
	return space.Offers{Browser: !s.f.blind, Packages: s.stage.Packages, Programs: &space.ProgramCheck{Found: []string{"python3"}, Missing: []string{"ffmpeg"}}}
}
func (s *fakeSpace) Run(_ context.Context, line, purpose string) (space.Reply, error) {
	if s.f.onRun != nil {
		s.f.onRun(line)
	}
	return s.add(space.KindShell, line, purpose, s.f.answers[line], nil), nil
}
func (s *fakeSpace) Output(context.Context, string, time.Duration) (space.Reply, error) {
	return space.Reply{}, &space.Refusal{Code: space.RefuseNoCommand}
}
func (s *fakeSpace) Stop(context.Context, string) (space.Reply, error) {
	return space.Reply{}, &space.Refusal{Code: space.RefuseNoCommand}
}
func (s *fakeSpace) StartApp(_ context.Context, line, url string) (space.Reply, error) {
	return s.add(space.KindApp, line, "", "listening\n", func(c *space.Command) {
		c.State, c.ExitCode, c.EndedAt, c.ReadyURL, c.Ready = space.StateRunning, nil, nil, url, true
	}), nil
}
func (s *fakeSpace) StartDatabase(context.Context) (space.Reply, error) {
	return space.Reply{}, &space.Refusal{Code: space.RefuseNoDatabase}
}
func (s *fakeSpace) Browser(_ context.Context, a space.BrowserAction) (space.Reply, error) {
	r := s.add(space.KindBrowser, a.Action, "", "the page\n", nil)
	if a.Action == "screenshot" {
		// Like the space's own: the name asked for, with a number when taken.
		name := cmp.Or(strings.TrimSuffix(a.Name, ".png"), "screen")
		file := name + ".png"
		for n := 2; slices.ContainsFunc(s.f.commands, func(c space.Command) bool { return c.Image == file }); n++ {
			file = fmt.Sprintf("%s-%d.png", name, n)
		}
		if err := os.WriteFile(filepath.Join(s.f.dir, file), []byte("\x89PNG "+a.Name), 0o600); err != nil {
			return space.Reply{}, err
		}
		s.f.commands[len(s.f.commands)-1].Image = file
		r.Command.Image, r.Image, r.Output = file, []byte("\x89PNG "+a.Name), "saved "+file+"\n"+r.Output
	}
	return r, nil
}
func (s *fakeSpace) Load(_ context.Context, r space.LoadRequest) (space.Reply, error) {
	return s.add(space.KindLoad, r.URL, "", s.f.answers[r.URL], nil), nil
}
func (s *fakeSpace) WriteFile(context.Context, string, string) error {
	return errors.New("not served by the stand-in")
}
func (s *fakeSpace) Close() executor.Result {
	s.f.closed++
	for i := range s.f.commands {
		if s.f.commands[i].State == space.StateRunning {
			s.f.commands[i].State = space.StateSpaceEnded
		}
	}
	code := 0
	status := s.f.status
	if status == "" {
		status = executor.StatusExited
	}
	return executor.Result{Status: status, ExitCode: &code, Cleanup: executor.CleanupConfirmed}
}

// TC-1706: a record may cite only what the commands really left: a numbered
// command, a file made in the working copy, a picture that was saved.
func TestEvidenceOfARecord(t *testing.T) {
	f := newFakeSpaces(t)
	work := t.TempDir()
	for _, p := range []string{"app.py", "tests/test_new.py"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(work, p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, p), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e := newEvidence(f, work, func(p string) bool { return p == "app.py" })
	f.answers["pytest"] = "12 passed\n"
	inner, _ := f.Open(context.Background(), nil, space.Stage{ID: "test"})
	s := watched{inner, e}
	_, _ = s.Run(context.Background(), "pytest", "run the tests")
	_, _ = s.StartApp(context.Background(), "serve", "http://127.0.0.1:1/")
	if _, err := s.Browser(context.Background(), space.BrowserAction{Action: "screenshot", Name: "Orders-After"}); err != nil {
		t.Fatal(err)
	}
	w := e.world(nil, map[string]stagedoc.Finding{"F1": {}})
	c, ok := w.Command("C1")
	if !ok || !c.Finished || c.Line != "pytest" || c.Stage != "test" || w.Output("C1") != "12 passed\n" || !w.Findings["F1"] {
		t.Errorf("%+v %v", c, ok)
	}
	if c, _ := w.Command("C2"); c.Finished || !c.Ready {
		t.Errorf("an app that answered is ready, not finished: %+v", c)
	}
	if _, ok := w.Command("C9"); ok || w.Output("C9") != "" {
		t.Error("an unknown number")
	}
	for name, want := range map[string]string{"orders-after": "Orders-After", "orders-after.png": "Orders-After", "C3": "Orders-After", "C3.png": "Orders-After", "orders": "", "": ""} {
		if got := w.Screen(name); got != want {
			t.Errorf("screen %q: %q", name, got)
		}
	}
	for p, want := range map[string]bool{"tests/test_new.py": true, "app.py": false, "tests": false, "../x": false, "gone.py": false} {
		if w.Made(p) != want {
			t.Errorf("made %q: %v", p, !want)
		}
	}
}

// TC-1820: a name given again means the picture taken last, and a record
// keeps the name of its picture's file: what an earlier conversation, or an
// earlier check, recorded goes on meaning the picture it saw.
func TestPicturesOfOneNameStayApart(t *testing.T) {
	f := newFakeSpaces(t)
	e := newEvidence(f, "", func(string) bool { return true })
	inner, _ := f.Open(context.Background(), nil, space.Stage{ID: "app"})
	s := watched{inner, e}
	var kept []string
	for _, name := range []string{"orders", "Orders.png", "orders-2"} {
		if _, err := s.Browser(context.Background(), space.BrowserAction{Action: "screenshot", Name: name}); err != nil {
			t.Fatal(err)
		}
		kept = append(kept, e.screen(name), e.screen(strings.TrimSuffix(name, ".png")+".png"))
	}
	if want := []string{"orders", "orders", "Orders", "Orders", "orders-2", "orders-2"}; !slices.Equal(kept, want) {
		t.Errorf("kept as %q", kept)
	}
	if got := e.screen("orders"); got != "Orders" {
		t.Errorf("the name means %q now", got)
	}
	saved, _, err := e.save(filepath.Join(t.TempDir(), "saved"), 0, func(int) int { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range saved {
		if c.Screen.Name != kept[2*i] {
			t.Errorf("%s is saved as %q", c.ID, c.Screen.Name)
		}
	}
}

// TC-1707: the outputs and pictures of a stage are saved once each, within
// the bounds of one analysis, and what was left out is marked.
func TestSavedEvidence(t *testing.T) {
	f := newFakeSpaces(t)
	e := newEvidence(f, "", func(string) bool { return true })
	f.answers["earlier"] = "earlier\n"
	f.answers["short"], f.answers["again"] = "same\n", "same\n"
	f.answers["long"] = "start\n" + strings.Repeat("0123456789abcdef", (maxSavedOutput>>4)+100) + "\nend\n"
	inner, _ := f.Open(context.Background(), nil, space.Stage{ID: "app"})
	s := watched{inner, e}
	for _, line := range []string{"earlier", "short", "again", "long", "quiet"} {
		_, _ = s.Run(context.Background(), line, "")
	}
	for i := range maxScreens + 1 {
		_, _ = s.Browser(context.Background(), space.BrowserAction{Action: "screenshot", Name: fmt.Sprintf("s%d", i)})
	}
	e.shots = 1
	dir := filepath.Join(t.TempDir(), "saved")
	got, files, err := e.save(dir, 1, func(n int) int { return 1 + n/3 })
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ID != "C2" || got[0].Conversation != 1 || got[2].Conversation != 2 || got[0].Output.SHA256 != got[1].Output.SHA256 || got[3].Output != nil {
		t.Errorf("%+v", got[:4])
	}
	long := got[2].Output
	b, err := os.ReadFile(filepath.Join(dir, "C4.txt"))
	if err != nil || !long.Cut || long.Bytes <= long.SavedBytes || int64(len(b)) != long.SavedBytes || len(b) > maxSavedOutput ||
		!bytes.HasPrefix(b, []byte("start\n")) || !bytes.HasSuffix(b, []byte("\nend\n")) || !bytes.Contains(b, []byte("bytes left out")) {
		t.Errorf("%+v %v", long, err)
	}
	last := got[len(got)-1].Screen
	if got[4].Screen.Name != "s0" || got[4].Screen.SHA256 == "" || last.NotSaved != stagedoc.NotSavedCount || last.SHA256 != "" {
		t.Errorf("%+v %+v", got[4].Screen, last)
	}
	pictures := 0
	for _, a := range files {
		if a.MediaType == stagedoc.MediaScreen {
			pictures++
		}
	}
	if pictures != maxScreens-1 {
		t.Errorf("%d pictures", pictures)
	}
	if again, _, err := e.save(dir, len(f.commands), nil); err != nil || again != nil {
		t.Error("a stage without a command saves nothing")
	}
}
