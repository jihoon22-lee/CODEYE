package modelid_test

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/modelid"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// corpus holds names a configuration may carry. The credential-shaped ones are
// assembled from parts so no key-shaped literal is stored in the repository.
func corpus() map[string]bool {
	sk := "s" + "k-"
	gh := "gh" + "p_"
	ghs := "gh" + "s_"
	long := strings.Repeat("a1", 12)
	pem := "-----" + "BEGIN "
	return map[string]bool{
		"local/model":                                true,
		"local/vendor/model:free":                    true,
		"local/name:tag":                             true,
		"router/vendor/some-model":                   true,
		"local/token-model":                          true,
		"local/key-model":                            true,
		"local/secret-ish":                           true,
		"local/sk-short":                             true,
		"local/ask-" + long:                          true,
		"local/" + sk + "abc":                        true,
		"local/vendor/" + sk + "proj-abc123def456":   false,
		"local/" + sk + long:                         false,
		"local/vendor/" + sk + long + "/x":           false,
		"local/m " + sk + long:                       false,
		"local/m:" + sk + long:                       false,
		"local/" + gh + long + long:                  false,
		"local/v/" + ghs + long + long:               false,
		"local/" + gh + "short":                      true,
		"local/" + pem + "RSA PRIVATE" + " KEY-----": false,
		"local/authorization:bearer abcdefgh12":      false,
		"local/Authorization:Bearer abcdefgh12":      false,
	}
}

func TestValidMatchesRecordModelIdentity(t *testing.T) {
	for name := range corpus() {
		if got, want := modelid.Valid(name), record.ValidModelIdentity(name); got != want {
			t.Errorf("%q: modelid.Valid=%v record.ValidModelIdentity=%v", name, got, want)
		}
	}
}

func TestValidRefusesCredentialShapedNames(t *testing.T) {
	for name, ok := range corpus() {
		if ok {
			continue
		}
		if modelid.Valid(name) {
			t.Errorf("%q must be refused", name)
		}
	}
	for name, ok := range corpus() {
		if ok && !modelid.Valid(name) {
			t.Errorf("%q must be accepted", name)
		}
	}
}
