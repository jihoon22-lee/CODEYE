//go:build windows

package instance

import "os"

func openTokenFile(path string) (*os.File, error) { return os.Open(path) }
