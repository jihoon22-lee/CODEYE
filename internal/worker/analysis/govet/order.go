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
// prints each package's output when it finishes, so the same input can give
// differently ordered streams. The handler fixes the order of the go.vet
// streams before it stores them, so the same input stores the same bytes
// (and digests), and every byte position the observations document and the
// report refer to is a position in the stored bytes.
//
// The rule is purely structural and moves whole blocks without changing,
// adding or dropping a byte:
//   - stdout: each top-level JSON object together with the whitespace that
//     follows it is a block; blocks are sorted by the object's keys (the
//     package keys, sorted and joined) and then by their bytes. Leading
//     whitespace stays first.
//   - stderr: a line starting with "# " (the go command's package header)
//     starts a block that runs to the next such line; blocks are sorted by
//     their bytes, which begin with the header. Lines before the first
//     header stay first and in their order.
//
// A stream is stored as captured when the rule cannot be applied without
// guessing: it was truncated or not read to the end, stdout does not decode
// completely as a sequence of JSON objects, or stderr does not end with a
// newline.

// orderVetStreams applies the rule to a go vet result in place.
func orderVetStreams(r *executor.Result) {
	if r == nil {
		return
	}
	if complete(r.Stdout) {
		r.Stdout.Data = orderVetStdout(r.Stdout.Data)
	}
	if complete(r.Stderr) {
		r.Stderr.Data = orderVetStderr(r.Stderr.Data)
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

// orderVetStderr returns go vet stderr with its "# <package>" blocks sorted,
// or b unchanged when it does not end with a newline.
func orderVetStderr(b []byte) []byte {
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return b
	}
	lines := bytes.SplitAfter(b, []byte{'\n'})
	var preamble []byte
	var blocks []block
	for _, l := range lines {
		switch {
		case len(l) == 0:
		case bytes.HasPrefix(l, []byte("# ")):
			blocks = append(blocks, block{data: append([]byte(nil), l...)})
		case len(blocks) == 0:
			preamble = append(preamble, l...)
		default:
			last := &blocks[len(blocks)-1]
			last.data = append(last.data, l...)
		}
	}
	if len(blocks) < 2 {
		return b
	}
	sortBlocks(blocks)
	out := make([]byte, 0, len(b))
	out = append(out, preamble...)
	for _, bl := range blocks {
		out = append(out, bl.data...)
	}
	return out
}
