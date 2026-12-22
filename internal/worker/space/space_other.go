//go:build !linux

package space

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// InitCommand is the hidden subcommand that makes a space on Linux.
const InitCommand = "space-init"

var errUnsupported = &Refusal{ReasonUnsupportedOS, "an isolated space needs Linux namespaces"}

// InitMain runs the subcommand.
func InitMain([]string) int {
	fmt.Fprintln(os.Stderr, "codeye "+InitCommand+" needs Linux")
	return 2
}

// FindTools finds nothing: there is no space to show a tool in.
func FindTools(string) []string { return nil }

// Probe says that this system has no spaces.
func Probe(context.Context, string) Availability {
	return Availability{Reason: errUnsupported.Code, Detail: errUnsupported.Detail}
}

// Open refuses: this system has no spaces.
func (a *Attempt) Open(context.Context, executor.Runner, Stage) (*Space, error) {
	return nil, errUnsupported
}

// Space is one stage's open space. This system opens none.
type Space struct{}

func (*Space) Offers() Offers         { return Offers{} }
func (*Space) Close() executor.Result { return executor.Result{} }

func (*Space) Run(context.Context, string, string) (Reply, error) { return Reply{}, errUnsupported }

func (*Space) Output(context.Context, string, time.Duration) (Reply, error) {
	return Reply{}, errUnsupported
}
func (*Space) Stop(context.Context, string) (Reply, error) { return Reply{}, errUnsupported }
func (*Space) StartApp(context.Context, string, string) (Reply, error) {
	return Reply{}, errUnsupported
}
func (*Space) StartDatabase(context.Context) (Reply, error)          { return Reply{}, errUnsupported }
func (*Space) Browser(context.Context, BrowserAction) (Reply, error) { return Reply{}, errUnsupported }
func (*Space) Load(context.Context, LoadRequest) (Reply, error)      { return Reply{}, errUnsupported }
func (*Space) WriteFile(context.Context, string, string) error       { return errUnsupported }
