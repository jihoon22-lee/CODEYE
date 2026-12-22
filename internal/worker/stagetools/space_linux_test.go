package stagetools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceview"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// A space starts its own executable again: here that is the test binary.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case space.InitCommand:
			os.Exit(space.InitMain(os.Args[2:]))
		case space.LoadCommand:
			os.Exit(space.LoadMain(context.Background(), os.Stdin, os.Stdout, os.Stderr))
		}
	}
	os.Exit(m.Run())
}

// One model session as a stage has it: the project is read from the
// snapshot, commands run in the working copy, and every tool answers over
// the one endpoint (TC-1663).
func TestOneSessionReadsAndRuns(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if a := space.Probe(t.Context(), exe); !a.Available {
		if a.Reason == space.ReasonInitFailed {
			t.Fatalf("%+v", a)
		}
		t.Skipf("no isolated space on this host: %s (%s)", a.Reason, a.Detail)
	}
	dir := t.TempDir()
	repo, work, script := filepath.Join(dir, "repo"), filepath.Join(dir, "work"), []byte("#!/bin/sh\n# adds the prices\necho $(($1 + $2))\n")
	for _, root := range []string{repo, work, filepath.Join(dir, "tmp")} {
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, root := range []string{repo, work} {
		if err := os.WriteFile(filepath.Join(root, "total.sh"), script, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sum, size := sha256.Sum256(script), int64(len(script))
	snapshot := source.Snapshot{SnapshotDir: repo, Digest: strings.Repeat("d", 64), Manifest: source.Manifest{Entries: []source.Entry{{Path: "total.sh", Kind: "file", Size: &size, SHA256: hex.EncodeToString(sum[:])}}}}
	attempt, err := space.NewAttempt(space.Config{Self: exe, Workspace: work, Dir: filepath.Join(dir, "attempt"), TempParent: filepath.Join(dir, "tmp"),
		Original: func(p string) bool { return p == "total.sh" }, Secrets: []string{"hunter2hunter2"}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := attempt.Open(t.Context(), &executor.Executor{}, space.Stage{ID: "tests"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	server, err := Serve(t.Context(), NewReadSet(sourceview.New(snapshot, sourceview.Screen{}, nil)), NewCommandSet(s))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	at := server.Endpoint()

	call := func(name, args string) (string, bool) {
		t.Helper()
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, at.URL, bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+at.Token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var got struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		if err := json.Unmarshal(raw, &got); err != nil || len(got.Result.Content) == 0 {
			t.Fatalf("%s: %s %v", name, raw, err)
		}
		return got.Result.Content[0].Text, got.Result.IsError
	}
	for _, c := range []struct {
		tool, args string
		want       string
		refused    bool
	}{
		{tool: "search", args: `{"pattern":"adds the"}`, want: "total.sh"},
		{tool: "read_file", args: `{"path":"total.sh"}`, want: "# adds the prices"},
		{tool: "run", args: `{"command":"sh total.sh 2 3","purpose":"adds two prices"}`, want: "C1: exit code 0"},
		{tool: "write_file", args: `{"path":"test_total.sh","content":"[ \"$(sh total.sh 2 3)\" = 6 ] || { echo wrong; exit 1; }\n"}`, want: "wrote test_total.sh"},
		{tool: "run", args: `{"command":"sh test_total.sh","purpose":"the new test"}`, want: "C2: exit code 1"},
		{tool: "run", args: `{"command":"echo hunter2hunter2","purpose":"masking"}`, want: "C3: exit code 0"},
		{tool: "write_file", args: `{"path":"total.sh","content":"x"}`, want: "refused: file_of_the_project", refused: true},
		{tool: "output", args: `{"id":"C9"}`, want: "refused: unknown_command", refused: true},
		{tool: "load", args: `{"url":"https://example.com/"}`, want: "refused: not_the_app", refused: true},
	} {
		text, refused := call(c.tool, c.args)
		if !strings.Contains(text, c.want) || refused != c.refused || strings.Contains(text, "hunter2") {
			t.Errorf("%s %s: %v %q, want %q", c.tool, c.args, refused, text, c.want)
		}
	}
	if all := attempt.Commands(); len(all) != 3 || *all[1].ExitCode != 1 || all[2].Command == "echo hunter2hunter2" {
		t.Errorf("%+v", all)
	}
}
