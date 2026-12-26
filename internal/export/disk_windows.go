package export

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	getDiskFreeSpaceEx   = kernel32.NewProc("GetDiskFreeSpaceExW")
	getVolumePathName    = kernel32.NewProc("GetVolumePathNameW")
	getVolumeInformation = kernel32.NewProc("GetVolumeInformationW")
)

func diskSpace(p string) (free, total int64) {
	name, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return -1, -1
	}
	var f, t uint64
	if ok, _, _ := getDiskFreeSpaceEx.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&t)), 0); ok == 0 {
		return -1, -1
	}
	return int64(f), int64(t)
}

func freeSpace(p string) int64 {
	free, _ := diskSpace(p)
	return free
}

func totalSpace(p string) int64 {
	_, total := diskSpace(p)
	return total
}

// volume returns the top folder of the drive holding p, such as E:\, or "".
func volume(p string) string {
	name, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	buf := make([]uint16, len(p)+syscall.MAX_PATH)
	if ok, _, _ := getVolumePathName.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// maxFile is the largest file the target can hold.
func maxFile(p string) int64 {
	root, err := syscall.UTF16PtrFromString(volume(p))
	if err != nil {
		return 1<<32 - 1
	}
	fs := make([]uint16, syscall.MAX_PATH+1)
	ok, _, _ := getVolumeInformation.Call(uintptr(unsafe.Pointer(root)), 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&fs[0])), uintptr(len(fs)))
	if ok != 0 && strings.EqualFold(syscall.UTF16ToString(fs), "exFAT") {
		return 1 << 62
	}
	return 1<<32 - 1
}

func isMount(p string) bool {
	v := volume(p)
	return v != "" && strings.EqualFold(filepath.Clean(v), filepath.Clean(p))
}
