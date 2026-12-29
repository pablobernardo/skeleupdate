//go:build darwin || linux

package skeleupdate_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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
		{"linked launcher parent below home descendant alias", activeRecord, "linked descendant alias", su.Inconsistent},
		{"real launcher parent below home descendant alias", activeRecord, "real descendant alias", su.Managed},
		{"linked state directory", activeRecord, "state link", su.Inconsistent},
		{"linked record", activeRecord, "record link", su.Inconsistent},
		{"FIFO record", activeRecord, "fifo", su.Inconsistent},
		{"unsupported schema", strings.Replace(activeRecord, `"schema":1`, `"schema":3`, 1), "", su.Inconsistent},
		{"schema 1 cannot record rollback intent", strings.TrimSuffix(activeRecord, "}") + `,"rollback":true}`, "", su.Inconsistent},
		{"schema 1 cannot retain a previous tag", strings.TrimSuffix(activeRecord, "}") + `,"previous":"v0.9.0"}`, "", su.Inconsistent},
		{"schema 1 cannot describe an initial transition", `{"schema":1,"product":"demo","active":"","pending":"v1.2.3"}`, "", su.Inconsistent},
		{"wrong product", strings.Replace(activeRecord, `"demo"`, `"other"`, 1), "", su.Inconsistent},
		{"unsafe tag", strings.Replace(activeRecord, `"v1.2.3"`, `"../escape"`, 1), "", su.Inconsistent},
		{"incomplete tag", strings.Replace(activeRecord, `"v1.2.3"`, `"v1.2"`, 1), "incomplete tag", su.Inconsistent},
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
			wantInfo := su.InstallationInfo{Status: tt.want}
			if tt.want == su.Managed || tt.want == su.RecoveryRequired {
				wantInfo.ActiveTag = "v1.2.3"
			}
			if info, err := su.InspectInstallation(cfg); info != wantInfo || err != nil {
				t.Errorf("InspectInstallation() = %+v, %v; want %+v, nil", info, err, wantInfo)
			}
			root := filepath.Dir(cfg.Home)
			if tt.change == "missing parent" {
				root = filepath.Dir(cfg.Launcher)
			}
			before := inspectTree(t, root)
			if info, compatible, err := su.InspectForUpdate(cfg); info != wantInfo || compatible || err != nil {
				t.Errorf("InspectForUpdate() = %+v, %v, %v; want %+v, false, nil", info, compatible, err, wantInfo)
			}
			if after := inspectTree(t, root); !reflect.DeepEqual(before, after) {
				t.Errorf("InspectForUpdate changed tree: before = %v; after = %v", before, after)
			}
			if got == su.Managed || got == su.RecoveryRequired || tt.change == "linked descendant alias" || tt.change == "incomplete tag" {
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

func TestInspectLauncherAliasTarget(t *testing.T) {
	const version = "home/versions/v1.2.3"
	for _, tt := range []struct {
		name, target, binTarget, launcherDir string
		absolute                             bool
		want                                 su.InstallationStatus
	}{
		{"absolute target follows link out of home", version + "/bin", "../../../home-extra/bin", "home-extra/bin", true, su.Inconsistent},
		{"relative target follows link within home", version + "/bin/sub", "real", version + "/real/sub", false, su.Inconsistent},
		{"relative target leaves home through physical dot dot", "hop/../../../outside", "", "home-extra/bin", false, su.Managed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := syntheticInstall(t, activeRecord, "")
			dir := filepath.Dir(cfg.Home)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(os.MkdirAll(filepath.Join(dir, tt.launcherDir), 0700))
			bin := filepath.Join(dir, version, "bin")
			if tt.binTarget != "" {
				must(os.Symlink(tt.binTarget, bin))
			} else {
				must(os.Symlink(version, filepath.Join(dir, "hop")))
				must(os.Symlink(tt.launcherDir, filepath.Join(dir, "outside")))
			}
			target := tt.target
			if tt.absolute {
				target = filepath.Join(dir, target)
			}
			alias := filepath.Join(dir, "alias")
			must(os.Symlink(target, alias))
			launcherTarget := filepath.Join(cfg.Home, "current", cfg.Executable)
			must(os.Symlink(launcherTarget, filepath.Join(dir, tt.launcherDir, cfg.Executable)))
			cfg.Launcher = filepath.Join(alias, cfg.Executable)

			if got, err := su.Inspect(cfg); got != tt.want || err != nil {
				t.Fatalf("Inspect() = %v, %v; want %v, nil", got, err, tt.want)
			}
			for path, want := range map[string]string{alias: target, cfg.Launcher: launcherTarget, filepath.Join(cfg.Home, "current"): "versions/v1.2.3"} {
				if got, err := os.Readlink(path); got != want || err != nil {
					t.Errorf("link %s after Inspect = %q, %v; want %q, nil", path, got, err, want)
				}
			}
			if tt.binTarget != "" {
				if got, err := os.Readlink(bin); got != tt.binTarget || err != nil {
					t.Errorf("bin link after Inspect = %q, %v; want %q, nil", got, err, tt.binTarget)
				}
			}
			if data, err := os.ReadFile(filepath.Join(cfg.Home, "state", "installation.json")); string(data) != activeRecord || err != nil {
				t.Errorf("registry after Inspect = %q, %v", data, err)
			}
		})
	}
}

