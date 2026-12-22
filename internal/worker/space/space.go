// Package space runs the commands of one analysis stage in an isolated space
// of the working copy (docs/EXECUTION.md#격리-공간). An Attempt keeps what the
// stages of one attempt share: the working copy, the temporary home, one
// command count, the command records and their outputs. A Space is what one
// stage opens and closes: a set of Linux namespaces whose init is the only
// process the executor starts, so the processes and the network of a stage
// end with it.
package space

import (
	"errors"
	"time"
)

// Kind is what a numbered command did.
type Kind string

const (
	KindShell    Kind = "shell"
	KindApp      Kind = "app"
	KindDatabase Kind = "database"
	KindBrowser  Kind = "browser"
	KindLoad     Kind = "load"
)

// State is how far a numbered command got.
type State string

const (
	StateRunning State = "running"
	// StateExited: the command ended on its own; ExitCode or Signal says how.
	StateExited State = "exited"
	// StateStopped: a stop request ended it.
	StateStopped State = "stopped"
	// StateSpaceEnded: it was still running when the stage's space closed.
	StateSpaceEnded State = "space_ended"
	// StateNotStarted: the space could not start it.
	StateNotStarted State = "not_started"
)

// Command is the record of one numbered command: the evidence a stage's
// results cite. Purpose and Command are masked like outputs are.
type Command struct {
	// ID counts over the whole attempt: C1, C2, ...
	ID      string `json:"id"`
	Stage   string `json:"stage"`
	Kind    Kind   `json:"kind"`
	Purpose string `json:"purpose"`
	Command string `json:"command"`
	State   State  `json:"state"`

	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	ExitCode  *int       `json:"exit_code,omitempty"`
	Signal    string     `json:"signal,omitempty"`

	// Output is the file of the whole output below Attempt.OutputDir;
	// OutputBytes what the command wrote and OutputDropped how much of it the
	// file's limit left out.
	Output        string `json:"output,omitempty"`
	OutputBytes   int64  `json:"output_bytes"`
	OutputDropped int64  `json:"output_dropped,omitempty"`
	OutputSHA256  string `json:"output_sha256,omitempty"`

	// ReadyURL is what an app or a database answers at, Ready whether it did.
	ReadyURL string `json:"ready_url,omitempty"`
	Ready    bool   `json:"ready,omitempty"`
	// Image is the file of a saved screen below Attempt.OutputDir.
	Image string `json:"image,omitempty"`
}

// Finished reports a command that ended by itself: what a stage may cite as
// done.
func (c Command) Finished() bool { return c.State == StateExited }

// Reply is what a tool call on the space gives back.
type Reply struct {
	Command Command
	// Output is the text for the model: masked, its middle cut.
	Output string
	// Image is a saved screen (PNG).
	Image []byte
	// Note is what the space did that the output does not say (the wait
	// ended first, the app ended before it answered).
	Note string
}

// Refusal is a request the space did not carry out.
type Refusal struct {
	Code   string
	Detail string
}

func (r *Refusal) Error() string {
	if r.Detail == "" {
		return r.Code
	}
	return r.Code + " (" + r.Detail + ")"
}

// RefusalCode is the code of err when it is a Refusal, or "".
func RefusalCode(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

// BrowserAction is one step of the browser. Which fields count depends on
// Action.
type BrowserAction struct {
	// Action is open, look, click, type, select, press, screenshot, errors,
	// back, reload, resize or reset.
	Action string
	URL    string
	// Ref is the control's number in the last list the page gave.
	Ref    int
	Text   string
	Key    string
	Name   string
	Width  int
	Height int
}

// LoadRequest is one load run against an app of the space.
type LoadRequest struct {
	URL         string            `json:"url"`
	Method      string            `json:"method,omitempty"`
	Body        string            `json:"body,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Concurrency int               `json:"concurrency,omitempty"`
	Seconds     int               `json:"seconds,omitempty"`
}

// Offers is what this node's space can do beyond running commands. A tool
// the node cannot serve is not offered to the model.
type Offers struct {
	Browser  bool `json:"browser"`
	Database bool `json:"database"`
	// Packages: the package gateway of this space is open.
	Packages bool `json:"packages"`
}
