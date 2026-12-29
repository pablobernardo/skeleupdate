//go:build !darwin || !arm64 || !cgo || ios

package skeleupdate_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pablobernardo/skeleupdate"
)

func TestInstallAndRecoverUnsupported(t *testing.T) {
	root := t.TempDir()
	cfg := skeleupdate.InstallConfig{
		InspectConfig: skeleupdate.InspectConfig{
			Product: "demo", Executable: "demo",
			Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo"),
		},
		AssetName: func(tag, platform string) string {
			t.Fatal("unsupported operation called the asset selector")
			return ""
		},
	}
	if err := skeleupdate.Install(t.Context(), cfg, "v1.0.0"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Install = %v; want errors.ErrUnsupported", err)
	}
	if err := skeleupdate.Update(t.Context(), cfg, "v1.0.0", "v2.0.0"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Update = %v; want errors.ErrUnsupported", err)
	}
	if err := skeleupdate.Recover(t.Context(), cfg); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Recover = %v; want errors.ErrUnsupported", err)
	}
	if err := skeleupdate.Rollback(t.Context(), cfg, "v2.0.0", "v1.0.0"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Rollback = %v; want errors.ErrUnsupported", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("unsupported operations left entries: %v, %v", entries, err)
	}
}
