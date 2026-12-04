package govet

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// go vet runs packages that do not import each other in parallel and
// prints each package's output when it finishes, and the go command prints
// "go: downloading" lines and package loading errors while it loads modules
// concurrently. The same input can therefore give differently ordered
// streams. The handler fixes the order of what it can before it stores the
// go.vet streams and the go.list stderr, and every byte position the
// observations document and the report refer to is a position in the
// stored bytes.
//
// The rule is purely structural and moves whole lines or blocks without
// changing, adding or dropping a byte, and without changing what a line
// means to the stderr parser (parseStderr: only a "# " header gives later
// lines a package; a line led by a tab or space continues the line before):
//   - stdout (go.vet): each top-level JSON object together with the
//     whitespace that follows it is a block; blocks are sorted by the
//     object's keys (the package keys, sorted and joined) and then by their
//     bytes. Leading whitespace stays first.
//   - stderr (go.vet, go.list): every "go: downloading <module> <version>"
//     line, wherever it is, goes first, sorted; such a line has no package
//     and no continuation. The lines before the first "# " header follow,
//     sorted when none of them is a continuation line (they then all have no
//     package), else in their order. Then each "# " header with the lines up
//     to the next header is a block; blocks are sorted by their bytes.
//
// Not made stable: a line other than "go: downloading" that the go command
// prints after a header block stays in the block captured before it, and the
// lines inside a block keep their order. go list stdout and the streams of
// the other Go analyzers' go list runs are stored as captured. A stream is
// also stored as captured when the rule cannot be applied without guessing:
// it was truncated or not read to the end, stdout does not decode completely
// as a sequence of JSON objects, or stderr does not end with a newline.

// orderVetStreams applies the rule to a go vet result in place.
func orderVetStreams(r *executor.Result) {
	if r == nil {
		return
	}
	if complete(r.Stdout) {
		r.Stdout.Data = orderVetStdout(r.Stdout.Data)
	}
	orderStderr(r)
}

// orderStderr applies the stderr rule to a go command result in place.
func orderStderr(r *executor.Result) {
	if r != nil && complete(r.Stderr) {
		r.Stderr.Data = orderGoStderr(r.Stderr.Data)
	}
}

func complete(s executor.Stream) bool {
	return !s.Truncated && !s.Incomplete
}

type block struct {
	key  string
	data []byte
}

func sortBlocks(blocks []block) {
	slices.SortStableFunc(blocks, func(a, b block) int {
		if c := strings.Compare(a.key, b.key); c != 0 {
			return c
		}
		return bytes.Compare(a.data, b.data)
	})
}

// orderVetStdout returns go vet -json stdout with its top-level objects in
// package order, or b unchanged when it is not a clean sequence of objects.
func orderVetStdout(b []byte) []byte {
	lead := pack.SkipSpace(b, 0)
	dec := json.NewDecoder(bytes.NewReader(b))
	var blocks []block
	start := lead
	for start < int64(len(b)) {
		var value map[string]json.RawMessage
		if err := dec.Decode(&value); err != nil || value == nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return b
		}
		next := pack.SkipSpace(b, dec.InputOffset())
		blocks = append(blocks, block{key: strings.Join(sortedKeys(value), "\x00"), data: b[start:next]})
		start = next
	}
	if len(blocks) < 2 {
		return b
	}
	sortBlocks(blocks)
	out := make([]byte, 0, len(b))
	out = append(out, b[:lead]...)
	for _, bl := range blocks {
		out = append(out, bl.data...)
	}
	return out
}

// orderGoStderr returns go command stderr ordered by the stderr rule, or b
// unchanged when it does not end with a newline.
func orderGoStderr(b []byte) []byte {
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return b
	}
	var downloads, preamble [][]byte
	var blocks []block
	for _, l := range bytes.SplitAfter(b, []byte{'\n'}) {
		switch {
		case len(l) == 0:
		case bytes.HasPrefix(l, []byte("go: downloading ")):
			downloads = append(downloads, l)
		case bytes.HasPrefix(l, []byte("# ")):
			blocks = append(blocks, block{data: append([]byte(nil), l...)})
		case len(blocks) == 0:
			preamble = append(preamble, l)
		default:
			last := &blocks[len(blocks)-1]
			last.data = append(last.data, l...)
		}
	}
	slices.SortStableFunc(downloads, bytes.Compare)
	if !slices.ContainsFunc(preamble, func(l []byte) bool { return l[0] == '\t' || l[0] == ' ' }) {
		slices.SortStableFunc(preamble, bytes.Compare)
	}
	sortBlocks(blocks)
	out := make([]byte, 0, len(b))
	for _, l := range downloads {
		out = append(out, l...)
	}
	for _, l := range preamble {
		out = append(out, l...)
	}
	for _, bl := range blocks {
		out = append(out, bl.data...)
	}
	return out
}