func TestInspectLongLauncherAlias(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("fixture exercises Darwin's shorter pathname limit")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg := syntheticInstall(t, activeRecord, "")
	dir := filepath.Dir(cfg.Home)
	base := filepath.Join(dir, strings.Repeat("a", 240), strings.Repeat("b", 240), strings.Repeat("c", 240))
	must(os.MkdirAll(base, 0700))
	root, err := os.OpenRoot(base)
	must(err)
	defer root.Close()
	relative := filepath.Join(strings.Repeat("d", 150), strings.Repeat("e", 150))
	must(root.MkdirAll(relative, 0700))
	must(root.Symlink(".", filepath.Join(relative, "leaf")))
	alias, nested := filepath.Join(dir, "alias"), filepath.Join(dir, "nested")
	must(os.Symlink(base, alias))
	must(os.Symlink(relative, filepath.Join(alias, "next")))
	must(os.Symlink("alias/next/leaf", nested))
	target := filepath.Join(cfg.Home, "current", cfg.Executable)
	must(os.Symlink(target, filepath.Join(alias, "next", cfg.Executable)))
	for _, parent := range []string{filepath.Join(alias, "next"), nested} {
		t.Run(filepath.Base(parent), func(t *testing.T) {
			cfg.Launcher = filepath.Join(parent, cfg.Executable)
			if got, err := os.Readlink(cfg.Launcher); got != target || err != nil {
				t.Fatalf("kernel launcher lookup = %q, %v; want %q, nil", got, err, target)
			}
			if got, err := su.Inspect(cfg); got != su.Managed || err != nil {
				t.Fatalf("Inspect() = %v, %v; want Managed, nil", got, err)
			}
			if got, err := os.Readlink(cfg.Launcher); got != target || err != nil {
				t.Errorf("launcher after Inspect = %q, %v; want %q, nil", got, err, target)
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
	active := "v1.2.3"
	if change == "incomplete tag" {
		active = "v1.2"
	}
	binary(active, mode)
	if record == pendingRecord && change != "no pending" {
		binary("v2.0.0", 0700)
	}
	reg := linkedPath(filepath.Join(state, "installation.json"), "record link")
	if change == "fifo" {
		must(syscall.Mkfifo(reg, 0600))
	} else if record != "" {
		must(os.WriteFile(reg, []byte(record), 0600))
	}
	target := filepath.Join("versions", active)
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
	case "linked descendant alias", "real descendant alias":
		descendant := filepath.Join(versions, active)
		bin := filepath.Join(descendant, "bin")
		must(os.Mkdir(linkedPath(bin, "linked descendant alias"), 0700))
		alias := filepath.Join(dir, "alias")
		must(os.Symlink(descendant, alias))
		cfg.Launcher = filepath.Join(alias, "bin", "demo")
	case "no launcher":
		return cfg
	}
	must(os.Symlink(launcherTarget, cfg.Launcher))
	return cfg
}

func TestInspectMissingLauncherWithUnreadableRecord(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses Unix mode restrictions")
	}
	cfg := syntheticInstall(t, activeRecord, "no launcher")
	path := filepath.Join(cfg.Home, "state", "installation.json")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0600); err != nil {
			t.Error(err)
			return
		}
		if data, err := os.ReadFile(path); string(data) != activeRecord || err != nil {
			t.Errorf("record after Inspect = %q, %v; want original record", data, err)
		}
	})
	if _, err := os.ReadFile(path); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("fixture record read = %v; want permission denied", err)
	}

	if got, err := su.Inspect(cfg); got != su.Inconsistent || err != nil {
		t.Errorf("Inspect() = %v, %v; want Inconsistent, nil", got, err)
	}
	if _, err := os.Lstat(cfg.Launcher); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("launcher after Inspect = %v; want absent", err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0 {
		t.Errorf("record after Inspect = %v, %v; want original mode 000", info, err)
	}
}

func TestInspectErrors(t *testing.T) {
	for _, tt := range []struct {
		name    string
		wantErr error
	}{
		{"relative home", su.ErrInvalidConfig}, {"relative launcher", su.ErrInvalidConfig},
		{"invalid executable", su.ErrInvalidConfig}, {"invalid product", su.ErrInvalidConfig},
		{"dangling parent", os.ErrNotExist}, {"looping parent", syscall.ELOOP},
		{"denied parent", os.ErrPermission}, {"unreadable record", os.ErrPermission},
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
			case "dangling parent", "looping parent":
				cfg = syntheticInstall(t, activeRecord, "")
				parent := filepath.Join(filepath.Dir(cfg.Home), "alias")
				target := "missing"
				if tt.name == "looping parent" {
					target = "alias"
				}
				err = os.Symlink(target, parent)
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
			if info, err := su.InspectInstallation(cfg); info != (su.InstallationInfo{}) || !errors.Is(err, tt.wantErr) {
				t.Errorf("InspectInstallation() = %+v, %v; want zero result and %v", info, err, tt.wantErr)
			}
			if info, compatible, err := su.InspectForUpdate(cfg); info != (su.InstallationInfo{}) || compatible || !errors.Is(err, tt.wantErr) {
				t.Errorf("InspectForUpdate() = %+v, %v, %v; want zero result, false and %v", info, compatible, err, tt.wantErr)
			}
		})
	}
}
