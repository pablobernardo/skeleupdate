//go:build cgo

package skeleupdate

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

const activationTag = "v3.0.0"

func TestInstallationActivateContinuation(t *testing.T) {
	for _, name := range []string{"initial", "update"} {
		t.Run(name, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			root := filepath.Dir(cfg.Home)
			cfg.Launcher = filepath.Join(root, "bin", "demo")
			mustWorkspace(t, os.Mkdir(filepath.Dir(cfg.Launcher), 0700))
			want := installationRecord{Schema: 2, Product: cfg.Product, Executable: cfg.Executable, Home: cfg.Home, Launcher: cfg.Launcher}
			if name == "update" {
				want = confirmedPublicationFixture(t, cfg, release)
			}
			want.Pending = activationTag
			policy, transport := release(want.Pending)
			var pending map[string]string
			var launcher, current os.FileInfo
			var err error
			mustWorkspace(t, withInstallationPublication(t.Context(), cfg, policy, nil, transport, func(tx *lockedInstallation) error {
				assertPublicationLocked(t, root)
				assertPublicationLocked(t, cfg.Home)
				assertPendingPublication(t, cfg, want)
				pending = testfixture.SnapshotTree(t, root)
				current, err = os.Lstat(filepath.Join(cfg.Home, "current"))
				mustWorkspace(t, err)
				if name == "update" {
					launcher, err = os.Lstat(cfg.Launcher)
					mustWorkspace(t, err)
				}
				return tx.activate(t.Context(), policy, false)
			}))
			assertActivationConfirmed(t, cfg, want, pending, false)
			assertActivationLinkIdentity(t, filepath.Join(cfg.Home, "current"), current, name == "initial")
			if launcher != nil {
				assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
			}
		})
	}
}

func TestInstallationActivationReconciliation(t *testing.T) {
	// Detect a network fallback without allowing a live request.
	defaultTransport := http.DefaultTransport
	http.DefaultTransport = testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		t.Errorf("unexpected activation HTTP request: %s", req.URL)
		return nil, errors.New("test disallows activation network access")
	})
	t.Cleanup(func() { http.DefaultTransport = defaultTransport })
	for _, tc := range []struct {
		name                string
		initial, recovering bool
		boundary            string
		want                error
	}{
		{name: "initial before launcher", initial: true, recovering: true},
		{name: "initial after launcher", initial: true, recovering: true, boundary: "launcher"},
		{name: "continuation rejects existing exact launcher", initial: true, boundary: "launcher", want: os.ErrExist},
		{name: "foreign launcher", initial: true, recovering: true, boundary: "foreign launcher", want: installation.ErrLayout},
		{name: "update before publication", recovering: true, boundary: "absent"},
		{name: "continuation cannot cancel pending", boundary: "absent", want: installation.ErrLayout},
		{name: "update before switch", recovering: true},
		{name: "update after switch", recovering: true, boundary: "switched"},
		{name: "confirmed with obsolete evidence left behind", recovering: true, boundary: "confirmed"},
		{name: "confirmed requires valid evidence", recovering: true, boundary: "tampered confirmed", want: ErrChecksumMismatch},
		{name: "pending requires valid evidence", recovering: true, boundary: "tampered pending", want: ErrChecksumMismatch},
		{name: "ambiguous obsolete evidence", recovering: true, boundary: "extra evidence", want: installation.ErrLayout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			root := filepath.Dir(cfg.Home)
			want := installationRecord{Schema: 2, Product: cfg.Product, Executable: cfg.Executable, Home: cfg.Home, Launcher: cfg.Launcher}
			if !tc.initial {
				want = confirmedPublicationFixture(t, cfg, release)
			}
			want.Pending = activationTag
			policy, transport := release(want.Pending)
			mustWorkspace(t, withInstallationPublication(t.Context(), cfg, policy, nil, transport, nil))
			current := filepath.Join(cfg.Home, "current")
			versions := filepath.Join(cfg.Home, "versions")
			switch tc.boundary {
			case "launcher":
				mustWorkspace(t, os.Symlink(filepath.Join(current, cfg.Executable), cfg.Launcher))
			case "foreign launcher":
				mustWorkspace(t, os.Symlink("foreign", cfg.Launcher))
			case "absent":
				// Simulate staging still being outside versions/ at interruption.
				stage := filepath.Join(cfg.Home, ".leftover-staging")
				mustWorkspace(t, os.Mkdir(stage, 0700))
				mustWorkspace(t, os.Rename(filepath.Join(versions, want.Pending), filepath.Join(stage, want.Pending)))
			case "switched", "confirmed", "tampered confirmed":
				mustWorkspace(t, os.Remove(current))
				mustWorkspace(t, os.Symlink(filepath.Join("versions", want.Pending), current))
				if tc.boundary != "switched" {
					confirmed := want
					confirmed.Active, confirmed.Previous, confirmed.Pending = want.Pending, want.Active, ""
					data, err := json.Marshal(confirmed)
					mustWorkspace(t, err)
					mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "state", installationRecordName), data, 0600))
				}
				if tc.boundary == "tampered confirmed" {
					mustWorkspace(t, os.WriteFile(filepath.Join(versions, want.Active, "LICENSE"), []byte("modified"), 0600))
				}
			case "tampered pending":
				mustWorkspace(t, os.WriteFile(filepath.Join(versions, want.Pending, "LICENSE"), []byte("modified"), 0600))
			case "extra evidence":
				mustWorkspace(t, os.Mkdir(filepath.Join(versions, want.Previous, preparedEvidenceDir, "foreign"), 0700))
			}
			before := testfixture.SnapshotTree(t, root)
			currentInfo, err := os.Lstat(current)
			mustWorkspace(t, err)
			launcher, err := os.Lstat(cfg.Launcher)
			if err != nil && (!tc.initial || !errors.Is(err, os.ErrNotExist)) {
				t.Fatal(err)
			}
			activate := func() error {
				return withLockedInstallation(t.Context(), cfg, func(tx *lockedInstallation) error {
					return tx.activate(t.Context(), policy, tc.recovering)
				})
			}
			if err := activate(); !errors.Is(err, tc.want) {
				t.Fatalf("activation = %v; want %v", err, tc.want)
			}
			if tc.want != nil || tc.boundary == "confirmed" {
				if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
					t.Fatal("activation changed a refused or confirmed layout")
				}
				assertActivationLinkIdentity(t, current, currentInfo, true)
			} else {
				assertActivationConfirmed(t, cfg, want, before, tc.boundary == "absent")
				assertActivationLinkIdentity(t, current, currentInfo, tc.initial || tc.boundary != "")
				confirmed := testfixture.SnapshotTree(t, root)
				mustWorkspace(t, activate())
				if !reflect.DeepEqual(confirmed, testfixture.SnapshotTree(t, root)) {
					t.Fatal("repeated activation changed a confirmed layout")
				}
			}
			if launcher != nil {
				assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
			}
		})
	}
}

