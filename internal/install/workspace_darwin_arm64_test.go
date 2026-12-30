//go:build cgo

package install

import (
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

var (
	errWorkspaceInvalidVersion = errors.New("workspace fixture: invalid version")
	workspacePublicationErrors = PublicationErrors{Acquisition: evidenceTestErrors, InvalidVersion: &errWorkspaceInvalidVersion}
)

func emptyWorkspaceFixture(t *testing.T) (Layout, PreparedPolicy, func(PreparedPolicy) http.RoundTripper) {
	t.Helper()
	root := t.TempDir()
	cfg := Layout{Product: "demo", Executable: "demo", Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo")}
	publicKey, release := testfixture.SignedInstallReleases(t, cfg.Executable)
	policy := PreparedPolicy{
		Product: cfg.Product, Executable: cfg.Executable, AssetName: testfixture.InstallAssetName, Notices: []string{"LICENSE"},
		Owner: "example", Repository: "tools", ReleaseProduct: cfg.Product, PublicKey: publicKey,
	}
	return cfg, policy, func(p PreparedPolicy) http.RoundTripper { return release(p.Tag, p.ArtifactName) }
}

func workspaceFixture(t *testing.T) (Layout, PreparedPolicy, func(PreparedPolicy) http.RoundTripper) {
	t.Helper()
	cfg, policy, transport := emptyWorkspaceFixture(t)
	// Enroll and update through the real writer, keeping both signed versions.
	for _, tag := range []string{"v1.0.0", "v2.0.0"} {
		policy = policy.ForInstallationTag(tag)
		mustWorkspace(t, WithPublication(t.Context(), cfg, policy, nil, transport(policy), workspacePublicationErrors, nil, func(tx Transaction) error {
			return tx.Activate(t.Context(), policy, false)
		}))
	}
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "keep"), []byte("user data"), 0644))
	mustWorkspace(t, os.Mkdir(filepath.Join(cfg.Home, "versions", "unregistered"), 0755))
	return cfg, policy, transport
}

func mustWorkspace(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertWorkspacePreserved(t *testing.T, cfg Layout, before map[string]string, scratch ...string) {
	t.Helper()
	got := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
	for _, dir := range scratch {
		maps.DeleteFunc(got, func(path, _ string) bool { return path == dir || strings.HasPrefix(path, dir+"/") })
	}
	if !maps.Equal(before, got) {
		t.Fatal("preparation changed the existing installation or left scratch files")
	}
}

func TestPreparationWorkspace(t *testing.T) {
	cfg, policy, _ := workspaceFixture(t)
	before := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
	wantErr := errors.New("preparation failed")
	var paths []string
	for _, callbackErr := range []error{wantErr, nil} {
		got := withTestScratch(t, cfg, policy, func(dir string) error {
			paths = append(paths, dir)
			info, err := os.Lstat(dir)
			mustWorkspace(t, err)
			home, err := os.Stat(cfg.Home)
			mustWorkspace(t, err)
			if !info.IsDir() || info.Mode().Perm() != 0700 ||
				info.Sys().(*syscall.Stat_t).Dev != home.Sys().(*syscall.Stat_t).Dev {
				t.Fatalf("workspace is not a private directory on the destination device: %v", info)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("new workspace not empty: %v, %v", entries, err)
			}
			err = withTestScratch(t, cfg, policy, func(string) error {
				t.Fatal("contending operation entered the workspace")
				return nil
			})
			if !errors.Is(err, syscall.EWOULDBLOCK) {
				t.Fatalf("contending operation: %v, want EWOULDBLOCK", err)
			}
			testfixture.AssertInstallationLocked(t, cfg.Home)
			mustWorkspace(t, os.Mkdir(filepath.Join(dir, "nested"), 0700))
			mustWorkspace(t, os.WriteFile(filepath.Join(dir, "nested", "staged"), []byte("partial"), 0600))
			mustWorkspace(t, os.Symlink(cfg.Home, filepath.Join(dir, "link")))
			return callbackErr
		})
		if !errors.Is(got, callbackErr) {
			t.Fatalf("withTestScratch() = %v, want %v", got, callbackErr)
		}
		assertWorkspacePreserved(t, cfg, before)
	}
	if len(paths) != 2 || paths[0] == paths[1] {
		t.Fatalf("expected two distinct workspaces, got %v", paths)
	}
}

func TestPreparationRejectsUnsafeModes(t *testing.T) {
	for _, path := range []string{".", "state", "versions", "versions/v2.0.0", "state/installation.json", "versions/v2.0.0/demo"} {
		t.Run(path, func(t *testing.T) {
			cfg, policy, _ := workspaceFixture(t)
			entry := filepath.Join(cfg.Home, path)
			info, err := os.Stat(entry)
			mustWorkspace(t, err)
			mode := info.Mode().Perm() | 0020
			mustWorkspace(t, os.Chmod(entry, mode))
			before := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
			err = withTestScratch(t, cfg, policy, unexpectedWorkspace(t))
			if !errors.Is(err, os.ErrPermission) {
				t.Errorf("unsafe mode returned %v, want permission error", err)
			}
			info, err = os.Stat(entry)
			mustWorkspace(t, err)
			if info.Mode().Perm() != mode {
				t.Errorf("pre-existing permissions changed: %v", info.Mode())
			}
			assertWorkspacePreserved(t, cfg, before)
		})
	}
}

func unexpectedWorkspace(t *testing.T) func(string) error {
	return func(string) error {
		t.Error("unsafe installation reached callback")
		return nil
	}
}

func TestPreparationRefusesInconsistentInstallation(t *testing.T) {
	cfg, policy, _ := workspaceFixture(t)
	before := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
	cfg.Executable = "other"
	policy.Executable = cfg.Executable
	if err := withTestScratch(t, cfg, policy, unexpectedWorkspace(t)); !errors.Is(err, ErrLayout) {
		t.Errorf("inconsistent layout returned %v, want layout error", err)
	}
	cfg.Executable = "demo"
	assertWorkspacePreserved(t, cfg, before)
}

func TestPreparationDoesNotDeleteReplacement(t *testing.T) {
	cfg, policy, _ := workspaceFixture(t)
	before := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
	callbackErr := errors.New("callback error")
	moved := filepath.Join(cfg.Home, "moved")
	var original os.FileInfo
	var replacement string
	err := withTestScratch(t, cfg, policy, func(dir string) error {
		replacement = dir
		info, err := os.Lstat(dir)
		mustWorkspace(t, err)
		original = info
		mustWorkspace(t, os.Rename(dir, moved))
		mustWorkspace(t, os.Mkdir(dir, 0700))
		return errors.Join(callbackErr, os.WriteFile(filepath.Join(dir, "keep"), []byte("replacement"), 0600))
	})
	if !errors.Is(err, callbackErr) || !errors.Is(err, errPreparationChanged) {
		t.Errorf("want both callback and cleanup errors, got %v", err)
	}
	if replacement == "" {
		t.Fatal("callback was not called")
	}
	got, readErr := os.ReadFile(filepath.Join(replacement, "keep"))
	if readErr != nil || string(got) != "replacement" {
		t.Fatalf("replacement changed: %q, %v", got, readErr)
	}
	info, err := os.Lstat(moved)
	mustWorkspace(t, err)
	if !os.SameFile(original, info) {
		t.Fatal("cleanup replaced the moved workspace")
	}
	assertWorkspacePreserved(t, cfg, before, replacement, moved)
}
