//go:build !unix

package skeleupdate

import "os"

// Fail closed where Unix owner information is unavailable.
func trustedTempDirOwner(os.FileInfo) bool { return false }
