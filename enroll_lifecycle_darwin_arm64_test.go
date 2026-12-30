//go:build cgo && !ios

package skeleupdate

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"syscall"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestEnrollLocalContention(t *testing.T) {
	const first, second = "v1.0.0", "v2.0.0"
	for _, tc := range []struct {
		winner string
		http   int32
	}{{"EnrollLocal", 0}, {"Install", 4}} {
		t.Run(tc.winner+" wins", func(t *testing.T) {
			cfg, bodies := installReleaseFixture(t, "", first, second)
			origin := writeLocalRelease(t, cfg, first, bodies, 1)
			other := writeLocalRelease(t, cfg, second, bodies, 4)
			requests := testfixture.ServeInstallReleases(t, bodies)
			root := filepath.Dir(cfg.Home)
			ready, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			finish := sync.OnceFunc(func() { close(resume); <-done })
			defer finish()
			winner := atInitialEnrollmentPublication(cfg, func() { close(ready); <-resume })
			var winnerErr error
			go func() {
				defer close(done)
				if tc.winner == "Install" {
					winnerErr = Install(t.Context(), winner, first)
				} else {
					winnerErr = EnrollLocal(t.Context(), winner, first, origin)
				}
			}()
			select {
			case <-ready:
			case <-done:
				t.Fatalf("%s returned before the locked checkpoint: %v", tc.winner, winnerErr)
			}

			assertInitialEnrollmentPending(t, cfg.InspectConfig, first)
			assertPublicationLocked(t, root)
			assertPublicationLocked(t, cfg.Home)
			paused := testfixture.SnapshotTree(t, root)
			if err := EnrollLocal(t.Context(), cfg, second, other); !errors.Is(err, syscall.EWOULDBLOCK) {
				t.Errorf("overlapping EnrollLocal = %v; want EWOULDBLOCK", err)
			}
			if tc.winner == "EnrollLocal" {
				if err := Install(t.Context(), cfg, second); !errors.Is(err, syscall.EWOULDBLOCK) {
					t.Errorf("overlapping Install = %v; want EWOULDBLOCK", err)
				}
			}
			if !reflect.DeepEqual(paused, testfixture.SnapshotTree(t, root)) || requests.Load() != tc.http {
				t.Fatalf("contender changed the paused winner or made requests: total = %d, want %d", requests.Load(), tc.http)
			}

			if tc.winner == "EnrollLocal" {
				// Swap the origin after authentication, before activation reauthorizes
				// the published bytes. The original signed artifact must still win.
				archive := filepath.Join(origin, cfg.AssetName(first, "darwin_arm64"))
				mustWorkspace(t, os.Rename(archive, archive+".original"))
				mustWorkspace(t, os.WriteFile(archive, bodies["assets/4"], 0644))
			}
			finish()
			mustWorkspace(t, winnerErr)
			_, executable := assertPublicInstallation(t, cfg.InspectConfig, first, "")
			assertFirstEnrollmentEvidence(t, cfg, first, bodies)
			confirmed := testfixture.SnapshotTree(t, root)
			if err := EnrollLocal(t.Context(), cfg, second, other); !errors.Is(err, os.ErrExist) {
				t.Errorf("retry after winner completed = %v; want os.ErrExist", err)
			}
			_, active := assertPublicInstallation(t, cfg.InspectConfig, first, "")
			if !os.SameFile(executable, active) || !reflect.DeepEqual(confirmed, testfixture.SnapshotTree(t, root)) || requests.Load() != tc.http {
				t.Fatalf("retry changed the confirmed winner or made requests: total = %d, want %d", requests.Load(), tc.http)
			}
		})
	}
}

func TestEnrollLocalRefusesHistoricalInstallation(t *testing.T) {
	const historical, target = "v1.0.0", "v2.0.0"
	cfg, bodies := installReleaseFixture(t, "", target)
	origin := writeLocalRelease(t, cfg, target, bodies, 1)
	requests := testfixture.ServeInstallReleases(t, bodies)
	version := filepath.Join(cfg.Home, "versions", historical)
	state := filepath.Join(cfg.Home, "state")
	mustWorkspace(t, os.MkdirAll(version, 0700))
	mustWorkspace(t, os.Mkdir(state, 0700))
	mustWorkspace(t, os.WriteFile(filepath.Join(state, installationRecordName), []byte(`{"schema":1,"product":"demo","active":"v1.0.0"}`), 0600))
	mustWorkspace(t, os.WriteFile(filepath.Join(version, cfg.Executable), append(testfixture.SyntheticPreparedExecutable(), historical...), 0700))
	mustWorkspace(t, os.Symlink(filepath.Join("versions", historical), filepath.Join(cfg.Home, "current")))
	mustWorkspace(t, os.Symlink(filepath.Join(cfg.Home, "current", cfg.Executable), cfg.Launcher))
	_, executable := assertPublicInstallation(t, cfg.InspectConfig, historical, "")

	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	if err := EnrollLocal(t.Context(), cfg, target, origin); !errors.Is(err, os.ErrExist) {
		t.Errorf("EnrollLocal on a historical layout = %v; want os.ErrExist", err)
	}
	assertRollbackRefused(t, cfg, ErrUpdateUnavailable, func() error {
		return Update(t.Context(), cfg, historical, target)
	})
	_, active := assertPublicInstallation(t, cfg.InspectConfig, historical, "")
	if !os.SameFile(executable, active) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) || requests.Load() != 0 {
		t.Fatalf("enrollment changed the historical layout or made HTTP requests: requests = %d", requests.Load())
	}
}

func TestEnrollLocalCrashLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("requires an APFS installation and a test subprocess")
	}
	const first, next = crashTarget, "v4.0.0"
	cfg, bodies := installReleaseFixture(t, "", first, next)
	origin := writeLocalRelease(t, cfg, first, bodies, 1)
	original := testfixture.SnapshotTree(t, origin)
	requests := testfixture.ServeInstallReleases(t, bodies)
	root := filepath.Dir(cfg.Home)
	kill := startInstallationCrashChild(t, "enroll_published", crashChildFixture{
		Layout: cfg.InspectConfig, PublicKey: cfg.PublicKey, LocalDirectory: origin,
	})
	assertInitialEnrollmentPending(t, cfg.InspectConfig, first)
	assertPublicationLocked(t, root)
	assertPublicationLocked(t, cfg.Home)
	paused := testfixture.SnapshotTree(t, root)
	kill() // Verify that the publisher's process actually died from SIGKILL.
	if err := EnrollLocal(t.Context(), cfg, first, origin); !errors.Is(err, os.ErrExist) {
		t.Errorf("EnrollLocal on pending publication = %v; want os.ErrExist", err)
	}
	assertInitialEnrollmentPending(t, cfg.InspectConfig, first)
	if !reflect.DeepEqual(paused, testfixture.SnapshotTree(t, root)) ||
		!reflect.DeepEqual(original, testfixture.SnapshotTree(t, origin)) || requests.Load() != 0 {
		t.Fatalf("interrupted or rejected enrollment changed paused state or made HTTP requests: requests = %d", requests.Load())
	}
	assertFirstEnrollmentEvidence(t, cfg, first, bodies)
	mustWorkspace(t, os.RemoveAll(origin)) // Only the synthetic release under t.TempDir.
	if _, err := os.Lstat(origin); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture origin still accessible: %v", err)
	}

	pending := testfixture.SnapshotTree(t, root)
	untrusted := cfg
	untrusted.Repository = "other"
	if err := Recover(t.Context(), untrusted); !errors.Is(err, ErrAuthentication) {
		t.Errorf("Recover with mismatched trust identity = %v; want ErrAuthentication", err)
	}
	if !reflect.DeepEqual(pending, testfixture.SnapshotTree(t, root)) || requests.Load() != 0 {
		t.Fatalf("unauthorized recovery changed pending state or made HTTP requests: requests = %d", requests.Load())
	}
	mustWorkspace(t, Recover(t.Context(), cfg))
	_, originalExecutable := assertPublicInstallation(t, cfg.InspectConfig, first, "")
	confirmed := testfixture.SnapshotTree(t, root)
	mustWorkspace(t, Recover(t.Context(), cfg))
	assertPublicInstallation(t, cfg.InspectConfig, first, "")
	if !reflect.DeepEqual(confirmed, testfixture.SnapshotTree(t, root)) || requests.Load() != 0 {
		t.Fatalf("repeat recovery changed the confirmed installation or recovery made HTTP requests: requests = %d", requests.Load())
	}

	mustWorkspace(t, Install(t.Context(), cfg, next))
	_, updated := assertPublicInstallation(t, cfg.InspectConfig, next, first)
	if got := requests.Load(); got != 4 {
		t.Fatalf("simulated update made %d HTTP requests; want 4", got)
	}
	updatedState := testfixture.SnapshotTree(t, root)
	mustWorkspace(t, Rollback(t.Context(), cfg, next, first))
	_, rolledBack := assertPublicInstallation(t, cfg.InspectConfig, first, next)
	mustWorkspace(t, Rollback(t.Context(), cfg, first, next))
	_, reversed := assertPublicInstallation(t, cfg.InspectConfig, next, first)
	assertFirstEnrollmentEvidence(t, cfg, first, bodies)
	if !os.SameFile(originalExecutable, rolledBack) || !os.SameFile(updated, reversed) ||
		!reflect.DeepEqual(updatedState, testfixture.SnapshotTree(t, root)) || requests.Load() != 4 {
		t.Fatalf("rollback round trip replaced versions, changed their state or made HTTP requests: total = %d", requests.Load())
	}
}

// The initial tag is selected before locking and again during activation.
// Pause on the latter call, once the pending Home is visible under both locks.
func atInitialEnrollmentPublication(cfg InstallConfig, checkpoint func()) InstallConfig {
	assetName := cfg.AssetName
	cfg.AssetName = func(tag, platform string) string {
		if _, err := os.Lstat(cfg.Home); err == nil && checkpoint != nil {
			checkpoint()
			checkpoint = nil
		}
		return assetName(tag, platform)
	}
	return cfg
}

func assertInitialEnrollmentPending(t *testing.T, cfg InspectConfig, tag string) {
	t.Helper()
	assertPendingPublication(t, cfg, installationRecord{
		Schema: 2, Product: cfg.Product, Home: cfg.Home, Launcher: cfg.Launcher,
		Executable: cfg.Executable, Pending: tag,
	})
}

func assertFirstEnrollmentEvidence(t *testing.T, cfg InstallConfig, tag string, bodies map[string][]byte) {
	t.Helper()
	proof := filepath.Join(cfg.Home, "versions", tag, preparedEvidenceDir)
	for name, asset := range map[string]string{preparedArchive: "assets/1", preparedManifest: "assets/2", preparedSignature: "assets/3"} {
		got, err := os.ReadFile(filepath.Join(proof, name))
		if err != nil || !bytes.Equal(got, bodies[asset]) {
			t.Errorf("retained %s differs from the original signed release: %v", name, err)
		}
	}
}
