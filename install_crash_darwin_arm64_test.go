//go:build cgo && !ios

package skeleupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

const (
	crashOldest = "v1.0.0"
	crashActive = "v2.0.0"
	crashTarget = "v3.0.0"
)

func TestInstallationCrashRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("requires an APFS installation and a test subprocess")
	}
	for _, tc := range []struct {
		name, boundary    string
		initial, launcher bool
		status            InstallationStatus
		pending, current  string
		active, previous  string // After recovery.
		wantErr           error
	}{
		{"initial_private", "initial_private", true, false, Absent, "", "", "", "", installation.ErrLayout},
		{"initial_published", "published", true, false, RecoveryRequired, crashTarget, crashTarget, crashTarget, "", nil},
		{"initial_launcher", "initial_launcher", true, true, RecoveryRequired, crashTarget, crashTarget, crashTarget, "", nil},
		{"update_staged", "update_staged", false, true, Managed, "", crashActive, crashActive, crashOldest, nil},
		{"update_intent", "update_intent", false, true, RecoveryRequired, crashTarget, crashActive, crashActive, crashOldest, nil},
		{"authorized_intent", "update_intent", false, true, RecoveryRequired, crashTarget, crashActive, crashActive, crashOldest, nil},
		{"update_published", "published", false, true, RecoveryRequired, crashTarget, crashActive, crashTarget, crashActive, nil},
		{"update_switched", "update_switched", false, true, RecoveryRequired, crashTarget, crashTarget, crashTarget, crashActive, nil},
		{"update_confirmed", "update_confirmed", false, true, Managed, "", crashTarget, crashTarget, crashActive, nil},
		{"foreign_launcher", "published", true, false, RecoveryRequired, crashTarget, crashTarget, "", "", installation.ErrLayout},
		{"missing_evidence", "published", false, true, RecoveryRequired, crashTarget, crashActive, "", "", installation.ErrLayout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, bodies := installReleaseFixture(t, "", crashOldest, crashActive, crashTarget)
			requests := testfixture.ServeInstallReleases(t, bodies)
			transport := http.DefaultTransport
			root := filepath.Dir(cfg.Home)
			mustWorkspace(t, os.WriteFile(filepath.Join(root, "shared"), []byte("shared data"), 0600))
			var downloads int32
			if !tc.initial {
				mustWorkspace(t, Install(t.Context(), cfg, crashOldest))
				mustWorkspace(t, Install(t.Context(), cfg, crashActive))
				downloads = 8
				for _, name := range []string{"config", "data", "versions/unregistered"} {
					dir := filepath.Join(cfg.Home, name)
					mustWorkspace(t, os.Mkdir(dir, 0700))
					mustWorkspace(t, os.WriteFile(filepath.Join(dir, "keep"), []byte(name), 0600))
				}
			}
			before := testfixture.SnapshotTree(t, root)
			launcher, err := os.Lstat(cfg.Launcher)
			if err != nil && (!tc.initial || !errors.Is(err, os.ErrNotExist)) {
				t.Fatal(err)
			}
			earlyUpdate := tc.boundary == "update_staged" || tc.boundary == "update_intent"
			recordPath := filepath.Join(cfg.Home, "state", installationRecordName)
			currentPath := filepath.Join(cfg.Home, "current")
			var originalRecord, originalCurrent os.FileInfo
			if earlyUpdate {
				assertInstalled(t, cfg, crashActive, crashOldest)
				originalRecord, err = os.Lstat(recordPath)
				mustWorkspace(t, err)
				originalCurrent, err = os.Lstat(currentPath)
				mustWorkspace(t, err)
			}
			kill := startInstallationCrashChild(t, tc.boundary, crashChildFixture{Layout: cfg.InspectConfig, PublicKey: cfg.PublicKey, Releases: bodies, Authorized: tc.name == "authorized_intent"})

			paused := testfixture.SnapshotTree(t, root)
			if earlyUpdate {
				assertActivationLinkIdentity(t, recordPath, originalRecord, tc.pending == "")
				assertActivationLinkIdentity(t, currentPath, originalCurrent, true)
				assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
				if tc.pending == "" && paused[recordPath] != before[recordPath] {
					t.Fatal("staging changed the confirmed record before intent")
				}
			}
			for path, value := range before {
				if path != recordPath && path != currentPath && paused[path] != value {
					t.Errorf("child changed existing entry %q", path)
				}
			}
			if status, err := Inspect(cfg.InspectConfig); err != nil || status != tc.status {
				t.Fatalf("Inspect at interruption = %v, %v; want %v", status, err, tc.status)
			}
			var record installation.Record
			var current os.FileInfo
			if tc.status != Absent {
				record, err = installation.ReadRecord(installation.Layout(cfg.InspectConfig))
				mustWorkspace(t, err)
				active, previous := "", ""
				if !tc.initial {
					active, previous = crashActive, crashOldest
				}
				if tc.boundary == "update_confirmed" {
					active, previous = crashTarget, crashActive
				}
				if record.Active() != active || record.Previous() != previous || record.Pending() != tc.pending {
					t.Fatalf("interrupted record = %+v; want %q/%q/%q", record, active, previous, tc.pending)
				}
				current, err = os.Lstat(currentPath)
				mustWorkspace(t, err)
				if got, err := os.Readlink(currentPath); err != nil || got != "versions/"+tc.current {
					t.Fatalf("current at interruption = %q, %v; want versions/%s", got, err, tc.current)
				}
			}
			if !tc.launcher {
				if _, err := os.Lstat(cfg.Launcher); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("launcher at interruption should be absent: %v", err)
				}
			} else if launcher == nil {
				launcher, err = os.Lstat(cfg.Launcher)
				mustWorkspace(t, err)
			}
			assertCrashStaging(t, cfg, tc.boundary)

			testfixture.DenyNetwork(t)
			if earlyUpdate || tc.name == "initial_published" || tc.name == "update_published" {
				// Check each inode independently: both public calls try the parent
				// lock first, so their errors alone cannot prove the Home lock.
				assertPublicationLocked(t, root)
				assertPublicationLocked(t, cfg.Home)
				if err := Install(t.Context(), cfg, crashTarget); !errors.Is(err, syscall.EWOULDBLOCK) {
					t.Errorf("competing Install = %v; want EWOULDBLOCK", err)
				}
				assertRollbackRefused(t, cfg, syscall.EWOULDBLOCK, func() error {
					return Update(t.Context(), cfg, crashActive, crashTarget)
				})
				if err := Recover(t.Context(), cfg); !errors.Is(err, syscall.EWOULDBLOCK) {
					t.Errorf("competing Recover = %v; want EWOULDBLOCK", err)
				}
			}
			kill()
			if !reflect.DeepEqual(paused, testfixture.SnapshotTree(t, root)) {
				t.Fatal("competing calls or child termination changed the paused state")
			}

			if tc.status == RecoveryRequired {
				assertRollbackRefused(t, cfg, ErrUpdateUnavailable, func() error {
					return Update(t.Context(), cfg, crashActive, crashTarget)
				})
			}
			switch tc.name {
			case "foreign_launcher":
				mustWorkspace(t, os.Symlink("foreign", cfg.Launcher))
			case "missing_evidence":
				proof := filepath.Join(cfg.Home, "versions", crashTarget, preparedEvidenceDir, preparedArchive)
				mustWorkspace(t, os.Rename(proof, filepath.Join(root, "saved-archive")))
			}
			before = testfixture.SnapshotTree(t, root)
			for attempt := 1; attempt <= 2; attempt++ {
				if err := Recover(t.Context(), cfg); !errors.Is(err, tc.wantErr) {
					t.Fatalf("Recover #%d = %v; want %v", attempt, err, tc.wantErr)
				}
				if attempt == 1 && tc.wantErr == nil && tc.status == RecoveryRequired {
					assertActivationConfirmed(t, cfg.InspectConfig, record.Active(), record.Previous(), record.Pending(), before, tc.boundary == "update_intent")
					before = testfixture.SnapshotTree(t, root)
				} else if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
					t.Fatalf("Recover #%d modified a confirmed, ambiguous or absent installation", attempt)
				}
			}
			if tc.wantErr == nil {
				assertInstalled(t, cfg, tc.active, tc.previous)
			}
			if launcher != nil {
				assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
			}
			if current != nil {
				assertActivationLinkIdentity(t, currentPath, current, tc.wantErr != nil || tc.current == tc.active)
			}
			if got := requests.Load(); got != downloads {
				t.Fatalf("parent made %d release requests; want %d", got, downloads)
			}
			if tc.status == Absent {
				http.DefaultTransport = transport
				mustWorkspace(t, Install(t.Context(), cfg, crashOldest))
				assertInstalled(t, cfg, crashOldest, "")
				after := testfixture.SnapshotTree(t, root)
				for path, value := range before {
					if after[path] != value {
						t.Errorf("fresh Install adopted or changed %q", path)
					}
				}
				if got := requests.Load(); got != 4 {
					t.Errorf("fresh Install made %d requests; want 4", got)
				}
			}
		})
	}
}

