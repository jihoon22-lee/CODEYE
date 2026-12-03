package gobuildcache

import (
	"os"
	"strings"
)

// BootID identifies the running boot of the host ("" if unknown): a
// change since the agent's last orderly stop means the host restarted.
func BootID() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
