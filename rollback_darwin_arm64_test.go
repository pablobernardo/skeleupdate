//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"

	"aead.dev/minisign"
	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

const rollbackFirst, rollbackSecond, rollbackThird = "v1.0.0", "2.0.0", "v3.0.0"

func TestRollbackExchange(t *testing.T) {
	cfg, requests := installFixture(t, "", rollbackFirst, rollbackSecond)
	ctx := t.Context()
	t.Run("absent", func(t *testing.T) {
		assertRollbackRefused(t, cfg, ErrRollbackUnavailable, func() error {
			return Rollback(ctx, cfg, rollbackSecond, rollbackFirst)
		})
	})
	mustWorkspace(t, Install(ctx, cfg, rollbackFirst))
	t.Run("no previous", func(t *testing.T) {
		assertRollbackRefused(t, cfg, ErrRollbackUnavailable, func() error {
			return Rollback(ctx, cfg, rollbackFirst, "")
		})
	})
	mustWorkspace(t, Install(ctx, cfg, rollbackSecond))
	testfixture.DenyNetwork(t)

	for _, tc := range []struct{ name, from, to string }{
		{"stale source", rollbackThird, rollbackFirst},
		{"stale destination", rollbackSecond, rollbackThird},
		{"different tag spelling", "v" + rollbackSecond, rollbackFirst},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertRollbackRefused(t, cfg, ErrRollbackUnavailable, func() error {
				return Rollback(ctx, cfg, tc.from, tc.to)
			})
		})
	}

	// A rollback must authenticate the two exact versions while holding both
	// locks. The launcher, payloads, and both complete proofs stay in place.
	assetName := cfg.AssetName
	cfg.AssetName = func(tag, platform string) string {
		assertPublicationLocked(t, filepath.Dir(cfg.Home))
		assertPublicationLocked(t, cfg.Home)
		return assetName(tag, platform)
	}
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	launcher, err := os.Lstat(cfg.Launcher)
	mustWorkspace(t, err)
	t.Run("exchange", func(t *testing.T) {
		mustWorkspace(t, Rollback(ctx, cfg, rollbackSecond, rollbackFirst))
		assertRollbackConfirmed(t, cfg, before, rollbackFirst, rollbackSecond)
	})
	t.Run("repeat", func(t *testing.T) {
		assertRollbackRefused(t, cfg, ErrRollbackUnavailable, func() error {
			return Rollback(ctx, cfg, rollbackSecond, rollbackFirst)
		})
	})
	t.Run("reverse authorization", func(t *testing.T) {
		mustWorkspace(t, Rollback(ctx, cfg, rollbackFirst, rollbackSecond))
		assertRollbackConfirmed(t, cfg, before, rollbackSecond, rollbackFirst)
		if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
			t.Fatal("reverse exchange did not restore the original state")
		}
	})
	assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
	if got := requests.Load(); got != 8 {
		t.Errorf("Install and rollback made %d requests; want only the 8 fixture requests", got)
	}
}

func TestRollbackTransactionRejectsObserverReentry(t *testing.T) {
	for _, tc := range []struct {
		name     string
		switched bool
	}{
		{"after intent sync", false},
		{"after current switch", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout, release := publicationFixture(t)
			confirmedPublicationFixture(t, layout, release)
			cfg := InstallConfig{InspectConfig: layout}
			policy, _ := release(fixturePrevious)
			ctx := t.Context()
			root := filepath.Dir(cfg.Home)
			before := testfixture.SnapshotTree(t, root)
			var observed []bool
			err := withLockedInstallation(ctx, layout, func(tx installation.Transaction) error {
				copied := tx
				return tx.Rollback(ctx, policy, fixtureActive, fixturePrevious, ErrRollbackUnavailable, func(switched bool) {
					observed = append(observed, switched)
					if switched != tc.switched {
						return
					}
					want := InstallationInfo{Status: RecoveryRequired, ActiveTag: fixtureActive, PreviousTag: fixturePrevious}
					if got, err := InspectInstallation(layout); err != nil || got != want {
						t.Fatalf("observed installation = %+v, %v; want %+v", got, err, want)
					}
					currentTag := fixtureActive
					if switched {
						currentTag = fixturePrevious
					}
					target := filepath.Join("versions", currentTag)
					if got, err := os.Readlink(filepath.Join(cfg.Home, "current")); err != nil || got != target {
						t.Fatalf("observed current = %q, %v; want %q", got, err, target)
					}
					validate := func() error {
						// Recovery validation accepts rollback intent when no operation is in flight.
						record, status, err := copied.Validate(ctx, policy, true)
						if record != (installation.Record{}) || status != 0 {
							t.Errorf("overlapping validation returned record %+v and status %v; want zero values", record, status)
						}
						return err
					}
					assertRollbackRefused(t, cfg, syscall.EWOULDBLOCK, validate)
					assertRollbackRefused(t, cfg, syscall.EWOULDBLOCK, func() error {
						done := make(chan error, 1)
						go func() { done <- validate() }()
						return <-done
					})
				})
			})
			mustWorkspace(t, err)
			if !reflect.DeepEqual(observed, []bool{false, true}) {
				t.Fatalf("observer calls = %v; want [false true]", observed)
			}
			assertRollbackConfirmed(t, cfg, before, fixturePrevious, fixtureActive)
			assertStoredRecordBytes(t, layout, boundRecordBytes(layout, fixturePrevious, fixtureActive, ""))
		})
	}
}

