package export

import (
	"os"
	"path/filepath"
)

// removable lists /Volumes. The system's own volume is only a link there, so
// it isn't included.
func removable() (out []string) {
	es, _ := os.ReadDir("/Volumes")
	for _, e := range es {
		if p := filepath.Join("/Volumes", e.Name()); e.IsDir() && isMount(p) {
			out = append(out, p)
		}
	}
	return out
}
