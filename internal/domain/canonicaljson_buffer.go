//go:build goexperiment.jsonv2

package domain

import (
	"bytes"
	"encoding/json/jsontext"
	"io"
)

// CanonicalJSONInPlace is CanonicalJSON for a caller that gives up its
// input buffer. The result may reuse it. Keep the original implementation
// for normalization and errors outside the formatter's common subset.
func CanonicalJSONInPlace(b []byte) ([]byte, error) {
	if canOrderObject(b) {
		v := jsontext.Value(b)
		// The default preserves number spellings. Only reorder members
		// and normalize strings, including line and paragraph separators.
		if err := v.Format(jsontext.ReorderRawObjects(true), jsontext.EscapeForJS(true)); err == nil {
			return v, nil
		}
	}
	return CanonicalJSON(b)
}

// Check the same depth limit without building a tree. The formatter sorts
// keys by UTF-16 code units, while CanonicalJSON sorts by UTF-8 bytes. The
// two orders agree for keys entirely in the basic multilingual plane.
// Supplementary characters in values have no bearing on key order.
func canOrderObject(b []byte) bool {
	d := jsontext.NewDecoder(bytes.NewBuffer(b))
	if d.PeekKind() != jsontext.KindBeginObject {
		return false
	}
	for {
		t, err := d.ReadToken()
		depth := d.StackDepth()
		if err != nil || depth > maxJSONDepth {
			return false
		}
		if depth == 0 {
			_, err := d.ReadToken()
			return err == io.EOF
		}
		if t.Kind() != jsontext.KindString {
			continue
		}
		// The name is the odd token in each name/value pair.
		if kind, n := d.StackIndex(depth); kind == jsontext.KindBeginObject && n%2 == 1 {
			for _, r := range t.String() {
				if r > 0xffff {
					return false
				}
			}
		}
	}
}
