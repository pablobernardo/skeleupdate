//go:build darwin || linux

package skeleupdate_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	su "github.com/pablobernardo/skeleupdate"
)

const activeRecord = `{"schema":1,"product":"demo","active":"v1.2.3"}`
const pendingRecord = `{"schema":1,"product":"demo","active":"v1.2.3","pending":"v2.0.0"}`

func TestInspect(t *testing.T) {
	for _, tt := range []struct {
		name, record, change string
		want                 su.InstallationStatus
	}{
		{"absent", "", "absent", su.Absent},
		{"absent below a missing parent", "", "missing parent", su.Absent},
		{"managed", activeRecord, "", su.Managed},
		{"pending before switch", pendingRecord, "", su.RecoveryRequired},
		{"pending after switch", pendingRecord, "switched", su.RecoveryRequired},
		{"pending executable missing", pendingRecord, "no pending", su.Inconsistent},
		{"current outside transition", pendingRecord, "unregistered", su.Inconsistent},
		{"unregistered home", "", "", su.Inconsistent},
		{"dangling launcher only", "", "launcher only", su.Inconsistent},
		{"symlink home", activeRecord, "home link", su.Inconsistent},
		{"missing launcher", activeRecord, "no launcher", su.Inconsistent},
		{"relative launcher", activeRecord, "relative launcher", su.Inconsistent},
		{"relative path escapes current", activeRecord, "escape current", su.Inconsistent},
		{"regular current", activeRecord, "regular current", su.Inconsistent},
		{"nonexecutable binary", activeRecord, "nonexecutable", su.Inconsistent},
		{"linked binary", activeRecord, "binary link", su.Inconsistent},
		{"linked version directory", activeRecord, "version link", su.Inconsistent},
		{"linked versions directory", activeRecord, "versions link", su.Inconsistent},
		{"linked launcher parent below home", activeRecord, "launcher parent link", su.Inconsistent},
		{"linked launcher parent below home alias", activeRecord, "launcher parent alias", su.Inconsistent},
		{"linked state directory", activeRecord, "state link", su.Inconsistent},
		{"linked record", activeRecord, "record link", su.Inconsistent},
		{"FIFO record", activeRecord, "fifo", su.Inconsistent},
		{"wrong schema", strings.Replace(activeRecord, `"schema":1`, `"schema":2`, 1), "", su.Inconsistent},
		{"wrong product", strings.Replace(activeRecord, `"demo"`, `"other"`, 1), "", su.Inconsistent},
		{"unsafe tag", strings.Replace(activeRecord, `"v1.2.3"`, `"../escape"`, 1), "", su.Inconsistent},
		{"incomplete tag", strings.Replace(activeRecord, `"v1.2.3"`, `"v1.2"`, 1), "", su.Inconsistent},
		{"same pending target", strings.Replace(pendingRecord, `"v2.0.0"`, `"v1.2.3"`, 1), "", su.Inconsistent},
		{"empty pending target", strings.Replace(pendingRecord, `"v2.0.0"`, `""`, 1), "", su.Inconsistent},
		{"unknown field", strings.TrimSuffix(activeRecord, "}") + `,"path":"/tmp/demo"}`, "", su.Inconsistent},
		{"duplicate field", strings.TrimSuffix(activeRecord, "}") + `,"active":"v1.2.3"}`, "", su.Inconsistent},
		{"trailing value", activeRecord + `{}`, "", su.Inconsistent},
		{"noncanonical whitespace", activeRecord + "\n", "", su.Inconsistent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := syntheticInstall(t, tt.record, tt.change)
			got, err := su.Inspect(cfg)
			if err != nil || got != tt.want {
				t.Fatalf("Inspect() = %v, %v; want %v, nil", got, err, tt.want)
			}
			if got == su.Managed || got == su.RecoveryRequired {
				data, err := os.ReadFile(filepath.Join(cfg.Home, "state", "installation.json"))
				if err != nil || string(data) != tt.record {
					t.Fatalf("registry after Inspect = %q, %v", data, err)
				}
				entries, err := os.ReadDir(cfg.Home)
				if err != nil || len(entries) != 3 || entries[0].Name() != "current" || entries[1].Name() != "state" || entries[2].Name() != "versions" {
					t.Fatalf("home after Inspect = %v, %v", entries, err)
				}
			}
		})
	}
}

func TestInspectRecordLimit(t *testing.T) {
	for _, tt := range []struct {
		name string
		size int
		want su.InstallationStatus
	}{
		{"at limit", 4096, su.Managed},
		{"over limit", 4097, su.Inconsistent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			product := strings.Repeat("x", tt.size-len(activeRecord)+len("demo"))
			cfg := syntheticInstall(t, strings.Replace(activeRecord, "demo", product, 1), "")
			cfg.Product = product
			if got, err := su.Inspect(cfg); got != tt.want || err != nil {
				t.Fatalf("Inspect() = %v, %v; want %v, nil", got, err, tt.want)
			}
		})
	}
}