func assertCrashStaging(t *testing.T, cfg InstallConfig, boundary string) {
	t.Helper()
	switch boundary {
	case "initial_private", "update_staged", "update_intent":
		base := cfg.Home
		if boundary == "initial_private" {
			base = filepath.Dir(base)
		}
		staging, err := filepath.Glob(filepath.Join(base, ".skeleupdate-*"))
		mustWorkspace(t, err)
		if len(staging) != 1 {
			t.Fatalf("expected one private staging directory, got %v", staging)
		}
		if boundary == "initial_private" {
			nested, err := filepath.Glob(filepath.Join(staging[0], ".skeleupdate-*"))
			mustWorkspace(t, err)
			if len(nested) != 1 {
				t.Fatalf("expected one nested staging directory, got %v", nested)
			}
			testfixture.AssertPreparedNames(t, staging[0], filepath.Base(nested[0]), "state", "versions")
		} else {
			dir, err := os.Open(staging[0])
			mustWorkspace(t, err)
			defer dir.Close()
			mustWorkspace(t, installation.ReauthorizeVersion(t.Context(), dir, cfg.preparedPolicy().ForInstallationTag(crashTarget), acquisitionErrors()))
			if _, err := os.Lstat(filepath.Join(cfg.Home, "versions", crashTarget)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("pending version already published: %v", err)
			}
		}
	}
}

