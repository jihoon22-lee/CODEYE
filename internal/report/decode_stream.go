//go:build !goexperiment.jsonv2

package report

import (
	"bytes"
	"encoding/json"
)

// Keep the same strict single-document contract with the legacy decoder.
func decodeDocument(body []byte, out *Report) error {
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil || !json.Valid(body) {
		return ErrNotDocument
	}
	return nil
}
