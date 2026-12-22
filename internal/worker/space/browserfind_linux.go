package space

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
)

// browserFinder is the Chromium of this node and what a space has to show
// for it.
type browserFinder struct {
	// executable is "" when the node has none a space can run; missing says
	// why.
	executable string
	missing    string
	dir        string // to show, "" when the system trees hold it
}

func (f *browserFinder) any() bool { return f.executable != "" }

func (f *browserFinder) shown() []string {
	if f.dir == "" {
		return nil
	}
	return []string{f.dir}
}

// browserNames are the programs looked for in PATH.
var browserNames = []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "chrome"}

// packagedBrowsers are where distributions put the program their launcher
// script starts.
var packagedBrowsers = []string{"/usr/lib/chromium/chromium", "/usr/lib64/chromium-browser/chromium-browser", "/usr/lib/chromium-browser/chromium-browser", "/opt/google/chrome/chrome"}

// newBrowserFinder takes the operator's executable, or else the first of
// PATH, the distributions' places and the caches of Playwright and
// Puppeteer that a space can show and run.
func newBrowserFinder(set, pathList, home string, sight sight) *browserFinder {
	if set != "" {
		if f, ok := usableBrowser(set, sight); ok {
			return f
		}
		return &browserFinder{missing: "the browser set for this node cannot run in a space"}
	}
	var candidates []string
	for _, name := range browserNames {
		for _, dir := range filepath.SplitList(pathList) {
			if filepath.IsAbs(dir) {
				candidates = append(candidates, filepath.Join(dir, name))
			}
		}
	}
	candidates = append(candidates, packagedBrowsers...)
	if home != "" {
		for _, pattern := range []string{"ms-playwright/chromium-*/chrome-linux*/chrome", "ms-playwright/chromium_headless_shell-*/chrome-*/*headless*shell", "puppeteer/chrome/linux-*/chrome-linux64/chrome"} {
			found, _ := filepath.Glob(filepath.Join(home, ".cache", pattern))
			slices.SortStableFunc(found, func(a, b string) int { return cmp.Compare(revision(b), revision(a)) })
			candidates = append(candidates, found...)
		}
	}
	for _, c := range candidates {
		if f, ok := usableBrowser(c, sight); ok {
			return f
		}
	}
	return &browserFinder{missing: "this node has no Chromium or Chrome a space can run"}
}

var cachedBuild = regexp.MustCompile(`/(?:ms-playwright/[^/]*|puppeteer/chrome/linux)-(\d+)[^/]*/`)

// revision is the number in the name of the cache's directory for one build:
// the newest is tried first.
func revision(p string) int {
	n := 0
	if m := cachedBuild.FindStringSubmatch(p); m != nil {
		n, _ = strconv.Atoi(m[1])
	}
	return n
}

// usableBrowser resolves a launcher to the program itself. A launcher
// script of a snap needs the snap service, which a space does not have.
func usableBrowser(p string, sight sight) (*browserFinder, bool) {
	real, ok := executableFile(p)
	if !ok || filepath.Base(real) == "snap" {
		return nil, false
	}
	if head := fileHead(real); !bytes.HasPrefix(head, []byte("\x7fELF")) {
		if bytes.Contains(head, []byte("/snap/")) {
			return nil, false
		}
		// Chrome's script starts the program beside it.
		if beside, ok := executableFile(filepath.Join(filepath.Dir(real), "chrome")); ok {
			real = beside
		}
	}
	if inSystem(real) {
		return &browserFinder{executable: real}, true
	}
	dir := filepath.Dir(real)
	if !sight.allows(dir) {
		return nil, false
	}
	return &browserFinder{executable: real, dir: dir}, true
}

func fileHead(p string) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	b := make([]byte, 4096)
	n, _ := f.Read(b)
	return b[:n]
}
