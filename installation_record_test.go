//go:build darwin || linux

package skeleupdate_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	su "github.com/pablobernardo/skeleupdate"
)

const boundRecord = `{"schema":2,"product":"demo","home":$HOME,"launcher":$LAUNCHER,"executable":"demo","active":"v1.2.3"}`

func TestInspectSchema2Transitions(t *testing.T) {
	transport := http.DefaultTransport
	http.DefaultTransport = &http.Transport{
		DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
			t.Errorf("inspection tried to reach %s", addr)
			return nil, errors.New("unexpected network request")
		},
	}
	t.Cleanup(func() { http.DefaultTransport = transport })
	for _, tt := range []struct {
		name, active, previous, pending, current, launcher string
		published, change                                  string
		want                                               su.InstallationStatus
	}{
		{name: "confirmed before intent with unregistered versions", active: "v1.2.3", current: "v1.2.3", published: "ABC", want: su.Managed},
		{name: "confirmed retains previous", active: "v2.0.0", previous: "v1.2.3", current: "v2.0.0", published: "AB", want: su.Managed},
		{name: "initial published without launcher", pending: "v2.0.0", current: "v2.0.0", launcher: "absent", published: "B", want: su.RecoveryRequired},
		{name: "initial published with exact launcher", pending: "v2.0.0", current: "v2.0.0", published: "B", want: su.RecoveryRequired},
		{name: "initial foreign launcher", pending: "v2.0.0", current: "v2.0.0", launcher: "foreign", published: "B", want: su.Inconsistent},
		{name: "initial pending not published", pending: "v2.0.0", current: "v2.0.0", launcher: "absent", want: su.Inconsistent},
		{name: "initial current does not name pending", pending: "v2.0.0", current: "v1.2.3", published: "AB", want: su.Inconsistent},
		{name: "pending before publication with retained previous", active: "v1.2.3", previous: "v0.9.0", pending: "v2.0.0", current: "v1.2.3", published: "AC", want: su.RecoveryRequired},
		{name: "pending after publication before switch", active: "v1.2.3", pending: "v2.0.0", current: "v1.2.3", published: "AB", want: su.RecoveryRequired},
		{name: "pending after switch before confirmation", active: "v1.2.3", pending: "v2.0.0", current: "v2.0.0", published: "AB", want: su.RecoveryRequired},
		{name: "switched but pending not published", active: "v1.2.3", pending: "v2.0.0", current: "v2.0.0", published: "A", want: su.Inconsistent},
		{name: "pending path is a dangling symlink", active: "v1.2.3", pending: "v2.0.0", current: "v1.2.3", published: "A", change: "linked pending", want: su.Inconsistent},
		{name: "published pending lacks executable", active: "v1.2.3", pending: "v2.0.0", current: "v1.2.3", published: "A", change: "empty pending", want: su.Inconsistent},
		{name: "missing previous during pending", active: "v1.2.3", previous: "v0.9.0", pending: "v2.0.0", current: "v1.2.3", published: "AB", want: su.Inconsistent},
		{name: "missing confirmed version after switch", active: "v1.2.3", pending: "v2.0.0", current: "v2.0.0", published: "B", want: su.Inconsistent},
		{name: "pending current names neither side", active: "v1.2.3", pending: "v2.0.0", current: "v0.9.0", published: "ABC", want: su.Inconsistent},
		{name: "previous aliases active", active: "v1.2.3", previous: "v1.2.3", current: "v1.2.3", published: "A", want: su.Inconsistent},
		{name: "pending aliases active ignoring case", active: "v1.2.3+ABC", pending: "v1.2.3+abc", current: "v1.2.3+ABC", published: "D", want: su.Inconsistent},
		{name: "pending aliases previous ignoring case", active: "v1.2.3", previous: "v1.2.3+ABC", pending: "v1.2.3+abc", current: "v1.2.3", published: "AD", want: su.Inconsistent},
		{name: "update launcher missing", active: "v1.2.3", pending: "v2.0.0", current: "v1.2.3", launcher: "absent", published: "AB", want: su.Inconsistent},
		{name: "confirmed launcher missing", active: "v1.2.3", current: "v1.2.3", launcher: "absent", published: "A", want: su.Inconsistent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			record := strings.Replace(boundRecord, `"active":"v1.2.3"`, `"active":"`+tt.active+`"`, 1)
			for _, entry := range [][2]string{{"previous", tt.previous}, {"pending", tt.pending}} {
				if entry[1] != "" {
					record = strings.TrimSuffix(record, "}") + `,"` + entry[0] + `":"` + entry[1] + `"}`
				}
			}
			cfg := schema2Layout(t, tt.published, tt.current, tt.launcher, tt.change)
			// Inspection must work while the mutation locks are held.
			for _, path := range []string{filepath.Dir(cfg.Home), cfg.Home} {
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := f.Close(); err != nil {
						t.Error(err)
					}
				})
				if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
					t.Fatal(err)
				}
			}
			want := su.InstallationInfo{Status: tt.want}
			if tt.want == su.Managed || tt.want == su.RecoveryRequired {
				want.ActiveTag, want.PreviousTag = tt.active, tt.previous
			}
			assertSchema2Inspection(t, cfg, bindRecord(record, cfg), want)
		})
	}
}

