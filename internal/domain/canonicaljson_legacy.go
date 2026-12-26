//go:build !goexperiment.jsonv2

package domain

// CanonicalJSONInPlace accepts ownership of b. The legacy encoder always
// writes a separate result.
func CanonicalJSONInPlace(b []byte) ([]byte, error) {
	return CanonicalJSON(b)
}
