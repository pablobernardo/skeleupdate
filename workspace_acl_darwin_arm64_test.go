//go:build cgo

package skeleupdate

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/testfixture"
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
	active := filepath.Join(versions, policy.Tag)
	old := active + "-original"
	mustWorkspace(t, os.Rename(active, old))
	mustWorkspace(t, os.Mkdir(active, 0700))
	entries, err := os.ReadDir(old)
	mustWorkspace(t, err)
	for _, entry := range entries {
		mustWorkspace(t, os.Rename(filepath.Join(old, entry.Name()), filepath.Join(active, entry.Name())))
	}
	mustWorkspace(t, os.Remove(old))
	acl := func(path string) string {
		t.Helper()
		out, err := exec.Command("/bin/ls", "-lde", path).Output()
		mustWorkspace(t, err)
		_, entries, _ := strings.Cut(string(out), "\n")
		return entries
	}
	check := func(parentACL bool) {
		t.Helper()
		before := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
		parent, inherited := acl(versions), acl(active)
		if (parent != "") != parentACL || inherited == "" {
			t.Fatalf("unexpected fixture ACLs: parent %q, active %q", parent, inherited)
		}
		if err := withTestScratch(t, cfg, policy, unexpectedWorkspace(t)); !errors.Is(err, os.ErrPermission) {
			t.Errorf("ACL returned %v, want permission error", err)
		}
		if acl(versions) != parent || acl(active) != inherited {
			t.Fatal("refusal changed ACLs")
		}
		assertWorkspacePreserved(t, cfg, before)
	}
	check(true)
	// Remove only the source ACE. The active directory still has its copy.
	out, err = exec.Command("/bin/chmod", "-N", filepath.Join(cfg.Home, "versions")).CombinedOutput()
	if err != nil {
		t.Fatalf("remove source fixture ACL: %v: %s", err, out)
	}
	check(false)
	out, err = exec.Command("/bin/chmod", "-N", active).CombinedOutput()
	if err != nil {
		t.Fatalf("remove inherited fixture ACL: %v: %s", err, out)
	}
	before := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
	called := false
	mustWorkspace(t, withTestScratch(t, cfg, policy, func(string) error { called = true; return nil }))
	if !called {
		t.Fatal("clean installation did not reach preparation")
	}
	assertWorkspacePreserved(t, cfg, before)
}
