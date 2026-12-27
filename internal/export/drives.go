package export

import (
	"slices"

	"romance/internal/config"
)

// Drive is a connected drive that could be a device's card.
type Drive struct {
	Path        string
	Free, Total int64
}

// Drives lists the removable drives connected now. It leaves out those a device
// can't use, such as one holding the library.
func Drives(cfg *config.Config) (out []Drive) {
	paths := removable()
	slices.Sort(paths)
	for _, p := range slices.Compact(paths) {
		if checkPath(cfg, p) != nil {
			continue
		}
		// An empty card reader has a drive letter on Windows, but no size.
		if d := (Drive{p, freeSpace(p), totalSpace(p)}); d.Total > 0 {
			out = append(out, d)
		}
	}
	return out
}
