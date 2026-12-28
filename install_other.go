//go:build !darwin || !arm64 || !cgo || ios

package skeleupdate

import (
	"context"
	"errors"
)

func install(context.Context, InstallConfig, string) error {
	return errors.ErrUnsupported
}

func recoverInstallation(context.Context, InstallConfig) error {
	return errors.ErrUnsupported
}
