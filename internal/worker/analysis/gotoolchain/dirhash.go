package gotoolchain

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DirHash is the "h1:" hash the go command records for an extracted module
// without the go.mod files of nested modules (the hash of the sorted "<sha256>  <name>" lines of its files, names under
// module@version/), recomputed from the files on disk.
func DirHash(dir, prefix string) (string, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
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
		// The go command puts the go.mod files of nested modules back after
		// it unpacks a toolchain, though the zip the recorded hash covers
		// has none of them, so they cannot be part of the comparison.
		if d.Name() == "go.mod" {
			return nil
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	total := sha256.New()
	for _, n := range names {
		if strings.Contains(n, "\n") {
			return "", fmt.Errorf("file name with newline")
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
