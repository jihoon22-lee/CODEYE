package analysis

import (
	"context"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// TreeScanner is a secrets analyzer that can scan a directory outside the
// snapshot: the merge-base text of a pull request's changed files, which
// the acquisition writes before the review may send their removed lines
// (A116, source.BaseScanner). It runs with the configuration of its head
// scan and only through runner.
type TreeScanner interface {
	// Reads reports whether the analyzer reads a file at path p of a tree
	// it scans.
	Reads(p string) bool
	// MaxFileBytes is the largest file it reads as one piece
	// (source.BaseScanner).
	MaxFileBytes() int64
	// ScanTree scans tree, inside work (a scratch directory it may write),
	// within timeout.
	ScanTree(ctx context.Context, runner executor.Runner, work, tree string, timeout time.Duration) source.BaseScanRun
}

// TreeScannerSource is a handler that holds the node's secrets analyzer;
// TreeScanner is nil when none is configured.
type TreeScannerSource interface {
	TreeScanner() TreeScanner
}

// Unwrapper is a handler that wraps another.
type Unwrapper interface {
	Unwrap() Handler
}

// TreeScannerOf is the secrets analyzer of h or of a handler h wraps; nil
// when there is none.
func TreeScannerOf(h Handler) TreeScanner {
	for range 16 {
		if s, ok := h.(TreeScannerSource); ok {
			return s.TreeScanner()
		}
		u, ok := h.(Unwrapper)
		if !ok {
			return nil
		}
		h = u.Unwrap()
	}
	return nil
}
