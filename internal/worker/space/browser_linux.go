package space

import "context"

type browserFinder struct{}

func newBrowserFinder(Config) *browserFinder { return &browserFinder{} }
func (*browserFinder) shown() []string       { return nil }
func (*browserFinder) any() bool             { return false }

type browser struct{}

func (s *Space) Browser(context.Context, BrowserAction) (Reply, error) {
	return Reply{}, &Refusal{RefuseNoBrowser, ""}
}
