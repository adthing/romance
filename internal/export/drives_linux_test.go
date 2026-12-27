package export

import (
	"slices"
	"testing"
)

func TestCardMounts(t *testing.T) {
	const info = `46 1 252:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw
90 46 8:17 / /media/you/MY\040CARD rw,nosuid shared:2 - vfat /dev/sdb1 rw
91 46 8:18 / /run/media/you/SD rw - exfat /dev/sdc1 rw
92 46 0:50 / /media/you/nas rw - cifs //nas/roms rw
93 46 0:51 / /media/you/ssh rw - fuse.sshfs nas:/ rw
broken line
`
	if got, want := cardMounts(info), []string{"/media/you/MY CARD", "/run/media/you/SD"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