func syntheticInstall(t *testing.T, record, change string) su.InspectConfig {
	t.Helper()
	dir := t.TempDir()
	cfg := su.InspectConfig{Product: "demo", Executable: "demo", Home: filepath.Join(dir, "home"), Launcher: filepath.Join(dir, "demo")}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	current := filepath.Join(cfg.Home, "current")
	launcherTarget := filepath.Join(current, "demo")
	switch change {
	case "absent":
		return cfg
	case "missing parent":
		cfg.Home = filepath.Join(cfg.Home, "nested")
		return cfg
	case "launcher only":
		must(os.Symlink(launcherTarget, cfg.Launcher))
		return cfg
	case "home link":
		must(os.Symlink(filepath.Join(dir, "missing"), cfg.Home))
		return cfg
	}
	must(os.Mkdir(cfg.Home, 0700))
	linkedPath := func(path, variant string) string {
		t.Helper()
		if change != variant {
			return path
		}
		target := filepath.Join(dir, variant)
		must(os.Symlink(target, path))
		return target
	}
	state := linkedPath(filepath.Join(cfg.Home, "state"), "state link")
	versions := linkedPath(filepath.Join(cfg.Home, "versions"), "versions link")
	must(os.Mkdir(state, 0700))
	must(os.Mkdir(versions, 0700))
	binary := func(tag string, mode os.FileMode) {
		t.Helper()
		version := filepath.Join(versions, tag)
		if tag == "v1.2.3" {
			version = linkedPath(version, "version link")
		}
		must(os.Mkdir(version, 0700))
		exe := linkedPath(filepath.Join(version, "demo"), "binary link")
		must(os.WriteFile(exe, []byte("not a runnable program"), mode))
	}
	mode := os.FileMode(0700)
	if change == "nonexecutable" {
		mode = 0600
	}
	binary("v1.2.3", mode)
	if record == pendingRecord && change != "no pending" {
		binary("v2.0.0", 0700)
	}
	reg := linkedPath(filepath.Join(state, "installation.json"), "record link")
	if change == "fifo" {
		must(syscall.Mkfifo(reg, 0600))
	} else if record != "" {
		must(os.WriteFile(reg, []byte(record), 0600))
	}
	target := "versions/v1.2.3"
	switch change {
	case "switched":
		target = "versions/v2.0.0"
	case "unregistered":
		target = "versions/v3.0.0"
		binary("v3.0.0", 0700)
	case "escape current":
		target = "../home/versions/v1.2.3"
	}
	if change == "regular current" {
		must(os.WriteFile(current, nil, 0600))
	} else {
		must(os.Symlink(target, current))
	}
	switch change {
	case "relative launcher":
		launcherTarget = "home/current/demo"
	case "launcher parent link", "launcher parent alias":
		outside := filepath.Join(dir, "bin")
		must(os.Mkdir(outside, 0700))
		must(os.Symlink(outside, filepath.Join(cfg.Home, "bin")))
		home := cfg.Home
		if change == "launcher parent alias" {
			home = filepath.Join(dir, "alias")
			must(os.Symlink(cfg.Home, home))
		}
		cfg.Launcher = filepath.Join(home, "bin", "demo")
		must(os.Symlink(launcherTarget, filepath.Join(outside, "demo")))
		return cfg
	case "no launcher":
		return cfg
	}
	must(os.Symlink(launcherTarget, cfg.Launcher))
	return cfg
}

func TestInspectErrors(t *testing.T) {
	for _, tt := range []struct {
		name    string
		wantErr error
	}{
		{"relative home", su.ErrInvalidConfig}, {"relative launcher", su.ErrInvalidConfig},
		{"invalid executable", su.ErrInvalidConfig}, {"invalid product", su.ErrInvalidConfig},
		{"dangling parent", os.ErrNotExist}, {"denied parent", os.ErrPermission},
		{"unreadable record", os.ErrPermission},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := syntheticInstall(t, "", "absent")
			var err error
			switch tt.name {
			case "relative home":
				cfg.Home = "home"
			case "relative launcher":
				cfg.Launcher = "demo"
			case "invalid executable":
				cfg.Executable = "../demo"
			case "invalid product":
				cfg.Product = ".."
			case "dangling parent":
				parent := filepath.Join(filepath.Dir(cfg.Home), "dangling")
				err = os.Symlink(filepath.Join(filepath.Dir(cfg.Home), "missing"), parent)
				cfg.Launcher = filepath.Join(parent, "demo")
			case "denied parent", "unreadable record":
				if os.Geteuid() == 0 {
					t.Skip("root bypasses Unix mode restrictions")
				}
				path, mode := filepath.Dir(cfg.Home), os.FileMode(0700)
				if tt.name == "unreadable record" {
					cfg = syntheticInstall(t, activeRecord, "")
					path, mode = filepath.Join(cfg.Home, "state", "installation.json"), 0600
				}
				t.Cleanup(func() {
					if e := os.Chmod(path, mode); e != nil {
						t.Error(e)
					}
				})
				err = os.Chmod(path, 0)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := su.Inspect(cfg)
			if got != 0 || !errors.Is(err, tt.wantErr) {
				t.Fatalf("Inspect() = %v, %v; want zero status and %v", got, err, tt.wantErr)
			}
		})
	}
}
