package govet

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// splitAtLines cuts s before every line that starts with prefix; the part
// before the first such line is returned separately. It is an independent
// reading of go vet's output layout (each stdout object starts with a "{"
// line, each stderr package block with a "# " line), used to shuffle the
// real tool's output the way its completion order does.
func splitAtLines(s, prefix string) (string, []string) {
	var head string
	var parts []string
	for _, l := range strings.SplitAfter(s, "\n") {
		switch {
		case l == "":
		case strings.HasPrefix(l, prefix):
			parts = append(parts, l)
		case len(parts) == 0:
			head += l
		default:
			parts[len(parts)-1] += l
		}
	}
	return head, parts
}

func reversed(s, prefix string) string {
	head, parts := splitAtLines(s, prefix)
	slices.Reverse(parts)
	return head + strings.Join(parts, "")
}

func sortedBytes(b []byte) string {
	c := append([]byte(nil), b...)
	slices.Sort(c)
	return string(c)
}

func TestOrderVetStdout(t *testing.T) {
	parts := strings.SplitAfter(capturedVetStdout, "\n}\n")
	if len(parts) != 3 || parts[2] != "" {
		t.Fatalf("unexpected capture split: %d", len(parts))
	}
	// "{}\n{bad_test}" is one value per line start; build every permutation
	// of the three values from the capture.
	empty, rest := parts[0][:3], parts[0][3:]
	values := []string{empty, rest, parts[1]}
	want := string(orderVetStdout([]byte(capturedVetStdout)))
	for _, perm := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		in := values[perm[0]] + values[perm[1]] + values[perm[2]]
		got := orderVetStdout([]byte(in))
		if string(got) != want {
			t.Fatalf("permutation %v gives a different order:\n%s", perm, got)
		}
		if sortedBytes(got) != sortedBytes([]byte(in)) {
			t.Fatalf("permutation %v changed the bytes", perm)
		}
	}
	// Package order: "{}" (no key) first, then bad before bad_test.
	if !strings.HasPrefix(want, "{}\n{\n\t\"example.test/probe/bad\": {") || !strings.Contains(want, "}\n{\n\t\"example.test/probe/bad_test\"") {
		t.Fatalf("order = %s", want)
	}
	if got := orderVetStdout([]byte(want)); string(got) != want {
		t.Fatal("ordering is not idempotent")
	}
	// The parse of the ordered stream resolves to the same observations, and
	// every byte range points at its own object in the ordered bytes.
	vs := parseVetStream([]byte(want))
	if vs.UnparsedBytes != 0 || vs.DecodeError != "" || len(vs.Diagnostics) != 3 {
		t.Fatalf("ordered stream parse = %+v", vs)
	}
	for _, d := range vs.Diagnostics {
		if !strings.Contains(want[d.ByteStart:d.ByteEnd], `"`+d.PackageKey+`"`) {
			t.Fatalf("byte range of %s does not hold its package", d.PackageKey)
		}
	}

	// Leading whitespace stays first; an object without a newline after it
	// is moved as it is.
	if got := string(orderVetStdout([]byte("\n {\"b\":{}}{\"a\":{}}\n"))); got != "\n {\"a\":{}}\n{\"b\":{}}" {
		t.Fatalf("leading space / adjacency = %q", got)
	}
	// Anything that is not a clean sequence of objects is stored as captured.
	for _, in := range []string{
		capturedVetStdout + "garbage\n",
		parts[1] + parts[0][:len(parts[0])-5],
		"{\"b\":{}}\n[1]\n{\"a\":{}}\n",
		"{\"b\":{}}\nnull\n{\"a\":{}}\n",
		"",
		"{\"only\":{}}\n",
	} {
		if got := orderVetStdout([]byte(in)); string(got) != in {
			t.Fatalf("stream %q was reordered to %q", in, got)
		}
	}
}

func TestOrderGoStderr(t *testing.T) {
	a := "# example.test/p/e\nvet: e/x.go:3:23: undefined: otherUndefined\n"
	b := "# example.test/p/d\nvet: d/x.go:3:23: undefined: undefinedThing\n\tcontinued\n"
	pre := "go: warning line\n"
	want := pre + b + a
	for _, in := range []string{pre + a + b, pre + b + a} {
		if got := string(orderGoStderr([]byte(in))); got != want {
			t.Fatalf("stderr order = %q", got)
		}
	}
	// The parse of the ordered stream keeps every line's package.
	lines, _ := parseStderr([]byte(want))
	for _, l := range lines {
		if l.Kind == "typecheck" && !strings.Contains(l.Message, map[string]string{"example.test/p/d": "undefinedThing", "example.test/p/e": "otherUndefined"}[l.Package]) {
			t.Fatalf("line moved away from its header: %+v", l)
		}
	}
	for _, in := range []string{a + strings.TrimSuffix(b, "\n"), "", a, pre} {
		if got := string(orderGoStderr([]byte(in))); got != in {
			t.Fatalf("stderr %q was reordered to %q", in, got)
		}
	}

	// A module that is missing offline: go: downloading lines and loading
	// errors without a header, printed as the go command's goroutines finish.
	d1, d2, d3 := "go: downloading example.test/x1 v1.0.0\n", "go: downloading example.test/x2 v1.0.0\n", "go: downloading example.test/x3 v1.0.0\n"
	e1, e2 := "a/x.go:3:8: module lookup disabled by GOPROXY=off\n", "b/x.go:3:8: module lookup disabled by GOPROXY=off\n"
	missing := d1 + d2 + d3 + e1 + e2
	for _, in := range []string{d3 + d1 + d2 + e1 + e2, d2 + e2 + d3 + e1 + d1, missing} {
		if got := string(orderGoStderr([]byte(in))); got != missing {
			t.Fatalf("missing-module stderr %q ordered to %q", in, got)
		}
	}
	// go: downloading lines leave a block wherever they were printed.
	if got := string(orderGoStderr([]byte(a + d2 + b + d1))); got != d1+d2+b+a {
		t.Fatalf("downloading lines in blocks: %q", got)
	}
	// A preamble with a continuation line keeps its order.
	cont := "go: inconsistent vendoring in .:\n\texample.test/x1@v1.0.0: is explicitly required\n"
	if got := string(orderGoStderr([]byte(e2 + cont))); got != e2+cont {
		t.Fatalf("continued preamble reordered: %q", got)
	}
	// Not made stable (documented): another header-less line printed after
	// a block stays in the block captured before it.
	if x, y := string(orderGoStderr([]byte(a+b+e1))), string(orderGoStderr([]byte(b+a+e1))); x == y {
		t.Fatal("a trailing line after the blocks is not expected to be placed structurally")
	}
	// A truncated or unfinished stream is stored as captured.
	for _, s := range []executor.Stream{{Data: []byte(a + b), Truncated: true}, {Data: []byte(a + b), Incomplete: true}} {
		r := executor.Result{Stderr: s, Stdout: executor.Stream{Data: []byte(reversed(capturedVetStdout, "{")), Truncated: true}}
		orderVetStreams(&r)
		if string(r.Stderr.Data) != a+b || string(r.Stdout.Data) != reversed(capturedVetStdout, "{") {
			t.Fatal("incomplete stream was reordered")
		}
	}
}

