package instance

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TC-508: the retention section takes off, report or apply with bounded
// period and age; absent fields are the defaults (report, 24 h, 30 days),
// which add no flag to the controller and agent command lines (an existing
// configuration starts the same processes as before).
func TestRetentionConfig(t *testing.T) {
	base := `{"schema_version": "0.1", "state_dir": ` + q(filepath.Join(t.TempDir(), "state"))
	c, err := Parse([]byte(base+`}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if e := c.Retention.Effective(); e.Mode != "report" || e.EveryHours != 24 || e.OlderThanDays != 30 {
		t.Fatalf("defaults %+v", e)
	}
	if args := c.Retention.Args(); len(args) != 0 {
		t.Fatalf("default args %v", args)
	}
	c, err = Parse([]byte(base+`, "retention": {"mode": "apply", "every_hours": 6, "older_than_days": 14}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if args := c.Retention.Args(); !slices.Equal(args, []string{"--retention-mode", "apply", "--retention-every", "6h", "--retention-older-than", "336h"}) {
		t.Fatalf("args %v", args)
	}
	for _, bad := range []string{`{"mode": "always"}`, `{"every_hours": 721}`, `{"every_hours": -1}`, `{"older_than_days": 36501}`, `{"older_than_days": 99999999999999999999}`, `{"every_hours": 9223372036854775807}`, `{"keep": 1}`} {
		if _, err := Parse([]byte(base+`, "retention": `+bad+`}`), nil); err == nil {
			t.Errorf("%s accepted", bad)
		} else if strings.Contains(err.Error(), "always") {
			t.Errorf("%s: value echoed: %v", bad, err)
		}
	}
}
