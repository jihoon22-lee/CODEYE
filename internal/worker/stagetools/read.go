package stagetools

import (
	"context"
	"encoding/json"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// The read tools' names.
const (
	ToolListFiles = "list_files"
	ToolReadFile  = "read_file"
	ToolSearch    = "search"
)

// RefuseNotServed is the code of a tool that is offered but has nothing
// behind it yet.
const RefuseNotServed = "not_served"

// readSet reads the analysis's snapshot: the project as it was received,
// not the working copy the commands change.
type readSet struct{ src explore.Source }

// NewReadSet offers the files of src: list_files, read_file and search.
// src decides which file a model may see.
func NewReadSet(src explore.Source) Toolset { return &readSet{src: src} }

func (r *readSet) Definitions() []Definition {
	return []Definition{
		{Name: ToolListFiles, Description: "List the project's files.", InputSchema: object(nil, props{
			"path_prefix": str("Only files at or below this path. Omit for all."),
			"glob":        str("Only files whose path matches, for example src/**/*.py."),
		})},
		{Name: ToolReadFile, Description: "Read lines of one file of the project.", InputSchema: object([]string{"path"}, props{
			"path":       str("File path from the project's top directory."),
			"start_line": integer(1, 0, "First line, counted from 1. Omit for the start of the file."),
			"end_line":   integer(1, 0, "Last line wanted. Omit for as much as one read returns."),
		})},
		{Name: ToolSearch, Description: "Find lines in the project's files.", InputSchema: object([]string{"pattern"}, props{
			"pattern":     str("What to find: a regular expression, or exact text when literal is true."),
			"literal":     boolean("Take pattern as exact text."),
			"path_prefix": str("Only files at or below this path."),
			"glob":        str("Only files whose path matches, for example **/*.ts."),
		})},
	}
}

func (r *readSet) Call(_ context.Context, name string, _ json.RawMessage) Result {
	return Refused(RefuseNotServed, name)
}
