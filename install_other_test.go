//go:build !darwin && !linux

package skeleupdate_test

import (
	"errors"
	"testing"

	su "github.com/pablobernardo/skeleupdate"
)

func TestInspectUnsupported(t *testing.T) {
	cfg := su.InspectConfig{}
	if status, err := su.Inspect(cfg); status != 0 || err != errors.ErrUnsupported {
		t.Errorf("Inspect() = %v, %v; want zero status and errors.ErrUnsupported", status, err)
	}
	if info, err := su.InspectInstallation(cfg); info != (su.InstallationInfo{}) || err != errors.ErrUnsupported {
		t.Errorf("InspectInstallation() = %+v, %v; want zero result and errors.ErrUnsupported", info, err)
	}
	if info, compatible, err := su.InspectForUpdate(cfg); info != (su.InstallationInfo{}) || compatible || err != errors.ErrUnsupported {
		t.Errorf("InspectForUpdate() = %+v, %v, %v; want zero result, false and errors.ErrUnsupported", info, compatible, err)
	}
}
