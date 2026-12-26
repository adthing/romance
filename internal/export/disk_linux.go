package export

import (
	"os"
	"path/filepath"
	"syscall"
)

const exFAT = 0x2011BAB0

func freeSpace(p string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) != nil {
		return -1
	}
	return int64(s.Bavail) * int64(s.Bsize)
}

func totalSpace(p string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) != nil {
		return -1
	}
	return int64(s.Blocks) * int64(s.Bsize)
}

// maxFile is the largest file the target can hold.
func maxFile(p string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) == nil && uint32(s.Type) == exFAT {
		return 1 << 62
	}
	return 1<<32 - 1
}

func isMount(p string) bool {
	a, err := os.Stat(p)
	if err != nil {
		return false
	}
	b, err := os.Stat(filepath.Dir(filepath.Clean(p)))
	if err != nil {
		return false
	}
	x, ok1 := a.Sys().(*syscall.Stat_t)
	y, ok2 := b.Sys().(*syscall.Stat_t)
	return ok1 && ok2 && x.Dev != y.Dev
}
