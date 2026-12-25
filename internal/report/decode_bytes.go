//go:build goexperiment.jsonv2

package report

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
)

// Decode the complete byte slice with the same options as a strict
// encoding/json Decoder. A stream decoder buffers the whole revision again.
func decodeDocument(body []byte, out *Report) error {
	return jsonv2.Unmarshal(body, out, json.DefaultOptionsV1(), jsonv2.RejectUnknownMembers(true))
}
