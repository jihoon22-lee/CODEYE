package gotoolchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// DirHash is the "h1:" hash of an extracted module (the hash of the sorted
// "<sha256>  <name>" lines of its files, names under prefix/), recomputed
// from the files on disk.
//
// One difference between the zip the hash covers and the unpacked directory
// is accounted for exactly. A toolchain zip stores every go.mod as "_go.mod"
// (a go.mod would make a nested module of the directory), and the go
// command copies each "_go.mod" to a "go.mod" beside it when it first runs
// the toolchain (cmd/go/internal/toolchain, raceSafeCopy). So a go.mod that
// has a "_go.mod" beside it with the same bytes is that copy and is left out;
// a go.mod without such a sibling, or with other bytes, is not part of the
// zip and fails the comparison (the latter with an error). Every other file,
// src/go.mod and src/cmd/go.mod included, is hashed.
func DirHash(dir, prefix string) (string, error) { return dirHash(dir, prefix, nil) }

// dirHash is DirHash that, when accept is not nil, also requires every
// directory and file it visits to pass accept.
func dirHash(dir, prefix string, accept func(fs.FileInfo) bool) (string, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if accept != nil {
			info, err := d.Info()
			if err != nil || !accept(info) {
				return fmt.Errorf("not owned and closed: %s", p)
			}
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("not a regular file: %s", p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	have := make(map[string]bool, len(names))
	for _, n := range names {
		have[n] = true
	}
	total := sha256.New()
	for _, n := range names {
		if strings.Contains(n, "\n") {
			return "", fmt.Errorf("file name with newline")
		}
		if path.Base(n) == "go.mod" && have[path.Dir(n)+"/_go.mod"] || n == "go.mod" && have["_go.mod"] {
			same, err := sameBytes(filepath.Join(dir, filepath.FromSlash(n)), filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(n, "go.mod")+"_go.mod")))
			if err != nil || !same {
				return "", fmt.Errorf("go.mod differs from its _go.mod: %s", n)
			}
			continue
		}
		f, err := os.Open(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil {
			return "", err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(total, "%x  %s\n", h.Sum(nil), prefix+"/"+n)
	}
	return "h1:" + base64.StdEncoding.EncodeToString(total.Sum(nil)), nil
}

func sameBytes(a, b string) (bool, error) {
	x, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	y, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(x, y), nil
}