func TestInspectSchema2Record(t *testing.T) {
	longTag := "v1.2.3+" + strings.Repeat("a", 249)
	for _, tt := range []struct {
		name, old, replacement string
	}{
		{"wrong product", `"demo"`, `"other"`},
		{"wrong home", `$HOME`, `"/other/home"`},
		{"wrong launcher", `$LAUNCHER`, `"/other/launcher"`},
		{"wrong executable", `"executable":"demo"`, `"executable":"other"`},
		{"missing binding", `"launcher":$LAUNCHER,`, ``},
		{"missing active", `,"active":"v1.2.3"`, ``},
		{"initial active cannot be omitted", `"active":"v1.2.3"`, `"pending":"v1.2.3"`},
		{"initial active cannot be null", `"active":"v1.2.3"`, `"active":null,"pending":"v1.2.3"`},
		{"initial requires pending", `"v1.2.3"`, `""`},
		{"initial cannot name previous", `"active":"v1.2.3"`, `"active":"","previous":"v0.9.0","pending":"v1.2.3"`},
		{"unsafe previous", `}`, `,"previous":"../escape"}`},
		{"empty previous", `}`, `,"previous":""}`},
		{"null pending", `}`, `,"pending":null}`},
		{"incomplete pending tag", `}`, `,"pending":"v2.0"}`},
		{"overlong pending tag", `}`, `,"pending":"` + longTag + `"}`},
		{"record cannot supply a trust key", `}`, `,"publicKey":"untrusted"}`},
		{"duplicate field", `}`, `,"active":"v1.2.3"}`},
		{"out of order", `"home":$HOME,"launcher":$LAUNCHER`, `"launcher":$LAUNCHER,"home":$HOME`},
		{"trailing newline", `}`, "}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			published := "A"
			if tt.name == "initial cannot name previous" {
				published = "AC" // Previous exists; only initial-record validation should reject it.
			}
			cfg := schema2Layout(t, published, "v1.2.3", "", "")
			record := strings.Replace(boundRecord, tt.old, tt.replacement, 1)
			assertSchema2Inspection(t, cfg, bindRecord(record, cfg), su.InstallationInfo{Status: su.Inconsistent})
		})
	}
}

