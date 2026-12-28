package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/mod/semver"
)

// A borrowed lock scope, not an authorization to change the installation.
// Neither the handles nor the transaction may escape the synchronous callback.
type lockedInstallation struct {
	cfg                              InspectConfig
	homeParent, launcherParent, home *os.File
	device                           int32
}

// Acquire the parent before observing occupancy, then the Home inode (shared
// with payload-only preparation). An enrolling caller locks its private Home
// inode before publication and keeps it locked through the continuation.
func withLockedInstallation(ctx context.Context, cfg InspectConfig, use func(*lockedInstallation) error) (err error) {
	if err := checkEvidenceSupport(ctx); err != nil {
		return err
	}
	if !validSegment(cfg.Product) || !validAssetBasename(cfg.Executable) || !cleanAbsolute(cfg.Home) ||
		!cleanAbsolute(cfg.Launcher) || cfg.Home == "/" || cfg.Launcher == "/" || cfg.Home == cfg.Launcher {
		return ErrInvalidConfig
	}
	tx := &lockedInstallation{cfg: cfg}
	homeParentPath := filepath.Dir(cfg.Home)
	tx.homeParent, err = openInstallationDirectory(homeParentPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.homeParent.Close()) }()
	info, err := tx.homeParent.Stat()
	if err != nil {
		return err
	}
	tx.device = preparationDevice(info)
	if err := checkPreparationEntry(tx.homeParent, info, os.ModeDir, 0700, tx.device); err != nil {
		return err
	}
	if err := lockInstallationDirectory(tx.homeParent); err != nil {
		return err
	}
	if err := samePreparationEntry(homeParentPath, info); err != nil {
		return err
	}
	tx.launcherParent, err = openWritableInstallationDirectory(filepath.Dir(cfg.Launcher), tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.launcherParent.Close()) }()

	tx.home, err = openInstallationDirectory(cfg.Home)
	if errors.Is(err, os.ErrNotExist) {
		return use(tx)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.home.Close()) }()
	if err := lockInstallationDirectory(tx.home); err != nil {
		return err
	}
	if err := checkInstallationDirectory(cfg.Home, tx.home, tx.device); err != nil {
		return err
	}
	return use(tx)
}

func lockInstallationDirectory(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("skeleupdate: lock installation directory %q: %w", f.Name(), err)
	}
	return nil
}

func openInstallationDirectory(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a physical directory: %w", path, errInstallationLayout)
	}
	return os.OpenFile(path, preparationDirFlags, 0)
}

func openWritableInstallationDirectory(path string, device int32) (*os.File, error) {
	f, err := openInstallationDirectory(path)
	if err != nil {
		return nil, err
	}
	if err := checkInstallationDirectory(path, f, device); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func checkInstallationDirectory(path string, f *os.File, device int32) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := samePreparationEntry(path, info); err != nil {
		return err
	}
	return checkPreparationEntry(f, info, os.ModeDir, 0700, device)
}

// validate reuses the inspection transition contract, then independently
// authenticates all registered versions named by that layout. The only
// optional evidence is for a pending update whose directory is still absent.
// Call under withLockedInstallation, including for a future recovery, and
// keep the lock until all use of the result finishes.
func (tx *lockedInstallation) validate(ctx context.Context, policy preparedVersionPolicy) (_ installationRecord, _ InstallationStatus, err error) {
	var record installationRecord
	cfg := tx.cfg
	if policy.product != cfg.Product || policy.executable != cfg.Executable || policy.assetName == nil {
		return record, 0, ErrInvalidConfig
	}
	if tx.home == nil {
		if err := requireInstallationVacancy(tx.launcherParent, filepath.Base(cfg.Launcher)); err != nil {
			return record, 0, fmt.Errorf("skeleupdate: launcher without Home: %w", errors.Join(errInstallationLayout, err))
		}
		return record, Absent, nil
	}
	if err := checkInstallationDirectory(cfg.Home, tx.home, tx.device); err != nil {
		return record, 0, err
	}
	if err := validatePreparationEntry(filepath.Join(cfg.Home, "state"), os.ModeDir, 0700, tx.device); err != nil {
		return record, 0, err
	}
	if err := validatePreparationEntry(filepath.Join(cfg.Home, "state", installationRecordName), 0, 0400, tx.device); err != nil {
		return record, 0, err
	}
	versions, err := openWritableInstallationDirectory(filepath.Join(cfg.Home, "versions"), tx.device)
	if err != nil {
		return record, 0, err
	}
	defer func() { err = errors.Join(err, versions.Close()) }()
	status, record, err := classifyInstallation(cfg)
	if err != nil {
		return record, 0, err
	}
	if status != Managed && status != RecoveryRequired {
		return record, 0, errInstallationLayout
	}
	// The update and recovery paths cannot reconcile rollback intent.
	if record.Schema != 2 || record.Rollback || record.Active != "" && record.Pending != "" &&
		semver.Compare(fullVersion(record.Pending), fullVersion(record.Active)) <= 0 {
		return record, 0, errInstallationLayout
	}
	for _, tag := range []string{record.Active, record.Previous, record.Pending} {
		if tag == "" {
			continue
		}
		tagPolicy := policy.forInstallationTag(tag)
		if tag == record.Pending && record.Active != "" {
			vacancy := requireInstallationVacancy(versions, tag)
			if vacancy == nil {
				if _, err := tagPolicy.archiveLimit(); err != nil {
					return record, 0, err
				}
				continue // Inspect already required current to select Active.
			}
			if !errors.Is(vacancy, os.ErrExist) {
				return record, 0, vacancy
			}
		}
		if err := reauthorizePreparedVersion(ctx, versions, tagPolicy); err != nil {
			return record, 0, fmt.Errorf("skeleupdate: reauthorize version %q: %w", tag, err)
		}
	}
	return record, status, ctx.Err()
}

func (p preparedVersionPolicy) forInstallationTag(tag string) preparedVersionPolicy {
	p.release.Tag = tag
	p.release.AssetName = p.assetName(tag, "darwin_arm64")
	return p
}
