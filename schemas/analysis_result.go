// Package schemas embeds the schemas the platform reads while it runs.
package schemas

import _ "embed"

// AnalysisResult is the result form of the thirteen analysis stages
// (analysis-result.schema.json).
//
//go:embed analysis-result.schema.json
var AnalysisResult []byte
