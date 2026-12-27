package export

import (
	"os"
	"strconv"
	"strings"
)

func removable() []string {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	return cardMounts(string(b))
}

// cardMounts finds the folders where desktops mount cards. Network drives are
// left out: asking one that is unreachable for its size would hang.
func cardMounts(mountinfo string) (out []string) {
	for line := range strings.Lines(mountinfo) {
		before, after, ok := strings.Cut(line, " - ")
		f, fs := strings.Fields(before), strings.Fields(after)
		if !ok || len(f) < 5 || len(fs) == 0 {
			continue
		}
		p, t := unescape(f[4]), fs[0]
		if !strings.HasPrefix(p, "/media/") && !strings.HasPrefix(p, "/run/media/") {
			continue
		}
		if strings.HasPrefix(t, "nfs") || strings.HasPrefix(t, "smb") || t == "cifs" || t == "autofs" || t == "fuse.sshfs" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// unescape undoes the kernel's octal codes, such as \040 for a space.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
