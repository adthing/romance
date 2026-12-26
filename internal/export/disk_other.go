//go:build !linux && !darwin && !windows

package export

func freeSpace(string) int64 { return -1 } // unknown

func totalSpace(string) int64 { return -1 }
func maxFile(string) int64    { return 1<<32 - 1 }
func isMount(string) bool     { return false }
