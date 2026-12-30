//go:build !cgo

package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/download"
)

func TestPreparationWithoutCGO(t *testing.T) {
	root := t.TempDir()
	cfg := Layout{
		Product:    "demo",
		Executable: "demo",
		Home:       filepath.Join(root, "home"),
		Launcher:   filepath.Join(root, "demo"),
	}
	err := WithTransaction(t.Context(), cfg, download.Errors{}, func(Transaction) error {
		t.Error("preparation without cgo reached the callback")
		return nil
	})
	if !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("WithTransaction() = %v, want errors.ErrUnsupported", err)
	}
	if path, err := prepareVersion(t.Context(), cfg.Home, PreparedPolicy{}, nil, download.Errors{}); path != "" || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("prepareVersion() = %q, %v; want empty path and errors.ErrUnsupported", path, err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Errorf("preparation changed the empty fixture: entries %v, error %v", entries, err)
	}
}
