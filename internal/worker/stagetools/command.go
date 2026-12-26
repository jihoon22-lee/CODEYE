package stagetools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// The command tools' names.
const (
	ToolRun           = "run"
	ToolOutput        = "output"
	ToolStop          = "stop"
	ToolAppStart      = "app_start"
	ToolDatabaseStart = "database_start"
	ToolBrowser       = "browser"
	ToolLoad          = "load"
	ToolWriteFile     = "write_file"
)

// Commands is what the command tools need of a stage's isolated space
// (*space.Space). A method answers within the space's own waits, whatever
// the command does; what goes on is read by its number.
type Commands interface {
	Offers() space.Offers
	// Run starts one shell command and waits for it.
	Run(ctx context.Context, command, purpose string) (space.Reply, error)
	// Output reads on; it waits for the command up to wait.
	Output(ctx context.Context, id string, wait time.Duration) (space.Reply, error)
	Stop(ctx context.Context, id string) (space.Reply, error)
	// StartApp starts a command that keeps running and waits until readyURL
	// answers.
	StartApp(ctx context.Context, command, readyURL string) (space.Reply, error)
	// StartDatabase starts a PostgreSQL; the reply's record has its URL.
	StartDatabase(ctx context.Context) (space.Reply, error)
	Browser(ctx context.Context, action space.BrowserAction) (space.Reply, error)
	Load(ctx context.Context, request space.LoadRequest) (space.Reply, error)
	// WriteFile makes a file in the working copy, or replaces one this
	// analysis made.
	WriteFile(ctx context.Context, path, content string) error
}

// commandSet runs commands in the stage's isolated space.
type commandSet struct{ space Commands }

// NewCommandSet offers the tools of a stage that may run commands: run,
// output, stop, app_start, load and write_file, and browser and
// database_start where the node has them (space.Offers).
func NewCommandSet(c Commands) Toolset { return &commandSet{space: c} }

