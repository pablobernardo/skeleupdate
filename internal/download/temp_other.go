//go:build !unix

package download

import "os"

// Fail closed where Unix owner information is unavailable.
func trustedTempDirOwner(os.FileInfo) bool { return false }
