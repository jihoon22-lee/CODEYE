package stages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// Spaces are the isolated spaces of one attempt: one command count, one set
// of outputs (*space.Attempt behind NodeSpaces).
type Spaces interface {
	Open(ctx context.Context, runner executor.Runner, stage space.Stage) (Space, error)
	Commands() []space.Command
	Connections() []space.Connection
	OutputDir() string
}

// Space is the open space of one conversation.
type Space interface {
	stagetools.Commands
	Close() executor.Result
}

// NodeSpaces are the spaces this node really opens.
func NodeSpaces(a *space.Attempt) Spaces { return nodeSpaces{a} }

type nodeSpaces struct{ *space.Attempt }

func (n nodeSpaces) Open(ctx context.Context, runner executor.Runner, stage space.Stage) (Space, error) {
	s, err := n.Attempt.Open(ctx, runner, stage)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// Bounds of what one attempt saves of its commands.
const (
	// maxSavedOutput is the largest saved output; a longer one keeps its
	// start and its end.
	maxSavedOutput = 4 << 20
	savedHead      = 1 << 20
	maxSavedTotal  = 64 << 20
	maxScreenBytes = 2 << 20
	maxScreens     = 60
	// maxChecked bounds how much of an output the numbers of a record are
	// looked for in: its start and its end.
	maxChecked = 8 << 20
)

// evidence is what the commands of an attempt left behind: what records may
// point at, and what is saved with the analysis.
type evidence struct {
	spaces    Spaces
	workspace string
	original  func(string) bool

	mu sync.Mutex
	// screens are the pictures by the name the model gave them, without an
	// extension.
	screens map[string]string
	saved   int64
	shots   int
}

func newEvidence(spaces Spaces, workspace string, original func(string) bool) *evidence {
	return &evidence{spaces: spaces, workspace: workspace, original: original, screens: map[string]string{}}
}

func (e *evidence) commands() []space.Command {
	if e.spaces == nil {
		return nil
	}
	return e.spaces.Commands()
}

func (e *evidence) command(id string) (space.Command, bool) {
	all := e.commands()
	if i := slices.IndexFunc(all, func(c space.Command) bool { return c.ID == id }); i >= 0 {
		return all[i], true
	}
	return space.Command{}, false
}

// world is what the rules of a record see of the attempt.
func (e *evidence) world(files guide.Files, findings map[string]stagedoc.Finding) guide.World {
	known := map[string]bool{}
	for id := range findings {
		known[id] = true
	}
	return guide.World{Files: files, Findings: known, Made: e.made, Screen: e.screen, Output: e.output,
		Command: func(id string) (guide.Command, bool) {
			c, ok := e.command(id)
			return guide.Command{ID: c.ID, Stage: c.Stage, Kind: string(c.Kind), Line: c.Command, NotStarted: c.State == space.StateNotStarted,
				Finished: c.Finished(), ExitCode: c.ExitCode, Ready: c.Ready}, ok
		}}
}

// made reports a file the analysis made in the working copy.
func (e *evidence) made(p string) bool {
	if e.workspace == "" || path.Clean(p) != p || !filepath.IsLocal(filepath.FromSlash(p)) || e.original(p) {
		return false
	}
	root, err := os.OpenRoot(e.workspace)
	if err != nil {
		return false
	}
	defer root.Close()
	info, err := root.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func screenName(s string) string {
	s = strings.ToLower(path.Base(strings.TrimSpace(s)))
	return strings.TrimSuffix(s, path.Ext(s))
}

func (e *evidence) screen(name string) bool { return e.screenFile(name) != "" }

// screenFile is the saved picture a record means: by the name the model gave
// it, by its file name, or by the number of the command that took it.
func (e *evidence) screenFile(name string) string {
	want := screenName(name)
	e.mu.Lock()
	file := e.screens[want]
	e.mu.Unlock()
	if file != "" || want == "" {
		return file
	}
	for _, c := range e.commands() {
		if c.Image != "" && (screenName(c.Image) == want || strings.EqualFold(c.ID, want)) {
			return c.Image
		}
	}
	return ""
}

// output is a command's output for a check of the numbers a record copies.
func (e *evidence) output(id string) string {
	c, ok := e.command(id)
	if !ok || c.Output == "" {
		return ""
	}
	b, _, err := readEnds(filepath.Join(e.spaces.OutputDir(), c.Output), maxChecked, maxChecked/2)
	if err != nil {
		return ""
	}
	return string(b)
}

// readEnds reads a file of at most limit bytes whole, and of a longer one
// the first head bytes and as much of its end as the limit leaves.
func readEnds(name string, limit, head int64) (b []byte, cut bool, err error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if info.Size() <= limit {
		b, err = io.ReadAll(io.LimitReader(f, limit))
		return b, false, err
	}
	first := make([]byte, head)
	if _, err := io.ReadFull(f, first); err != nil {
		return nil, false, err
	}
	mark := fmt.Appendf(nil, "\n... (%d bytes left out) ...\n", info.Size()-limit)
	last := make([]byte, limit-head-int64(len(mark)))
	if _, err := f.ReadAt(last, info.Size()-int64(len(last))); err != nil && err != io.EOF {
		return nil, false, err
	}
	return []byte(strings.ToValidUTF8(string(slices.Concat(first, mark, last)), "\uFFFD")), true, nil
}

// watched notes the names a conversation gives its pictures.
type watched struct {
	Space
	evidence *evidence
}

func (w watched) Browser(ctx context.Context, a space.BrowserAction) (space.Reply, error) {
	r, err := w.Space.Browser(ctx, a)
	if err == nil && r.Command.Image != "" && a.Name != "" {
		w.evidence.mu.Lock()
		w.evidence.screens[screenName(a.Name)] = r.Command.Image
		w.evidence.mu.Unlock()
	}
	return r, err
}

// save copies what the commands from one number on left behind below dir and
// returns their records, each with the conversation turn reports for it. The
// same content is saved once.
func (e *evidence) save(dir string, from int, turn func(n int) int) ([]stagedoc.Command, []analysis.ArtifactFile, error) {
	all := e.commands()
	if from >= len(all) {
		return nil, nil, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	var out []stagedoc.Command
	var files []analysis.ArtifactFile
	kept := map[string]bool{}
	keep := func(name, media string, b []byte) (string, error) {
		sum := sha256.Sum256(b)
		digest := hex.EncodeToString(sum[:])
		if kept[digest] {
			return digest, nil
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return "", err
		}
		kept[digest] = true
		files = append(files, analysis.ArtifactFile{Path: p, Role: "other", MediaType: media})
		return digest, nil
	}
	for i := from; i < len(all); i++ {
		c := all[i]
		d := stagedoc.Command{ID: c.ID, Conversation: turn(i), Kind: string(c.Kind), Purpose: c.Purpose, Command: c.Command, State: string(c.State),
			StartedAt: c.StartedAt, EndedAt: c.EndedAt, ExitCode: c.ExitCode, Signal: c.Signal, ReadyURL: c.ReadyURL, Ready: c.Ready}
		if c.Output != "" && c.OutputBytes > 0 {
			o := &stagedoc.Output{Bytes: c.OutputBytes, Cut: c.OutputDropped > 0}
			b, cut, err := readEnds(filepath.Join(e.spaces.OutputDir(), c.Output), maxSavedOutput, savedHead)
			switch {
			case err != nil || len(b) == 0:
				o.NotSaved = stagedoc.NotSavedRead
			case e.saved+int64(len(b)) > maxSavedTotal:
				o.NotSaved = stagedoc.NotSavedCount
			default:
				digest, err := keep(c.ID+".txt", stagedoc.MediaOutput, b)
				if err != nil {
					return nil, nil, err
				}
				o.SHA256, o.SavedBytes, o.Cut = digest, int64(len(b)), o.Cut || cut
				e.saved += int64(len(b))
			}
			d.Output = o
		}
		if c.Image != "" {
			s := &stagedoc.Screen{Name: e.nameOf(c.Image)}
			info, err := os.Stat(filepath.Join(e.spaces.OutputDir(), c.Image))
			switch {
			case err != nil || !info.Mode().IsRegular() || info.Size() == 0:
				s.NotSaved = stagedoc.NotSavedRead
			case info.Size() > maxScreenBytes:
				s.Bytes, s.NotSaved = info.Size(), stagedoc.NotSavedSize
			case e.shots >= maxScreens:
				s.Bytes, s.NotSaved = info.Size(), stagedoc.NotSavedCount
			default:
				b, err := os.ReadFile(filepath.Join(e.spaces.OutputDir(), c.Image))
				if err != nil {
					return nil, nil, err
				}
				digest, err := keep(c.ID+".png", stagedoc.MediaScreen, b)
				if err != nil {
					return nil, nil, err
				}
				s.SHA256, s.Bytes = digest, int64(len(b))
				e.shots++
			}
			d.Screen = s
		}
		out = append(out, d)
	}
	return out, files, nil
}

// nameOf is the name a picture goes by: the one the model gave it, or its
// file's.
func (e *evidence) nameOf(file string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var names []string
	for name, f := range e.screens {
		if f == file {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return screenName(file)
	}
	return slices.Min(names)
}
