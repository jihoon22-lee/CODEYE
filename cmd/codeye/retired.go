package main

import (
	"flag"
	"slices"
	"strings"
)

// Options that no longer do anything. A command that still gives them runs
// as if they were absent and says so in one line.
var (
	retiredAgentFlags = []retiredFlag{
		{name: "model-relay-file"}, {name: "model-roles"}, {name: "model-explore", toggle: true}, {name: "model-explore-budget"},
		{name: "model-investigation-split", toggle: true}, {name: "model-investigation-perspectives", toggle: true},
		{name: "model-repository-map", toggle: true}, {name: "model-review-supplements", toggle: true},
		{name: "model-review-path"}, {name: "model-recheck-static-off", toggle: true},
		{name: "review-max-calls"}, {name: "review-parallel"}, {name: "review-request-bytes"}, {name: "review-output-tokens"},
		{name: "opencode-copy-unused", toggle: true},
	}
	retiredProbeFlags = []retiredFlag{{name: "relay-file"}, {name: "explore", toggle: true}}
)

// retiredFlag is one option that is read and ignored. A toggle takes no
// value.
type retiredFlag struct {
	name   string
	toggle bool
}

// retiredValue records that the option was given, whatever its value.
type retiredValue struct {
	retiredFlag
	given *retiredGiven
}

func (v retiredValue) String() string   { return "" }
func (v retiredValue) IsBoolFlag() bool { return v.toggle }
func (v retiredValue) Set(string) error {
	if !slices.Contains(*v.given, "--"+v.name) {
		*v.given = append(*v.given, "--"+v.name)
	}
	return nil
}

// retiredGiven are the retired options of one command line.
type retiredGiven []string

// text is the line that names them ("" without any).
func (g retiredGiven) text() string {
	if len(g) == 0 {
		return ""
	}
	return "settings no longer used: " + strings.Join(g, ", ") + " (they have no effect; remove them from the command)"
}

// defineRetired adds the options to fs.
func defineRetired(fs *flag.FlagSet, flags []retiredFlag) *retiredGiven {
	given := &retiredGiven{}
	for _, f := range flags {
		fs.Var(retiredValue{f, given}, f.name, "")
	}
	return given
}
