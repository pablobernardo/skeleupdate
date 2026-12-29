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
	cfg, policy := workspaceFixture(t)
	versions := filepath.Join(cfg.Home, "versions")
	// Inherit a real ACE at mkdir time; production never invokes chmod.
	out, err := exec.Command("/bin/chmod", "+a", "group:everyone allow list,directory_inherit", versions).CombinedOutput()
	if err != nil {
		t.Fatalf("set inheritable fixture ACL: %v: %s", err, out)
	}
	// Recreate the signed active directory under the inheritable ACE.
	active := filepath.Join(versions, policy.release.Tag)
	old := active + "-original"
	mustWorkspace(t, os.Rename(active, old))
	mustWorkspace(t, os.Mkdir(active, 0700))
	entries, err := os.ReadDir(old)
	mustWorkspace(t, err)
	for _, entry := range entries {
		mustWorkspace(t, os.Rename(filepath.Join(old, entry.Name()), filepath.Join(active, entry.Name())))
	}
	mustWorkspace(t, os.Remove(old))
	before := snapshotEvidenceFixture(t, filepath.Dir(cfg.Home))
	check := func() {
		t.Helper()
		if err := withTestScratch(t, cfg, policy, unexpectedWorkspace(t)); !errors.Is(err, os.ErrPermission) {
			t.Errorf("ACL returned %v, want permission error", err)
		}
		assertWorkspacePreserved(t, cfg, before)
	}
	check()
	// Remove only the source ACE. The active directory still has its copy.
	out, err = exec.Command("/bin/chmod", "-N", filepath.Join(cfg.Home, "versions")).CombinedOutput()
	if err != nil {
		t.Fatalf("remove source fixture ACL: %v: %s", err, out)
	}
	check()
}