func assertActivationConfirmed(t *testing.T, cfg InspectConfig, pending installationRecord, before map[string]string, canceled bool) {
	t.Helper()
	want := pending
	want.Pending = ""
	if !canceled {
		want.Active, want.Previous = pending.Pending, pending.Active
		if pending.Previous != "" {
			obsolete := filepath.Join(cfg.Home, "versions", pending.Previous, preparedEvidenceDir)
			for path := range before {
				if path == obsolete || strings.HasPrefix(path, obsolete+"/") {
					delete(before, path)
				}
			}
		}
	}
	status, err := Inspect(cfg)
	if err != nil || status != Managed {
		t.Fatalf("Inspect = %v, %v; want Managed", status, err)
	}
	data, err := json.Marshal(want)
	mustWorkspace(t, err)
	before[filepath.Join(cfg.Home, "state", installationRecordName)] = "-rw-------:" + string(data)
	after := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
	current := filepath.Join(cfg.Home, "current")
	for path, target := range map[string]string{current: "versions/" + want.Active, cfg.Launcher: filepath.Join(current, cfg.Executable)} {
		got, err := os.Readlink(path)
		if err != nil || got != target {
			t.Errorf("link %q = %q, %v; want %q", path, got, err, target)
		}
		delete(before, path)
		delete(after, path)
	}
	for path, value := range before {
		if after[path] != value {
			t.Errorf("unexpected entry at %q", path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("unexpected retained entry at %q", path)
		}
	}
}

func assertActivationLinkIdentity(t *testing.T, path string, before os.FileInfo, same bool) {
	t.Helper()
	after, err := os.Lstat(path)
	mustWorkspace(t, err)
	if os.SameFile(before, after) != same {
		t.Errorf("link %q: same inode = %t, want %t", path, !same, same)
	}
}
