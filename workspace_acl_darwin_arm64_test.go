//go:build cgo

package skeleupdate

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPreparationRejectsInheritedACL(t *testing.T) {
	cfg := workspaceFixture(t, func(versions string) {
		// Inherit a real ACE at mkdir time; production never invokes chmod.
		out, err := exec.Command("/bin/chmod", "+a", "group:everyone allow list,directory_inherit", versions).CombinedOutput()
		if err != nil {
			t.Fatalf("set inheritable fixture ACL: %v: %s", err, out)
		}
	})
	check := func() {
		t.Helper()
		if err := withPreparationDir(cfg, unexpectedWorkspace(t)); !errors.Is(err, os.ErrPermission) {
			t.Errorf("ACL returned %v, want permission error", err)
		}
		assertWorkspacePreserved(t, cfg)
	}
	check()
	// Remove only the source ACE. The active directory still has its copy.
	out, err := exec.Command("/bin/chmod", "-N", filepath.Join(cfg.Home, "versions")).CombinedOutput()
	if err != nil {
		t.Fatalf("remove source fixture ACL: %v: %s", err, out)
	}
	check()
}