// The real go vet prints packages that do not import each other in the
// order they finish. Two runs whose go vet output comes in opposite orders
// store the same stream bytes and the same observations document.
func TestRealVetStoredStreamsDoNotDependOnCompletionOrder(t *testing.T) {
	files := map[string]string{"go.mod": fixGoMod}
	for _, d := range []string{"a", "b", "c", "d"} {
		files[d+"/x.go"] = "package " + d + "\n\nimport \"fmt\"\n\nfunc P() { fmt.Printf(\"%d\\n\", \"" + d + "\") }\n"
	}
	for _, d := range []string{"e", "f"} {
		files[d+"/x.go"] = "package " + d + "\n\nfunc F() int { return \"" + d + "\" }\n"
	}
	h := newHandler(t, Config{})
	fx := newFixture(t, t.TempDir(), files, domain.Scope{})
	type stored struct{ stdout, stderr, firstStdout, firstStderr, doc []byte }
	run := func(shuffle bool) stored {
		job := fx.Job
		job.Scratch = t.TempDir()
		vets := 0
		runner := &mutatingRunner{inner: &executor.Executor{}, mutate: func(sub string, r *executor.Result) {
			if sub != "vet" {
				return
			}
			vets++
			stdout, stderr := string(r.Stdout.Data), string(r.Stderr.Data)
			if _, objs := splitAtLines(stdout, "{"); len(objs) != 4 {
				t.Fatalf("go vet printed %d objects:\n%s", len(objs), stdout)
			}
			// The first run stops on e and f; the second (A155) leaves them out.
			if _, blocks := splitAtLines(stderr, "# "); len(blocks) != map[int]int{1: 2, 2: 0}[vets] {
				t.Fatalf("go vet run %d printed %d stderr blocks:\n%s", vets, len(blocks), stderr)
			}
			if shuffle {
				r.Stdout.Data, r.Stderr.Data = []byte(reversed(stdout, "{")), []byte(reversed(stderr, "# "))
			}
		}}
		res := runAll(t, h, job, runner)["go-vet"]
		if res.Status != domain.TaskSucceeded || vets != 2 {
			t.Fatalf("status = %s/%s after %d go vet runs", res.Status, res.Reason, vets)
		}
		_, raw := readDoc(t, res)
		var s stored
		s.doc = raw
		for _, e := range res.Executions {
			out, errOut := map[string][2]*[]byte{execVet: {&s.firstStdout, &s.firstStderr}, execVetSplit: {&s.stdout, &s.stderr}}[e.Name], error(nil)
			if out[0] == nil {
				continue
			}
			if *out[0], errOut = os.ReadFile(e.StdoutPath); errOut != nil {
				t.Fatal(errOut)
			}
			if *out[1], errOut = os.ReadFile(e.StderrPath); errOut != nil {
				t.Fatal(errOut)
			}
			if filepath.Base(e.StdoutPath) != e.Name+".stdout" {
				t.Fatalf("stdout path %s", e.StdoutPath)
			}
		}
		return s
	}
	first, second := run(false), run(true)
	if !bytes.Equal(first.stdout, second.stdout) {
		t.Fatalf("stored go.vet stdout depends on completion order:\n%s\n---\n%s", first.stdout, second.stdout)
	}
	if !bytes.Equal(first.firstStdout, second.firstStdout) || !bytes.Equal(first.firstStderr, second.firstStderr) || len(first.firstStderr) == 0 {
		t.Fatalf("stored first go.vet streams depend on completion order:\n%s\n---\n%s", first.firstStderr, second.firstStderr)
	}
	if !bytes.Equal(first.stderr, second.stderr) {
		t.Fatalf("stored go.vet stderr depends on completion order:\n%s\n---\n%s", first.stderr, second.stderr)
	}
	if !bytes.Equal(first.doc, second.doc) {
		t.Fatalf("observations document depends on completion order:\n%s\n---\n%s", first.doc, second.doc)
	}
	if !bytes.Contains(first.doc, []byte(`"stream_sha256":"`+sha256Hex(first.stdout)+`"`)) {
		t.Fatal("observations do not refer to the stored stdout digest")
	}
}