type crashChildFixture struct {
	Layout         InspectConfig
	PublicKey      string
	Releases       map[string][]byte
	Authorized     bool
	LocalDirectory string
}

func startInstallationCrashChild(t *testing.T, boundary string, fixture crashChildFixture) func() {
	t.Helper()
	self, err := os.Executable()
	mustWorkspace(t, err)
	params, err := json.Marshal(fixture)
	mustWorkspace(t, err)
	ready, signal, err := os.Pipe()
	mustWorkspace(t, err)
	defer ready.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, self, "-test.run=^TestInstallationCrashChild$", "--", boundary)
	var output bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(params), &output, &output
	cmd.ExtraFiles = []*os.File{signal}
	err = cmd.Start()
	closeErr := signal.Close()
	mustWorkspace(t, err)
	waited := false
	wait := func() error {
		waited = true
		return cmd.Wait()
	}
	t.Cleanup(func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = wait()
		}
	})
	mustWorkspace(t, closeErr)
	var marker [1]byte
	if _, err := io.ReadFull(ready, marker[:]); err != nil || marker[0] != '!' {
		_ = cmd.Process.Kill()
		t.Fatalf("child did not reach %s: marker %q, read %v, exit %v\n%s", boundary, marker, err, wait(), &output)
	}
	return func() {
		t.Helper()
		mustWorkspace(t, cmd.Process.Kill())
		var exit *exec.ExitError
		err := wait()
		if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || ctx.Err() != nil {
			t.Fatalf("child did not die from the requested SIGKILL: %v, context %v\n%s", err, ctx.Err(), &output)
		}
	}
}

