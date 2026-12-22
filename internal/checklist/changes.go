package checklist

import (
	"cmp"
	"slices"
)

// How a file differs from the earlier source.
const (
	FileAdded   = "added"
	FileChanged = "changed"
	FileRemoved = "removed"
)

// FileChange is a file that differs from the source of an earlier analysis.
type FileChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// The changed files a run is told of; the rest is counted.
const (
	maxChanges     = 1000
	maxChangeBytes = 96 << 10
)

// Compare lists the files of now that differ from before, both by path with
// the hash of the content, in the order of their paths. more counts the ones
// past the bound.
func Compare(before, now map[string]string) (changes []FileChange, more int) {
	changes = []FileChange{}
	for p, sha := range now {
		switch old, was := before[p]; {
		case !was:
			changes = append(changes, FileChange{p, FileAdded})
		case old != sha:
			changes = append(changes, FileChange{p, FileChanged})
		}
	}
	for p := range before {
		if _, is := now[p]; !is {
			changes = append(changes, FileChange{p, FileRemoved})
		}
	}
	slices.SortFunc(changes, func(a, b FileChange) int { return cmp.Compare(a.Path, b.Path) })
	bytes := 0
	for i, c := range changes {
		if bytes += len(c.Path) + 40; i == maxChanges || bytes > maxChangeBytes {
			return changes[:i:i], len(changes) - i
		}
	}
	return changes, 0
}
