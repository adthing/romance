//go:build !windows

package config

import "os"

// Places lists where to start looking for a folder: the user's own, where drives
// appear, then everything.
func Places() (out []string) {
	if h, err := os.UserHomeDir(); err == nil {
		out = append(out, h)
	}
	for _, p := range []string{"/Volumes", "/media", "/run/media", "/mnt", "/"} {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
}
