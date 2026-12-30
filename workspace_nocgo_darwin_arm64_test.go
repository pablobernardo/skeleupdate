//go:build !cgo

package skeleupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

func TestPreparationWithoutCGO(t *testing.T) {
	root := t.TempDir()
	cfg := InspectConfig{
		Product:    "demo",
		Executable: "demo",
		Home:       filepath.Join(root, "home"),
		Launcher:   filepath.Join(root, "demo"),
	}
	err := withLockedInstallation(t.Context(), cfg, func(installation.Transaction) error {
		t.Error("preparation without cgo reached the callback")
		return nil
	})
	if !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("withLockedInstallation() = %v, want errors.ErrUnsupported", err)
	}
	if path, err := installation.PrepareVersion(t.Context(), cfg.Home, installation.PreparedPolicy{}, nil, acquisitionErrors()); path != "" || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("prepareInstallationVersion() = %q, %v; want empty path and errors.ErrUnsupported", path, err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Errorf("preparation changed the empty fixture: entries %v, error %v", entries, err)
	}
}