func (c *commandSet) Definitions() []Definition {
	offers := c.space.Offers()
	id := str("The command's number, for example C3.")
	packages := "There is no way to the internet in this step: a command that downloads something fails."
	switch {
	case offers.Public:
		packages = "In this step commands reach the package registries, Playwright's browser downloads and GitHub through the proxy set in the environment; nothing else of the internet is there."
	case offers.Packages:
		packages = "In this step package managers reach this node's own package registries through the proxy set in the environment; nothing else is there."
	}
	if p := offers.Programs; p.Valid() {
		packages += " Executable files checked on this space's initial PATH (startup and versions untested)."
		if len(p.Found) > 0 {
			packages += " Found " + strings.Join(p.Found, ", ") + "."
		}
		if len(p.Missing) > 0 {
			packages += " Missing from PATH were " + strings.Join(p.Missing, ", ") + "."
		}
	}
	defs := []Definition{
		{Name: ToolRun, Description: "Run one shell command in the working copy of the project (/work) and return its number, exit code and output. " +
			"Files, installed packages and the home directory stay for the next commands; each command starts in /work with a fresh shell. " +
			"A command that is not done after 2 minutes goes on: read on with output. A long output is cut in the middle; the whole of it is in /run/codeye/commands/NUMBER.log. " +
			"Use app_start for a server. " + packages,
			InputSchema: object([]string{"command", "purpose"}, props{
				"command": str("The command line, as bash takes it."),
				"purpose": str("What this command is to show, in a few words. It is kept with the result."),
			})},
		{Name: ToolOutput, Description: "Read what a command has printed since the last read. With wait_seconds, wait for its end first.", InputSchema: object([]string{"id"}, props{
			"id":           id,
			"wait_seconds": integer(0, 0, "How long to wait for the command to end, 110 at most. 0 or absent: read at once."),
		})},
		{Name: ToolStop, Description: "Stop a running command, app or database and everything it started.", InputSchema: object([]string{"id"}, props{"id": id})},
		{Name: ToolAppStart, Description: "Start an app that keeps running and wait until it answers, for at most 90 seconds. Commands, browser and load reach it on 127.0.0.1. It runs until stop or the end of this step.",
			InputSchema: object([]string{"command", "ready_url"}, props{
				"command":   str("The command line that keeps running in the foreground."),
				"ready_url": str("A URL of the app on 127.0.0.1 that answers once it is ready, for example http://127.0.0.1:3000/."),
			})},
	}
	if offers.Database {
		defs = append(defs, Definition{Name: ToolDatabaseStart, Description: "Start a PostgreSQL database for the app and return its URL and whether it is empty. It has no password and is gone after this stage. psql is in the PATH.",
			InputSchema: object(nil, props{})})
	}
	if offers.Browser {
		defs = append(defs, Definition{Name: ToolBrowser, Description: "Use the app in a real browser, one step per call. Every step returns a number, the page's text and a numbered list of its controls, and the console errors and failed requests since the step before. " +
			"Only pages of an app on 127.0.0.1 open.",
			InputSchema: object([]string{"action"}, props{
				"action": choice("open a page; look at it again; click, type into or select an option of a control; press a key; save a screenshot; list all errors since the page was opened; go back; reload; resize the page; reset cookies and storage.",
					"open", "look", "click", "type", "select", "press", "screenshot", "errors", "back", "reload", "resize", "reset"),
				"url":    str("open: the page, for example http://127.0.0.1:3000/."),
				"ref":    integer(1, 0, "click, type, select: the control's number in the last list."),
				"times":  integer(1, 10, "click: how often, without a pause, for example 2 for a double click on a submit button."),
				"text":   str("type: the text that replaces what is in the field; for a file field the path of a file in the working copy, for a date 2026-01-31. select: the option's label or value."),
				"key":    str("press: the key, for example Enter, Tab or Escape."),
				"name":   str("screenshot: the picture's file name, for example orders-after-double-click."),
				"width":  integer(200, 4096, "resize: the page's width in pixels, for example 390 for a phone."),
				"height": integer(200, 4096, "resize: the page's height in pixels."),
			})})
	}
	return append(defs,
		Definition{Name: ToolLoad, Description: "Send many requests to the app and measure it. Returns a number and JSON: requests, failures (no answer or HTTP 5xx), by_status, requests_per_second, p50_ms, p95_ms, p99_ms.", InputSchema: object([]string{"url"}, props{
			"url":         str("The app's URL on 127.0.0.1."),
			"concurrency": integer(1, 64, "Requests at a time, 1 when omitted."),
			"seconds":     integer(1, 60, "How long, 10 when omitted."),
			"requests":    integer(1, 200000, "End after this many requests instead."),
			"method":      str("HTTP method, GET when omitted."),
			"body":        str("Request body."),
			"headers":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Request headers."},
		})},
		Definition{Name: ToolWriteFile, Description: "Make a new file in the working copy, or replace one made in this analysis. Files the project came with are not changed.", InputSchema: object([]string{"path", "content"}, props{
			"path":    str("File path from the project's top directory, for example tests/test_orders_new.py."),
			"content": str("The whole file."),
		})})
}

