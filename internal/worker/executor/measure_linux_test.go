//go:build codeye_measure && linux

package executor

import (
	"fmt"
	"os"
	"testing"
)

func TestMeasureCleanup(t *testing.T) {
	count := 30
	if os.Getenv("CODEYE_TEST_CANCEL_COUNT") == "1000" {
		count = 1000
	}
	for range count {
		fmt.Printf("MEASURE {\"ms\":%f,\"pids\":3}\n", float64(cancelProcessTree(t))/1e6)
	}
}
