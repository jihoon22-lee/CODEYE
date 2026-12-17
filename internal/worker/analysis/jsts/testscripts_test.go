package jsts_test

import (
	"reflect"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jsts"
)

func TestSelectTestScripts(t *testing.T) {
	for name, tc := range map[string]struct {
		scripts map[string]string
		want    []jsts.TestScript
	}{
		"none":              {map[string]string{"build": "tsc"}, nil},
		"blank":             {map[string]string{"test": "  "}, nil},
		"unit prefers unit": {map[string]string{"test:unit": "jest", "test": "mocha"}, []jsts.TestScript{{Kind: jsts.TestUnit, Name: "test:unit", Command: "jest"}}},
		"same command once": {map[string]string{"test": "jest", "test:integration": "jest"}, []jsts.TestScript{{Kind: jsts.TestUnit, Name: "test", Command: "jest"}}},
		"aggregate skipped": {map[string]string{"test": "npm run test:e2e && true", "test:e2e": "playwright test"}, []jsts.TestScript{{Kind: jsts.TestE2E, Name: "test:e2e", Command: "playwright test"}}},
		"three kinds":       {map[string]string{"test": "a", "test:module": "b", "e2e": "c"}, []jsts.TestScript{{Kind: jsts.TestUnit, Name: "test", Command: "a"}, {Kind: jsts.TestModule, Name: "test:module", Command: "b"}, {Kind: jsts.TestE2E, Name: "e2e", Command: "c"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := jsts.SelectTestScripts(tc.scripts); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
