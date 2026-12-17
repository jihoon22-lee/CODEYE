package toolsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Make reads the configuration files of a snapshot. Only included regular
// files of the snapshot manifest are read, through the snapshot's read-only
// copy, and a file whose bytes do not match its manifest digest is unread.
// Files below a vendored directory are not the repository's own and are
// skipped. The record is complete for every snapshot (empty without files).
// With options the record is of the options edition (OptionsEdition).
func Make(s source.Snapshot, options bool) Record {
	rec := Record{Files: []File{}, Unread: []Unread{}}
	if options {
		rec.Edition = OptionsEdition
	}
	root, err := os.OpenRoot(s.SnapshotDir)
	if err != nil {
		root = nil
	} else {
		defer root.Close()
	}
	for _, e := range s.Manifest.Entries {
		kind, ok := kindOf(e.Path)
		if !ok || e.Kind != "file" || vendored(e.Path) || len(rec.Files)+len(rec.Unread) >= MaxFiles {
			continue
		}
		switch {
		case e.ExcludedReason == source.ExcludedFileSize || (e.Size != nil && *e.Size > MaxFileBytes):
			rec.Unread = append(rec.Unread, Unread{Path: e.Path, Reason: ReasonTooLarge})
			continue
		case e.ExcludedReason != "" || e.SHA256 == "" || root == nil:
			rec.Unread = append(rec.Unread, Unread{Path: e.Path, Reason: ReasonUnreadable})
			continue
		}
		raw, ok := read(root, e)
		if !ok {
			rec.Unread = append(rec.Unread, Unread{Path: e.Path, Reason: ReasonUnreadable})
			continue
		}
		settings, err := parseFile(kind, path.Base(e.Path), raw, options)
		if err == nil {
			f := File{Path: e.Path, SHA256: e.SHA256, Settings: settings}
			if len(settings) == 0 {
				continue
			}
			if (Record{Edition: rec.Edition, Files: []File{f}, Unread: []Unread{}}).Validate() == nil {
				rec.Files = append(rec.Files, f)
				continue
			}
		}
		reason := ReasonMalformed
		if errors.Is(err, errTooMany) {
			// More than a record keeps: unread as a whole, like a file over
			// the size bound, never kept in part.
			reason = ReasonTooLarge
		}
		rec.Unread = append(rec.Unread, Unread{Path: e.Path, Reason: reason})
	}
	sortRecord(&rec)
	return rec
}

func read(root *os.Root, e source.Entry) ([]byte, bool) {
	f, err := root.Open(e.Path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	sum := sha256.Sum256(raw)
	return raw, err == nil && len(raw) <= MaxFileBytes && hex.EncodeToString(sum[:]) == e.SHA256
}

func vendored(p string) bool {
	for _, d := range strings.Split(strings.ToLower(path.Dir(p)), "/") {
		if d == "vendor" || d == "third_party" || d == "node_modules" {
			return true
		}
	}
	return false
}

func sortRecord(r *Record) {
	sortBy(r.Files, func(f File) string { return f.Path })
	sortBy(r.Unread, func(u Unread) string { return u.Path })
}

func sortBy[T any](list []T, key func(T) string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && key(list[j-1]) > key(list[j]); j-- {
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
}

// Consistent reports whether every file of the record is an included file
// of the snapshot manifest with the recorded digest.
func Consistent(r Record, m source.Manifest) bool {
	files := map[string]string{}
	for _, e := range m.Entries {
		if e.Kind == "file" && e.ExcludedReason == "" {
			files[e.Path] = e.SHA256
		}
	}
	for _, f := range r.Files {
		if files[f.Path] != f.SHA256 {
			return false
		}
	}
	return true
}

// Applies returns the settings of tool that apply to file p, the nearest
// file first: those of files in p's directory or above it. gitleaks
// settings live at the root and apply everywhere; a bandit setting (a
// bandit configuration, a hook or a CI file that runs bandit) says the
// repository uses bandit and applies everywhere too.
func (r Record) Applies(tool, p string) []Setting {
	type found struct {
		depth int
		s     Setting
	}
	var list []found
	for _, f := range r.Files {
		dir := path.Dir(f.Path)
		if dir != "." && tool != Bandit && !strings.HasPrefix(p, dir+"/") {
			continue
		}
		for _, s := range f.Settings {
			if s.Tool == tool {
				list = append(list, found{strings.Count(f.Path, "/"), s})
			}
		}
	}
	sortByDepth := func(a, b found) bool { return a.depth > b.depth }
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && sortByDepth(list[j], list[j-1]); j-- {
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
	out := make([]Setting, 0, len(list))
	for _, x := range list {
		out = append(out, x.s)
	}
	return out
}