func TestInstallationCrashChild(t *testing.T) {
	// Only the self-exec command supplies the boundary and the readiness pipe.
	if n := len(os.Args); n < 3 || os.Args[n-2] != "--" {
		t.Skip("only run by the crash recovery tests")
	}
	boundary := os.Args[len(os.Args)-1]
	ready := os.NewFile(3, "crash readiness pipe")
	info, err := ready.Stat()
	mustWorkspace(t, err)
	if info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("crash readiness descriptor is not a pipe")
	}
	stop := func() error {
		t.Helper()
		_, err := ready.Write([]byte{'!'})
		mustWorkspace(t, err)
		mustWorkspace(t, syscall.Kill(os.Getpid(), syscall.SIGSTOP))
		t.Fatal("crash child unexpectedly resumed")
		return nil
	}
	var fixture crashChildFixture
	mustWorkspace(t, json.NewDecoder(os.Stdin).Decode(&fixture))
	cfg := InstallConfig{InspectConfig: fixture.Layout, Owner: "example", Repository: "tools",
		PublicKey: fixture.PublicKey, AssetName: testfixture.InstallAssetName, Notices: []string{"LICENSE"}}
	ctx := t.Context()
	switch boundary {
	case "enroll_published":
		requests := testfixture.ServeInstallReleases(t, nil)
		cfg = atInitialEnrollmentPublication(cfg, func() {
			if got := requests.Load(); got != 0 {
				t.Fatalf("child made %d HTTP requests during offline enrollment", got)
			}
			stop()
		})
		t.Fatalf("public EnrollLocal returned without interruption: %v", EnrollLocal(ctx, cfg, crashTarget, fixture.LocalDirectory))
	case "update_staged", "update_intent":
		requests := testfixture.ServeInstallReleases(t, fixture.Releases)
		observeUpdatePublication = func(intentSynced bool) {
			if intentSynced == (boundary == "update_intent") {
				if got := requests.Load(); got != 4 {
					t.Fatalf("child made %d release requests; want 4 before interruption", got)
				}
				stop()
			}
		}
		if fixture.Authorized {
			t.Fatalf("public Update returned without interruption: %v", Update(ctx, cfg, crashActive, crashTarget))
		}
		t.Fatalf("public Install returned without interruption: %v", Install(ctx, cfg, crashTarget))
	case "rollback_intent", "rollback_switched":
		testfixture.DenyNetwork(t)
		observeRollback = func(currentSwitched bool) {
			if currentSwitched == (boundary == "rollback_switched") {
				stop()
			}
		}
		t.Fatalf("public Rollback returned without interruption: %v", Rollback(ctx, cfg, rollbackSecond, rollbackFirst))
	}
	policy := cfg.preparedPolicy().ForInstallationTag(crashTarget)
	testfixture.DenyNetwork(t)
	transport := testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		endpoint, ok := strings.CutPrefix(req.URL.String(), "https://api.github.com/repos/example/tools/releases/")
		body, exists := fixture.Releases[endpoint]
		if !ok || !exists {
			t.Fatalf("unexpected release request: %s", req.URL)
		}
		if boundary == "initial_private" && endpoint == "tags/"+crashTarget {
			return nil, stop()
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	mustWorkspace(t, withInstallationPublication(ctx, cfg.InspectConfig, policy, nil, transport, func(tx installation.Transaction) error {
		if boundary == "published" {
			return stop()
		}
		record, status, err := tx.Validate(ctx, policy, false)
		mustWorkspace(t, err)
		if status != installation.RecoveryRequired {
			t.Fatalf("after publication: got %v; want RecoveryRequired", status)
		}
		switch boundary {
		case "initial_launcher":
			mustWorkspace(t, tx.ActivateInitialLauncher(false))
		case "update_switched", "update_confirmed":
			present, err := tx.SwitchCurrent(record)
			mustWorkspace(t, err)
			if !present {
				t.Fatal("published update target is absent")
			}
			if boundary == "update_confirmed" {
				mustWorkspace(t, tx.ConfirmIntent(record))
			}
		default:
			t.Fatalf("did not stop at %q", boundary)
		}
		return stop()
	}))
	t.Fatal("crash child returned without being killed")
}
