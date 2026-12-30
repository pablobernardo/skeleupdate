//go:build cgo && !ios

package skeleupdate

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestRollbackCrashRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("requires an APFS installation and a test subprocess")
	}
	for _, tc := range []struct{ boundary, current, previous string }{
		{"rollback_intent", rollbackSecond, rollbackFirst},
		{"rollback_switched", rollbackFirst, rollbackSecond},
	} {
		t.Run(tc.boundary, func(t *testing.T) {
			cfg, requests := installFixture(t, "", rollbackFirst, rollbackSecond, rollbackThird)
			ctx := t.Context()
			mustWorkspace(t, Install(ctx, cfg, rollbackFirst))
			mustWorkspace(t, Install(ctx, cfg, rollbackSecond))
			root := filepath.Dir(cfg.Home)
			mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "user-data"), []byte("synthetic user data"), 0600))
			testfixture.DenyNetwork(t)

			before := testfixture.SnapshotTree(t, root)
			currentPath := filepath.Join(cfg.Home, "current")
			recordPath := filepath.Join(cfg.Home, "state", installationRecordName)
			current, err := os.Lstat(currentPath)
			mustWorkspace(t, err)
			launcher, err := os.Lstat(cfg.Launcher)
			mustWorkspace(t, err)
			originalRecord, err := os.Lstat(recordPath)
			mustWorkspace(t, err)
			wantData := boundRecordBytes(cfg.InspectConfig, rollbackSecond, rollbackFirst, "")
			assertStoredRecordBytes(t, cfg.InspectConfig, wantData)

			kill := startInstallationCrashChild(t, tc.boundary, crashChildFixture{Layout: cfg.InspectConfig, PublicKey: cfg.PublicKey})
			info, err := InspectInstallation(cfg.InspectConfig)
			want := InstallationInfo{Status: RecoveryRequired, ActiveTag: rollbackSecond, PreviousTag: rollbackFirst}
			if err != nil || info != want {
				t.Fatalf("InspectInstallation at interruption = %+v, %v; want %+v", info, err, want)
			}
			_, record, err := installation.Classify(installation.Layout(cfg.InspectConfig))
			if err != nil || record.Active() != rollbackSecond || record.Previous() != rollbackFirst ||
				record.Pending() != "" || !record.RollbackPending() {
				t.Fatalf("interrupted record = %+v, %v; want rollback intent for %q to %q", record, err, rollbackSecond, rollbackFirst)
			}
			assertStoredRecordBytes(t, cfg.InspectConfig, strings.TrimSuffix(wantData, "}")+`,"rollback":true}`)
			if got, err := os.Readlink(currentPath); err != nil || got != "versions/"+tc.current {
				t.Fatalf("interrupted current = %q, %v; want versions/%s", got, err, tc.current)
			}
			assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
			assertActivationLinkIdentity(t, recordPath, originalRecord, false)
			assertActivationLinkIdentity(t, currentPath, current, tc.current == rollbackSecond)
			pausedCurrent, err := os.Lstat(currentPath)
			mustWorkspace(t, err)
			paused := testfixture.SnapshotTree(t, root)
			before[recordPath], before[currentPath] = paused[recordPath], paused[currentPath]
			if !reflect.DeepEqual(before, paused) {
				t.Fatal("rollback changed an entry other than the record or current")
			}

			assertPublicationLocked(t, root)
			assertPublicationLocked(t, cfg.Home)
			assertRollbackRefused(t, cfg, syscall.EWOULDBLOCK, func() error { return Recover(ctx, cfg) })
			assertRollbackRefused(t, cfg, syscall.EWOULDBLOCK, func() error {
				return Rollback(ctx, cfg, rollbackSecond, rollbackFirst)
			})
			kill()
			if !reflect.DeepEqual(paused, testfixture.SnapshotTree(t, root)) {
				t.Fatal("child termination changed the paused state")
			}

			assertRollbackRefused(t, cfg, installation.ErrLayout, func() error { return Install(ctx, cfg, rollbackThird) })
			assertRollbackRefused(t, cfg, ErrRollbackUnavailable, func() error {
				return Rollback(ctx, cfg, rollbackSecond, rollbackFirst)
			})
			checkRollbackEvidenceFailures(t, cfg, func(cfg InstallConfig) error { return Recover(ctx, cfg) })
			mustWorkspace(t, Recover(ctx, cfg))
			assertRollbackConfirmed(t, cfg, paused, tc.current, tc.previous)
			assertActivationLinkIdentity(t, currentPath, pausedCurrent, true)
			assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
			assertRollbackRefused(t, cfg, nil, func() error { return Recover(ctx, cfg) })
			if got := requests.Load(); got != 8 {
				t.Errorf("fixture requests = %d; want 8 setup requests", got)
			}
		})
	}
}