func (c *commandSet) Call(ctx context.Context, name string, raw json.RawMessage) Result {
	a := readArguments(raw)
	var call func() (space.Reply, error)
	switch name {
	case ToolRun:
		command, purpose := a.need("command"), a.text("purpose")
		call = func() (space.Reply, error) { return c.space.Run(ctx, command, purpose) }
	case ToolOutput:
		id, wait := a.number(), a.integer("wait_seconds", 0, 1<<30)
		call = func() (space.Reply, error) { return c.space.Output(ctx, id, time.Duration(wait)*time.Second) }
	case ToolStop:
		id := a.number()
		call = func() (space.Reply, error) { return c.space.Stop(ctx, id) }
	case ToolAppStart:
		command, url := a.need("command"), a.need("ready_url")
		call = func() (space.Reply, error) { return c.space.StartApp(ctx, command, url) }
	case ToolDatabaseStart:
		call = func() (space.Reply, error) { return c.space.StartDatabase(ctx) }
	case ToolBrowser:
		step := space.BrowserAction{Action: strings.ToLower(strings.TrimSpace(a.need("action"))), URL: a.text("url"), Ref: a.integer("ref", 1, 1<<20), Times: a.integer("times", 1, 10),
			Text: a.text("text"), Key: a.text("key"), Name: a.text("name"), Width: a.integer("width", 200, 4096), Height: a.integer("height", 200, 4096)}
		call = func() (space.Reply, error) { return c.space.Browser(ctx, step) }
	case ToolLoad:
		r := space.LoadRequest{URL: a.need("url"), Method: a.text("method"), Body: a.body("body"), Headers: a.textMap("headers"),
			Concurrency: a.integer("concurrency", 1, 64), Seconds: a.integer("seconds", 1, 60), Requests: a.integer("requests", 1, 200000)}
		call = func() (space.Reply, error) { return c.space.Load(ctx, r) }
	case ToolWriteFile:
		path, content := a.need("path"), a.text("content")
		if _, given := a.values["content"]; !given {
			a.fail("content is missing")
		}
		if r, bad := a.problem(); bad {
			return r
		}
		if err := c.space.WriteFile(ctx, path, content); err != nil {
			return refusal(err)
		}
		return withNote(Result{Text: fmt.Sprintf("wrote %s (%d bytes)", strings.TrimSpace(path), len(content))}, a.ignored())
	default:
		return Refused(RefuseUnknownTool, "")
	}
	if r, bad := a.problem(); bad {
		return r
	}
	reply, err := call()
	if err != nil {
		return refusal(err)
	}
	res := Result{Text: describe(reply)}
	if c := reply.Command; c.State == space.StateRunning && c.Ready || c.Finished() && c.ExitCode != nil {
		res.CheckedCommand = c.ID
	}
	if len(reply.Image) > 0 {
		res.Images = []Image{{Data: reply.Image, MediaType: "image/png"}}
	}
	return withNote(res, a.ignored())
}

// refusal is what the model reads of an error. Only a Refusal was written
// for it: another error may name paths of the node.
func refusal(err error) Result {
	var r *space.Refusal
	switch {
	case errors.As(err, &r):
		return Refused(r.Code, r.Detail)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return Refused("session_ended", "")
	}
	return Refused(RefuseToolFailed, "the space did not carry this out")
}

func withNote(r Result, note string) Result {
	if note != "" {
		r.Text = strings.TrimRight(r.Text, "\n") + "\n[" + note + "]"
	}
	return r
}

// describe is a reply as text: the number and how the command ended, then
// its output.
func describe(r space.Reply) string {
	c := r.Command
	took := ""
	if c.EndedAt != nil {
		took = fmt.Sprintf(" after %.1f s", c.EndedAt.Sub(c.StartedAt).Seconds())
	}
	head := c.ID + ": "
	switch {
	case c.State == space.StateRunning && c.Ready:
		head += "running"
	case c.State == space.StateRunning:
		head += fmt.Sprintf("still running after %.0f s; read on with output, or end it with stop", time.Since(c.StartedAt).Seconds())
	case c.State == space.StateStopped && c.Signal != "":
		head += "stopped (" + c.Signal + ")" + took
	case c.State == space.StateStopped:
		head += "stopped" + took
	case c.State == space.StateNotStarted:
		head += "not done"
	case c.State == space.StateSpaceEnded:
		head += "ended with the step's space" + took
	case c.Signal != "":
		head += "ended by " + c.Signal + took
	case c.ExitCode != nil:
		head += fmt.Sprintf("exit code %d", *c.ExitCode) + took
	default:
		head += "done" + took
	}
	if r.Note != "" {
		head += "; " + r.Note
	}
	if r.Left > 0 {
		head += fmt.Sprintf("; %d processes it started go on, end them with stop", r.Left)
	}
	if c.OutputDropped > 0 {
		head += fmt.Sprintf("; the kept output leaves out the last %d bytes", c.OutputDropped)
	}
	if r.Output == "" {
		if c.State == space.StateRunning {
			return head + "\n(nothing new)"
		}
		return head + "\n(no output)"
	}
	return head + "\n" + r.Output
}

var _ Commands = (*space.Space)(nil)
