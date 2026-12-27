package export

import (
	"syscall"
	"unsafe"
)

var (
	getLogicalDrives = kernel32.NewProc("GetLogicalDrives")
	getDriveType     = kernel32.NewProc("GetDriveTypeW")
)

func removable() (out []string) {
	const driveRemovable = 2
	mask, _, _ := getLogicalDrives.Call()
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		p := string(rune('A'+i)) + `:\`
		name, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			continue
		}
		if t, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(name))); t == driveRemovable {
			out = append(out, p)
		}
	}
	return out
}
