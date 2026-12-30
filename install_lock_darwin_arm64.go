package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

// A borrowed lock scope, not an authorization to change the installation.
// Neither the handles nor the transaction may escape the synchronous callback.
type lockedInstallation struct {
	cfg                              InspectConfig
	homeParent, launcherParent, home *os.File
	device                           int32
}

// Acquire the parent before observing occupancy, then the Home inode.
// An enrolling caller locks its private Home
// inode before publication and keeps it locked through the continuation.
func withLockedInstallation(ctx context.Context, cfg InspectConfig, use func(*lockedInstallation) error) (err error) {
	if err := installation.CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	if !release.ValidSegment(cfg.Product) || !release.ValidAssetBasename(cfg.Executable) || !cleanAbsolute(cfg.Home) ||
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
	tx.device = installation.PreparationDevice(info)
	if err := installation.CheckPreparationEntry(tx.homeParent, info, os.ModeDir, 0700, tx.device); err != nil {
		return err
	}
	if err := lockInstallationDirectory(tx.homeParent); err != nil {
		return err
	}
	if err := installation.SamePreparationEntry(homeParentPath, info); err != nil {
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
		return nil, fmt.Errorf("%q is not a physical directory: %w", path, installation.ErrLayout)
	}
	return os.OpenFile(path, installation.PreparationDirFlags, 0)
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
	if err := installation.SamePreparationEntry(path, info); err != nil {
		return err
	}
	return installation.CheckPreparationEntry(f, info, os.ModeDir, 0700, device)
}

// validate checks both layout and evidence for normal installation.
func (tx *lockedInstallation) validate(ctx context.Context, policy preparedVersionPolicy) (installationRecord, InstallationStatus, error) {
	return tx.validateForActivation(ctx, policy, false)
}

func (tx *lockedInstallation) validateForActivation(ctx context.Context, policy preparedVersionPolicy, recovering bool) (_ installationRecord, _ InstallationStatus, err error) {
	record, status, versions, err := tx.validateLayout(policy)
	if err != nil || status == Absent {
		return record, status, err
	}
	defer func() { err = errors.Join(err, versions.Close()) }()
	// Only Recover may reconcile rollback intent. Install must reject the
	// layout before attempting to authenticate any of its versions.
	if record.Rollback && !recovering {
		return record, 0, installation.ErrLayout
	}
	if err := tx.reauthorizeVersions(ctx, versions, policy, record); err != nil {
		return record, 0, err
	}
	return record, status, nil
}

// validateLayout applies the physical and inspection checks without granting
// mutation authority. The caller owns the returned descriptor when non-nil
// and must use it only within the locked transaction.
func (tx *lockedInstallation) validateLayout(policy preparedVersionPolicy) (_ installationRecord, _ InstallationStatus, _ *os.File, err error) {
	var record installationRecord
	cfg := tx.cfg
	if policy.product != cfg.Product || policy.executable != cfg.Executable || policy.assetName == nil {
		return record, 0, nil, ErrInvalidConfig
	}
	if tx.home == nil {
		if err := requireInstallationVacancy(tx.launcherParent, filepath.Base(cfg.Launcher)); err != nil {
			return record, 0, nil, fmt.Errorf("skeleupdate: launcher without Home: %w", errors.Join(installation.ErrLayout, err))
		}
		return record, Absent, nil, nil
	}
	if err := checkInstallationDirectory(cfg.Home, tx.home, tx.device); err != nil {
		return record, 0, nil, err
	}
	if err := installation.ValidatePreparationEntry(filepath.Join(cfg.Home, "state"), os.ModeDir, 0700, tx.device); err != nil {
		return record, 0, nil, err
	}
	if err := installation.ValidatePreparationEntry(filepath.Join(cfg.Home, "state", installationRecordName), 0, 0400, tx.device); err != nil {
		return record, 0, nil, err
	}
	// Preserve physical directory errors before inspection can classify the
	// layout as inconsistent. Authenticate relative to this same descriptor.
	versions, err := openWritableInstallationDirectory(filepath.Join(cfg.Home, "versions"), tx.device)
	if err != nil {
		return record, 0, nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, versions.Close())
		}
	}()
	status, record, err := classifyInstallation(cfg)
	if err != nil {
		return record, 0, nil, err
	}
	if status != Managed && status != RecoveryRequired {
		return record, 0, nil, installation.ErrLayout
	}
	if !record.usesBoundFormat() || record.Active != "" && record.Pending != "" &&
		semver.Compare(release.FullVersion(record.Pending), release.FullVersion(record.Active)) <= 0 {
		return record, 0, nil, installation.ErrLayout
	}
	return record, status, versions, nil
}

// The only optional evidence is for an update whose pending version is absent.
func (tx *lockedInstallation) reauthorizeVersions(ctx context.Context, versions *os.File, policy preparedVersionPolicy, record installationRecord) error {
	for _, tag := range []string{record.Active, record.Previous, record.Pending} {
		if tag == "" {
			continue
		}
		tagPolicy := policy.forInstallationTag(tag)
		if tag == record.Pending && record.Active != "" {
			vacancy := requireInstallationVacancy(versions, tag)
			if vacancy == nil {
				if _, err := tagPolicy.archiveLimit(); err != nil {
					return err
				}
				continue // Inspect already required current to select Active.
			}
			if !errors.Is(vacancy, os.ErrExist) {
				return vacancy
			}
		}
		if err := reauthorizePreparedVersion(ctx, versions, tagPolicy); err != nil {
			return fmt.Errorf("skeleupdate: reauthorize version %q: %w", tag, err)
		}
	}
	return ctx.Err()
}

func (p preparedVersionPolicy) forInstallationTag(tag string) preparedVersionPolicy {
	p.release.Tag = tag
	p.release.AssetName = p.assetName(tag, "darwin_arm64")
	return p
}
