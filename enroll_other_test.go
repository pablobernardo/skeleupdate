//go:build !darwin || !arm64 || !cgo || ios

package skeleupdate_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	su "github.com/pablobernardo/skeleupdate"
)

func TestEnrollLocalUnsupported(t *testing.T) {
	root := t.TempDir()
	cfg := su.InstallConfig{
		InspectConfig: su.InspectConfig{
			Product: "demo", Executable: "demo",
			Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo"),
		},
		AssetName: func(tag, platform string) string {
			t.Fatal("unsupported enrollment called the asset selector")
			return ""
		},
	}
	if err := su.EnrollLocal(t.Context(), cfg, "v1.0.0", filepath.Join(root, "distribution")); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("EnrollLocal = %v; want errors.ErrUnsupported", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("unsupported enrollment left entries: %v, %v", entries, err)
	}
}
