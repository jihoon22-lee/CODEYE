package resultdoc

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

func TestUnittestDirectoryKeysBindResultsToOneCommand(t *testing.T) {
	hash := strings.Repeat("a", 64)
	for _, key := range []string{"test.python.dir01", "test.python.m01.dir64", "test.python.dir00", "test.python.dir65", "test.python.dir1", "test.python.dir01.m01", "test.go.dir01"} {
		valid := key == "test.python.dir01" || key == "test.python.m01.dir64"
		doc := Document{SchemaVersion: Version, RunID: domain.NewID(), AttemptID: domain.NewID(), Snapshot: hash, TaskKey: key, Runner: "unittest", StdoutSHA256: hash, StderrSHA256: hash, Counts: Counts{Passed: 1}}
		want := Expect{RunID: doc.RunID, AttemptID: doc.AttemptID, Snapshot: hash, TaskKey: key, StdoutSHA256: hash, StderrSHA256: hash}
		raw, err := Encode(doc, want)
		if valid != (err == nil) {
			t.Fatalf("encode %q: %v", key, err)
		}
		if !valid {
			continue
		}
		if _, err = Decode(raw, want); err != nil {
			t.Fatal(err)
		}
		doc.Runner = "pytest"
		if _, err = Encode(doc, want); err == nil {
			t.Fatal("accepted a pytest discovery split")
		}
		want.TaskKey = "test.python"
		if _, err = Decode(raw, want); err == nil {
			t.Fatal("accepted another directory's result")
		}
	}
}
