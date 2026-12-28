//go:build unix

package skeleupdate

import (
	"os"
	"syscall"
)

func trustedTempDirOwner(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && (stat.Uid == 0 || stat.Uid == uint32(os.Geteuid()))
}
