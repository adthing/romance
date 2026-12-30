package config

import (
	"os"
	"syscall"
)

// Places lists where to start looking for a folder: the user's own, then every
// drive. It doesn't open the drives, because a disconnected one can take long.
func Places() (out []string) {
	if h, err := os.UserHomeDir(); err == nil {
		out = append(out, h)
	}
	mask, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives").Call()
	for i := range 26 {
		if mask&(1<<i) != 0 {
			out = append(out, string(rune('A'+i))+`:\`)
		}
	}
	return out
}
