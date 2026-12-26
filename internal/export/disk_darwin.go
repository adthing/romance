package export

import "syscall"

// maxFile is the largest file the target can hold.
func maxFile(p string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) != nil {
		return 1<<32 - 1
	}
	var name []byte
	for _, c := range s.Fstypename {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	if string(name) == "exfat" {
		return 1 << 62
	}
	return 1<<32 - 1
}
