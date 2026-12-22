package stagetools

import (
	"context"
	"encoding/json"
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
	// StartDatabase starts an empty PostgreSQL; the reply's record has its URL.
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
	defs := []Definition{
		{Name: ToolRun, Description: "Run one shell command in the working copy.", InputSchema: object([]string{"command", "purpose"}, props{
			"command": str("The command line, as bash takes it."),
			"purpose": str("What this command is to show, in a few words."),
		})},
		{Name: ToolOutput, Description: "Read on in a command's output, or wait for it to end.", InputSchema: object([]string{"id"}, props{
			"id":           id,
			"wait_seconds": integer(0, 0, "How long to wait for the command to end."),
		})},
		{Name: ToolStop, Description: "Stop a running command, app or database.", InputSchema: object([]string{"id"}, props{"id": id})},
		{Name: ToolAppStart, Description: "Start an app and wait until it answers.", InputSchema: object([]string{"command", "ready_url"}, props{
			"command":   str("The command line that keeps running."),
			"ready_url": str("A URL of the app on 127.0.0.1 that answers once it is ready."),
		})},
	}
	if offers.Database {
		defs = append(defs, Definition{Name: ToolDatabaseStart, Description: "Start an empty PostgreSQL database.", InputSchema: object(nil, props{})})
	}
	if offers.Browser {
		defs = append(defs, Definition{Name: ToolBrowser, Description: "Use the app in a browser.", InputSchema: object([]string{"action"}, props{
			"action": choice("What to do.", "open", "look", "click", "type", "select", "press", "screenshot", "errors", "back", "reload", "resize", "reset"),
			"url":    str("open: the page."),
			"ref":    integer(1, 0, "click, type, select: the control's number in the last list."),
			"text":   str("type: the text; select: the option."),
			"key":    str("press: the key, for example Enter or Tab."),
			"name":   str("screenshot: the picture's name."),
			"width":  integer(200, 4096, "resize: the page's width in pixels."),
			"height": integer(200, 4096, "resize: the page's height in pixels."),
		})})
	}
	return append(defs,
		Definition{Name: ToolLoad, Description: "Put load on the app and measure it.", InputSchema: object([]string{"url"}, props{
			"url":         str("The app's URL on 127.0.0.1."),
			"concurrency": integer(1, 64, "Requests at a time."),
			"seconds":     integer(1, 60, "How long."),
			"method":      str("HTTP method, GET when omitted."),
			"body":        str("Request body."),
			"headers":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Request headers."},
		})},
		Definition{Name: ToolWriteFile, Description: "Make a new file in the working copy.", InputSchema: object([]string{"path", "content"}, props{
			"path":    str("File path from the project's top directory."),
			"content": str("The whole file."),
		})})
}

func (c *commandSet) Call(_ context.Context, name string, _ json.RawMessage) Result {
	return Refused(RefuseNotServed, name)
}

var _ Commands = (*space.Space)(nil)
