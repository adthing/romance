package export

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestDisk(t *testing.T) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("disk details are unknown here")
	}
	dir := t.TempDir()
	if free, total := freeSpace(dir), totalSpace(dir); free <= 0 || total < free {
		t.Errorf("%d free of %d", free, total)
	}
	if n := maxFile(dir); n < 1<<32-1 {
		t.Errorf("largest file is %d", n)
	}
	if isMount(dir) {
		t.Error("an ordinary folder looks like a drive")
	}
	gone := filepath.Join(dir, "gone")
	if freeSpace(gone) != -1 || totalSpace(gone) != -1 {
		t.Error("a missing folder has a size")
	}
}

func TestSystemRoot(t *testing.T) {
	root, other := "/", "/media/card"
	if runtime.GOOS == "windows" {
		t.Setenv("SystemDrive", "C:")
		root, other = `c:\`, `E:\`
	}
	if !isSystemRoot(root) || isSystemRoot(other) {
		t.Errorf("%s: %v, %s: %v", root, isSystemRoot(root), other, isSystemRoot(other))
	}
}