func TestInspectSchema2RecordLimit(t *testing.T) {
	for _, tt := range []struct {
		name string
		size int
		want su.InstallationStatus
	}{
		{"at limit", 4096, su.Managed},
		{"over limit", 4097, su.Inconsistent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := schema2Layout(t, "A", "v1.2.3", "", "")
			record := bindRecord(boundRecord, cfg)
			cfg.Product = strings.Repeat("x", tt.size-len(record)+len(cfg.Product))
			want := su.InstallationInfo{Status: tt.want}
			if tt.want == su.Managed {
				want.ActiveTag = "v1.2.3"
			}
			assertSchema2Inspection(t, cfg, strings.Replace(record, `"product":"demo"`, `"product":"`+cfg.Product+`"`, 1), want)
		})
	}
}

func bindRecord(record string, cfg su.InspectConfig) string {
	home, _ := json.Marshal(cfg.Home) // Strings are always encodable.
	launcher, _ := json.Marshal(cfg.Launcher)
	return strings.NewReplacer("$HOME", string(home), "$LAUNCHER", string(launcher)).Replace(record)
}

func schema2Layout(t *testing.T, published, current, launcher, change string) su.InspectConfig {
	t.Helper()
	root := t.TempDir()
	cfg := su.InspectConfig{Product: "demo", Executable: "demo", Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo")}
	versions := filepath.Join(cfg.Home, "versions")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(cfg.Home, "state"), 0700))
	must(os.Mkdir(versions, 0700))
	for _, id := range published {
		tag := map[rune]string{'A': "v1.2.3", 'B': "v2.0.0", 'C': "v0.9.0", 'D': "v1.2.3+ABC"}[id]
		dir := filepath.Join(versions, tag)
		must(os.Mkdir(dir, 0700))
		must(os.WriteFile(filepath.Join(dir, cfg.Executable), []byte("not a runnable program"), 0700))
	}
	switch change {
	case "linked pending":
		must(os.Symlink("missing", filepath.Join(versions, "v2.0.0")))
	case "empty pending":
		must(os.Mkdir(filepath.Join(versions, "v2.0.0"), 0700))
	}
	must(os.WriteFile(filepath.Join(cfg.Home, "keep"), []byte("user data"), 0600))
	must(os.Symlink(filepath.Join("versions", current), filepath.Join(cfg.Home, "current")))
	switch launcher {
	case "", "foreign":
		target := filepath.Join(cfg.Home, "current", cfg.Executable)
		if launcher == "foreign" {
			target = "wrong-target"
		}
		must(os.Symlink(target, cfg.Launcher))
	}
	return cfg
}

func assertSchema2Inspection(t *testing.T, cfg su.InspectConfig, record string, want su.InstallationInfo) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(cfg.Home, "state", "installation.json"), []byte(record), 0600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(cfg.Home)
	before := inspectTree(t, root)
	if got, err := su.Inspect(cfg); got != want.Status || err != nil {
		t.Errorf("Inspect() = %v, %v; want %v, nil", got, err, want.Status)
	}
	if got, err := su.InspectInstallation(cfg); got != want || err != nil {
		t.Errorf("InspectInstallation() = %+v, %v; want %+v, nil", got, err, want)
	}
	// These fixtures intentionally have no signed release evidence.
	wantCompatible := want.Status == su.Managed
	if info, compatible, err := su.InspectForUpdate(cfg); info != want || compatible != wantCompatible || err != nil {
		t.Errorf("InspectForUpdate() = %+v, %v, %v; want %+v, %v, nil", info, compatible, err, want, wantCompatible)
	}
	if after := inspectTree(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("inspection changed tree: before = %v; after = %v", before, after)
	}
}

func inspectTree(t *testing.T, root string) map[string]struct {
	mode os.FileMode
	data string
} {
	t.Helper()
	type entry = struct {
		mode os.FileMode
		data string
	}
	entries := make(map[string]entry)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var data string
		switch info.Mode().Type() {
		case os.ModeSymlink:
			data, err = os.Readlink(path)
		case 0:
			var bytes []byte
			bytes, err = os.ReadFile(path)
			data = string(bytes)
		}
		entries[path] = entry{info.Mode(), data}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}
