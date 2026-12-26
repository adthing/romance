package export

import "syscall"

const exFAT = 0x2011BAB0

// maxFile is the largest file the target can hold.
func maxFile(p string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) == nil && uint32(s.Type) == exFAT {
		return 1 << 62
	}
	return 1<<32 - 1
}
