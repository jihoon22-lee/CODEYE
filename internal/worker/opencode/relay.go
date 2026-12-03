package opencode

import (
	"encoding/json"
	"errors"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// RelayRoute is the non-secret part of a relay descriptor that decides what
// answers a call: the upstream model and the API the relay serves. Its
// local address and token change with every relay start and are left out.
func RelayRoute(path string) (model, toolRoundTrips string, err error) {
	r, err := readRelay(path)
	if err != nil {
		return "", "", err
	}
	return r.Model, r.ToolRoundTrips, nil
}

// readRelay reads the QA relay's ready file: a private regular file of at
// most 4096 bytes.
func readRelay(path string) (*executor.LocalModelRelay, error) {
	bad := errors.New("invalid relay descriptor")
	b, err := readPrivate(path, 4096)
	if err != nil {
		return nil, bad
	}
	var r executor.LocalModelRelay
	if json.Unmarshal(b, &r) != nil {
		return nil, bad
	}
	return &r, nil
}
