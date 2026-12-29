// Package guide embeds the analysis guide: the common text, one text for each
// of the thirteen stages and stages.json, which names what a stage receives
// and records. The same files are handed to a model outside the platform
// (docs/DECISIONS.md A200).
package guide

import "embed"

// Files holds the guide as it is in the repository. The result checker for
// use outside the platform (check_result.py) is not part of a prompt.
//
//go:embed stages.json *.md roles/*.md
var Files embed.FS