func TestRollbackConcurrentPair(t *testing.T) {
	cfg, requests := installFixture(t, "", rollbackFirst, rollbackSecond)
	mustWorkspace(t, Install(t.Context(), cfg, rollbackFirst))
	mustWorkspace(t, Install(t.Context(), cfg, rollbackSecond))
	testfixture.DenyNetwork(t)
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	launcher, err := os.Lstat(cfg.Launcher)
	mustWorkspace(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	winner := cfg
	pause := true
	winner.AssetName = func(tag, platform string) string {
		// The winner reaches installed evidence selection under both locks.
		if pause {
			pause = false
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return cfg.AssetName(tag, platform)
	}
	var winnerErr error
	go func() {
		defer close(done)
		winnerErr = Rollback(ctx, winner, rollbackSecond, rollbackFirst)
	}()
	defer func() {
		cancel()
		<-done
	}()
	select {
	case <-entered:
	case <-done:
		t.Fatalf("first Rollback returned before checking evidence: %v", winnerErr)
	case <-ctx.Done():
		t.Fatal("first Rollback did not reach evidence selection")
	}
	assertPublicationLocked(t, root)
	assertPublicationLocked(t, cfg.Home)
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("rollback mutated the installation before verifying both proofs")
	}
	samePair := func() error { return Rollback(ctx, cfg, rollbackSecond, rollbackFirst) }
	assertRollbackRefused(t, cfg, syscall.EWOULDBLOCK, samePair)
	close(release)
	<-done
	mustWorkspace(t, winnerErr)
	assertRollbackConfirmed(t, cfg, before, rollbackFirst, rollbackSecond)
	assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
	assertRollbackRefused(t, cfg, ErrRollbackUnavailable, samePair)
	if got := requests.Load(); got != 8 {
		t.Errorf("fixture requests = %d; want 8 setup requests", got)
	}
}

func TestRollbackRejectsAmbiguousCurrent(t *testing.T) {
	cfg, _ := installFixture(t, "", rollbackFirst, rollbackSecond)
	ctx := t.Context()
	mustWorkspace(t, Install(ctx, cfg, rollbackFirst))
	mustWorkspace(t, Install(ctx, cfg, rollbackSecond))
	stageRollbackIntent(t, cfg, rollbackThird)
	testfixture.DenyNetwork(t)
	assertRollbackRefused(t, cfg, ErrUpdateUnavailable, func() error {
		return Update(ctx, cfg, rollbackSecond, rollbackThird)
	})
	assertRollbackRefused(t, cfg, installation.ErrLayout, func() error { return Recover(ctx, cfg) })
	assertRollbackRefused(t, cfg, installation.ErrLayout, func() error {
		return Rollback(ctx, cfg, rollbackSecond, rollbackFirst)
	})
}

func TestInstallRejectsRollbackIntentBeforeProof(t *testing.T) {
	for _, current := range []struct{ name, tag string }{
		{"before switch", rollbackSecond},
		{"after switch", rollbackFirst},
	} {
		t.Run(current.name, func(t *testing.T) {
			for _, proof := range []struct {
				name string
				want error
			}{
				{"changed pin", ErrAuthentication},
				{"corrupted archive", ErrChecksumMismatch},
			} {
				t.Run(proof.name, func(t *testing.T) {
					cfg, requests := installFixture(t, "", rollbackFirst, rollbackSecond, rollbackThird)
					ctx := t.Context()
					mustWorkspace(t, Install(ctx, cfg, rollbackFirst))
					mustWorkspace(t, Install(ctx, cfg, rollbackSecond))
					stageRollbackIntent(t, cfg, current.tag)
					assertRollbackRefused(t, cfg, ErrUpdateUnavailable, func() error {
						return Update(ctx, cfg, rollbackSecond, rollbackThird)
					})
					if proof.want == ErrAuthentication {
						other, _, err := minisign.GenerateEdDSAKey(nil)
						mustWorkspace(t, err)
						cfg.PublicKey = other.String()
					} else {
						archive := filepath.Join(cfg.Home, "versions", rollbackFirst, preparedEvidenceDir, preparedArchive)
						data, err := os.ReadFile(archive)
						mustWorkspace(t, err)
						data[0] ^= 0x80
						mustWorkspace(t, os.WriteFile(archive, data, 0600))
					}
					info, err := InspectInstallation(cfg.InspectConfig)
					want := InstallationInfo{Status: RecoveryRequired, ActiveTag: rollbackSecond, PreviousTag: rollbackFirst}
					if err != nil || info != want {
						t.Fatalf("InspectInstallation = %+v, %v; want %+v", info, err, want)
					}

					assetName := cfg.AssetName
					var retainedTags []string
					cfg.AssetName = func(tag, platform string) string {
						if tag != rollbackThird {
							retainedTags = append(retainedTags, tag)
						}
						return assetName(tag, platform)
					}
					testfixture.DenyNetwork(t)
					assertRollbackRefused(t, cfg, installation.ErrLayout, func() error {
						return Install(ctx, cfg, rollbackThird)
					})
					if len(retainedTags) != 0 {
						t.Errorf("Install selected assets for retained tags %v; want no retained proof checks", retainedTags)
					}
					assertRollbackRefused(t, cfg, proof.want, func() error { return Recover(ctx, cfg) })
					if got := requests.Load(); got != 8 {
						t.Errorf("fixture received %d requests; want only the 8 setup requests", got)
					}
				})
			}
		})
	}
}

func TestInstallAndRecoverPreserveVersionsDirectoryError(t *testing.T) {
	for _, directory := range []string{"missing", "symlink"} {
		t.Run(directory, func(t *testing.T) {
			cfg, requests := installFixture(t, "", rollbackFirst, rollbackSecond)
			mustWorkspace(t, Install(t.Context(), cfg, rollbackFirst))
			versions := filepath.Join(cfg.Home, "versions")
			saved := filepath.Join(filepath.Dir(cfg.Home), "saved-versions")
			mustWorkspace(t, os.Rename(versions, saved))
			if directory == "symlink" {
				mustWorkspace(t, os.Symlink(saved, versions))
			}
			testfixture.DenyNetwork(t)

			for _, operation := range []string{"Install", "Recover"} {
				t.Run(operation, func(t *testing.T) {
					run := func() error {
						if operation == "Install" {
							return Install(t.Context(), cfg, rollbackSecond)
						}
						return Recover(t.Context(), cfg)
					}
					if directory == "missing" {
						assertRollbackRefused(t, cfg, os.ErrNotExist, run)
					} else {
						assertRollbackRefused(t, cfg, installation.ErrLayout, func() error {
							err := run()
							want := fmt.Sprintf("%q is not a physical directory: %v", versions, installation.ErrLayout)
							if err == nil || err.Error() != want {
								t.Errorf("%s = %v; want %s", operation, err, want)
							}
							return err
						})
					}
					if got := requests.Load(); got != 4 {
						t.Errorf("fixture received %d requests; want only the 4 setup requests", got)
					}
				})
			}
		})
	}
}

func TestRollbackRefusesUnverifiedPair(t *testing.T) {
	cfg, _ := installFixture(t, "", rollbackFirst, rollbackSecond)
	mustWorkspace(t, Install(t.Context(), cfg, rollbackFirst))
	mustWorkspace(t, Install(t.Context(), cfg, rollbackSecond))
	testfixture.DenyNetwork(t)
	checkRollbackEvidenceFailures(t, cfg, func(cfg InstallConfig) error {
		return Rollback(t.Context(), cfg, rollbackSecond, rollbackFirst)
	})
}

func checkRollbackEvidenceFailures(t *testing.T, cfg InstallConfig, run func(InstallConfig) error) {
	t.Helper()
	t.Run("missing target proof", func(t *testing.T) {
		root := filepath.Dir(cfg.Home)
		proof := filepath.Join(cfg.Home, "versions", rollbackFirst, preparedEvidenceDir, preparedArchive)
		moved := filepath.Join(root, "hidden-archive")
		mustWorkspace(t, os.Rename(proof, moved))
		assertRollbackRefused(t, cfg, installation.ErrLayout, func() error { return run(cfg) })
		mustWorkspace(t, os.Rename(moved, proof))
	})
	t.Run("altered source proof", func(t *testing.T) {
		proof := filepath.Join(cfg.Home, "versions", rollbackSecond, preparedEvidenceDir, preparedManifest)
		original, err := os.ReadFile(proof)
		mustWorkspace(t, err)
		mustWorkspace(t, os.WriteFile(proof, []byte("altered signed manifest"), 0600))
		assertRollbackRefused(t, cfg, ErrAuthentication, func() error { return run(cfg) })
		mustWorkspace(t, os.WriteFile(proof, original, 0600))
	})
	t.Run("unauthorized signing key", func(t *testing.T) {
		other, _, err := minisign.GenerateEdDSAKey(nil)
		mustWorkspace(t, err)
		wrong := cfg
		wrong.PublicKey = other.String()
		assertRollbackRefused(t, cfg, ErrAuthentication, func() error { return run(wrong) })
	})
}

func stageRollbackIntent(t *testing.T, cfg InstallConfig, current string) {
	t.Helper()
	boundary := "rollback_intent"
	if current == rollbackFirst {
		boundary = "rollback_switched"
	}
	kill := startInstallationCrashChild(t, boundary, crashChildFixture{Layout: cfg.InspectConfig, PublicKey: cfg.PublicKey})
	kill()
	if current == rollbackFirst || current == rollbackSecond {
		return
	}
	// The ambiguous-current case corrupts only the link after Rollback has
	// persisted a real intent. Keep that replacement under both locks.
	mustWorkspace(t, withLockedInstallation(t.Context(), cfg.InspectConfig, func(installation.Transaction) error {
		link := filepath.Join(cfg.Home, "fixture-current")
		if err := os.Symlink(filepath.Join("versions", current), link); err != nil {
			return err
		}
		return os.Rename(link, filepath.Join(cfg.Home, "current"))
	}))
}

func assertRollbackRefused(t *testing.T, cfg InstallConfig, want error, run func() error) {
	t.Helper()
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	entries := make(map[string]os.FileInfo)
	for _, path := range []string{cfg.Launcher, filepath.Join(cfg.Home, "current"), filepath.Join(cfg.Home, "state", installationRecordName)} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		mustWorkspace(t, err)
		entries[path] = info
	}
	if err := run(); !errors.Is(err, want) {
		t.Errorf("operation = %v; want %v", err, want)
	}
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("operation changed state that must be preserved")
	}
	for path, info := range entries {
		assertActivationLinkIdentity(t, path, info, true)
	}
}

func assertRollbackConfirmed(t *testing.T, cfg InstallConfig, before map[string]string, active, previous string) {
	t.Helper()
	info, err := InspectInstallation(cfg.InspectConfig)
	want := InstallationInfo{Status: Managed, ActiveTag: active, PreviousTag: previous}
	if err != nil || info != want {
		t.Fatalf("InspectInstallation = %+v, %v; want %+v", info, err, want)
	}
	current := filepath.Join(cfg.Home, "current")
	got, err := os.Readlink(current)
	if target := filepath.Join("versions", active); err != nil || got != target {
		t.Fatalf("current = %q, %v; want %q", got, err, target)
	}
	after := testfixture.SnapshotTree(t, filepath.Dir(cfg.Home))
	for _, path := range []string{current, filepath.Join(cfg.Home, "state", installationRecordName)} {
		after[path] = before[path]
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("rollback changed an entry other than the record or current")
	}
}
