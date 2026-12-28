//go:build cgo

package skeleupdate

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

const workspaceRecord = `{"schema":1,"product":"demo","active":"v1.2.3"}`

func workspaceFixture(t *testing.T, beforeActive func(string)) InspectConfig {
	t.Helper()
	root := t.TempDir()
	cfg := InspectConfig{Product: "demo", Executable: "demo", Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo")}
	versions := filepath.Join(cfg.Home, "versions")
	mustWorkspace(t, os.MkdirAll(filepath.Join(cfg.Home, "state"), 0700))
	mustWorkspace(t, os.Mkdir(versions, 0700))
	if beforeActive != nil {
		beforeActive(versions)
	}
	active := filepath.Join(versions, "v1.2.3")
	mustWorkspace(t, os.Mkdir(active, 0700))
	mustWorkspace(t, os.WriteFile(filepath.Join(active, "demo"), []byte("fixture binary"), 0700))
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "state", "installation.json"), []byte(workspaceRecord), 0600))
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "keep"), []byte("user data"), 0600))
	mustWorkspace(t, os.Symlink("versions/v1.2.3", filepath.Join(cfg.Home, "current")))
	mustWorkspace(t, os.Symlink(filepath.Join(cfg.Home, "current", cfg.Executable), cfg.Launcher))
	return cfg
}

func mustWorkspace(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertWorkspacePreserved(t *testing.T, cfg InspectConfig, extra ...string) {
	t.Helper()
	want := append([]string{"current", "keep", "state", "versions"}, extra...)
	for path, names := range map[string][]string{
		"": want, "state": {"installation.json"}, "versions": {"v1.2.3"}, "versions/v1.2.3": {"demo"},
	} {
		dir, err := os.Open(filepath.Join(cfg.Home, path))
		mustWorkspace(t, err)
		got, err := dir.Readdirnames(-1)
		mustWorkspace(t, errors.Join(err, dir.Close()))
		if len(got) != len(names) {
			t.Fatalf("entries in %q: %v, want %v", path, got, names)
		}
		for _, name := range names {
			if _, err := os.Lstat(filepath.Join(cfg.Home, path, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for path, want := range map[string]string{
		"state/installation.json": workspaceRecord, "versions/v1.2.3/demo": "fixture binary", "keep": "user data",
	} {
		got, err := os.ReadFile(filepath.Join(cfg.Home, path))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
	for path, want := range map[string]string{
		filepath.Join(cfg.Home, "current"): "versions/v1.2.3", cfg.Launcher: filepath.Join(cfg.Home, "current", "demo"),
	} {
		got, err := os.Readlink(path)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
}

func TestPreparationWorkspace(t *testing.T) {
	cfg := workspaceFixture(t, nil)
	wantErr := errors.New("preparation failed")
	var paths []string
	for _, callbackErr := range []error{wantErr, nil} {
		got := withPreparationDir(cfg, func(dir string) error {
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
			err = withPreparationDir(cfg, func(string) error {
				t.Fatal("contending operation entered the workspace")
				return nil
			})
			if !errors.Is(err, syscall.EWOULDBLOCK) {
				t.Fatalf("contending operation: %v, want EWOULDBLOCK", err)
			}
			mustWorkspace(t, os.Mkdir(filepath.Join(dir, "nested"), 0700))
			mustWorkspace(t, os.WriteFile(filepath.Join(dir, "nested", "staged"), []byte("partial"), 0600))
			mustWorkspace(t, os.Symlink(cfg.Home, filepath.Join(dir, "link")))
			return callbackErr
		})
		if !errors.Is(got, callbackErr) {
			t.Fatalf("withPreparationDir() = %v, want %v", got, callbackErr)
		}
		assertWorkspacePreserved(t, cfg)
	}
	if len(paths) != 2 || paths[0] == paths[1] {
		t.Fatalf("expected two distinct workspaces, got %v", paths)
	}
}

func TestPreparationRejectsUnsafeModes(t *testing.T) {
	for _, path := range []string{".", "state", "versions", "versions/v1.2.3", "state/installation.json", "versions/v1.2.3/demo"} {
		t.Run(path, func(t *testing.T) {
			cfg := workspaceFixture(t, nil)
			entry := filepath.Join(cfg.Home, path)
			info, err := os.Stat(entry)
			mustWorkspace(t, err)
			mode := info.Mode().Perm() | 0020
			mustWorkspace(t, os.Chmod(entry, mode))
			err = withPreparationDir(cfg, unexpectedWorkspace(t))
			if !errors.Is(err, os.ErrPermission) {
				t.Errorf("unsafe mode returned %v, want permission error", err)
			}
			info, err = os.Stat(entry)
			mustWorkspace(t, err)
			if info.Mode().Perm() != mode {
				t.Errorf("pre-existing permissions changed: %v", info.Mode())
			}
			assertWorkspacePreserved(t, cfg)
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
	cfg := workspaceFixture(t, nil)
	cfg.Executable = "other"
	if err := withPreparationDir(cfg, unexpectedWorkspace(t)); !errors.Is(err, errInstallationLayout) {
		t.Errorf("inconsistent layout returned %v, want layout error", err)
	}
	cfg.Executable = "demo"
	assertWorkspacePreserved(t, cfg)
}

func TestPreparationDoesNotDeleteReplacement(t *testing.T) {
	cfg := workspaceFixture(t, nil)
	callbackErr := errors.New("callback error")
	var replacement string
	err := withPreparationDir(cfg, func(dir string) error {
		replacement = dir
		mustWorkspace(t, os.Rename(dir, filepath.Join(cfg.Home, "moved")))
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
	assertWorkspacePreserved(t, cfg, filepath.Base(replacement), "moved")
}
