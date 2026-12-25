package agent

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

// Linux pressure is optional. Use both windows to avoid reacting to a
// single spike. The controller still accounts for the actual reservations.
type admissionPressure string

const (
	normalLoad admissionPressure = ""
	paceClaims admissionPressure = "paced"
	oneAttempt admissionPressure = "single"
)

// pressureAverage is the smaller of the 10 and 60 second percentages.
// Missing, truncated or malformed readings impose no new limit.
func pressureAverage(data []byte, class string) float64 {
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != class {
			continue
		}
		short, long := -1.0, -1.0
		for _, field := range fields[1:] {
			key, value, ok := strings.Cut(field, "=")
			if !ok || (key != "avg10" && key != "avg60") {
				continue
			}
			v, err := strconv.ParseFloat(value, 64)
			if err != nil || !(v >= 0 && v <= 100) {
				return 0
			}
			if key == "avg10" {
				short = v
			} else {
				long = v
			}
		}
		return max(0, min(short, long))
	}
	return 0
}

func pressureOf(cpu, memory []byte) admissionPressure {
	// CPU: at least one runnable task waiting. Memory: all non-idle tasks
	// stalled. Both are percentages of time, not CPU or memory use.
	queue := pressureAverage(cpu, "some")
	stalled := pressureAverage(memory, "full")
	switch {
	case queue >= 85 || stalled >= 20:
		return oneAttempt
	case queue >= 50 || stalled >= 5:
		return paceClaims
	default:
		return normalLoad
	}
}

func hostPressure() admissionPressure {
	if runtime.GOOS != "linux" {
		return normalLoad
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(name)
		if err != nil {
			return nil
		}
		return b
	}
	return pressureOf(read("/proc/pressure/cpu"), read("/proc/pressure/memory"))
}

// cpu_cores is an admission budget, not a count of unoccupied CPUs. The
// controller deducts every held reservation and applies the memory and
// disk budgets too. Never withdraw running leases or report a zero budget.
func (p admissionPressure) budget(cores, active int) int {
	switch p {
	case oneAttempt:
		return 1
	case paceClaims:
		return min(cores, active+1)
	default:
		return cores
	}
}
