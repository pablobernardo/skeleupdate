//go:build darwin || linux

package install

import (
	"errors"
	"os"

	"github.com/pablobernardo/skeleupdate/internal/release"
)

// ErrLayout reports an inconsistent installation layout.
var ErrLayout = errors.New("skeleupdate: inconsistent installation layout")

// Entry checks the type of an installation entry without following a symlink.
func Entry(path string, kind os.FileMode) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && info.Mode().Type() != kind {
		return nil, ErrLayout
	}
	return info, err
}

// InstallationTag reports whether tag is a full version that fits in a path component.
func InstallationTag(tag string) bool {
	return len(tag) <= 255 && release.FullVersion(tag) != ""
}
