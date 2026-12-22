package agent

import (
	"errors"
	"strings"
	"testing"
)

// --model-effort is checked when the agent starts, not at each message.
func TestModelEffortIsCheckedAtStart(t *testing.T) {
	start := func(effort string) error {
		_, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), Workers: 1, ModelEffort: effort})
		return err
	}
	var exit *ExitError
	if err := start("extreme"); !errors.As(err, &exit) || exit.Code != ExitUsage || !strings.HasPrefix(exit.Msg, "--model-effort must be one of") {
		t.Errorf("unknown effort: %v", err)
	}
	if err := start("high"); err != nil {
		t.Errorf("known effort: %v", err)
	}
}
