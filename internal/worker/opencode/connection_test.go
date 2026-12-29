package opencode

import "testing"

func TestProviderConnectionIdentity(t *testing.T) {
	a := connectionDigest("first", "https://api.example/v1")
	if len(a) != 64 || a != connectionDigest("second", "https://API.example:443/alias") {
		t.Fatal("a provider alias received a separate allowance")
	}
	if a == connectionDigest("first", "https://api.example:8080/v1") || connectionDigest("one", "") == connectionDigest("two", "") {
		t.Fatal("different endpoints conflated")
	}
}
