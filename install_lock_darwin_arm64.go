package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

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
	tx.homeParent, err = installation.OpenDirectory(homeParentPath)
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
	if err := installation.LockDirectory(tx.homeParent); err != nil {
		return err
	}
	if err := installation.SamePreparationEntry(homeParentPath, info); err != nil {
		return err
	}
	tx.launcherParent, err = installation.OpenWritableDirectory(filepath.Dir(cfg.Launcher), tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.launcherParent.Close()) }()

	tx.home, err = installation.OpenDirectory(cfg.Home)
	if errors.Is(err, os.ErrNotExist) {
		return use(tx)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.home.Close()) }()
	if err := installation.LockDirectory(tx.home); err != nil {
		return err
	}
	if err := installation.CheckDirectory(cfg.Home, tx.home, tx.device); err != nil {
		return err
	}
	return use(tx)
}

// validate checks both layout and evidence for normal installation.
func (tx *lockedInstallation) validate(ctx context.Context, policy installation.PreparedPolicy) (installation.Record, InstallationStatus, error) {
	return tx.validateForActivation(ctx, policy, false)
}

func (tx *lockedInstallation) validateForActivation(ctx context.Context, policy installation.PreparedPolicy, recovering bool) (_ installation.Record, _ InstallationStatus, err error) {
	record, status, versions, err := tx.validateLayout(policy)
	if err != nil || status == Absent {
		return record, status, err
	}
	defer func() { err = errors.Join(err, versions.Close()) }()
	// Only Recover may reconcile rollback intent. Install must reject the
	// layout before attempting to authenticate any of its versions.
	if record.RollbackPending() && !recovering {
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
func (tx *lockedInstallation) validateLayout(policy installation.PreparedPolicy) (_ installation.Record, _ InstallationStatus, _ *os.File, err error) {
	var record installation.Record
	cfg := tx.cfg
	if policy.Product != cfg.Product || policy.Executable != cfg.Executable || policy.AssetName == nil {
		return record, 0, nil, ErrInvalidConfig
	}
	if tx.home == nil {
		if err := installation.RequireVacantEntry(tx.launcherParent, filepath.Base(cfg.Launcher)); err != nil {
			return record, 0, nil, fmt.Errorf("skeleupdate: launcher without Home: %w", errors.Join(installation.ErrLayout, err))
		}
		return record, Absent, nil, nil
	}
	if err := installation.CheckDirectory(cfg.Home, tx.home, tx.device); err != nil {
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
	versions, err := installation.OpenWritableDirectory(filepath.Join(cfg.Home, "versions"), tx.device)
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
	if !record.UsesBoundFormat() || record.Active() != "" && record.Pending() != "" &&
		semver.Compare(release.FullVersion(record.Pending()), release.FullVersion(record.Active())) <= 0 {
		return record, 0, nil, installation.ErrLayout
	}
	return record, status, versions, nil
}

// The only optional evidence is for an update whose pending version is absent.
func (tx *lockedInstallation) reauthorizeVersions(ctx context.Context, versions *os.File, policy installation.PreparedPolicy, record installation.Record) error {
	for _, tag := range []string{record.Active(), record.Previous(), record.Pending()} {
		if tag == "" {
			continue
		}
		tagPolicy := policy.ForInstallationTag(tag)
		if tag == record.Pending() && record.Active() != "" {
			vacancy := installation.RequireVacantEntry(versions, tag)
			if vacancy == nil {
				if _, err := tagPolicy.ArchiveLimit(acquisitionErrors()); err != nil {
					return err
				}
				continue // Inspect already required current to select Active.
			}
			if !errors.Is(vacancy, os.ErrExist) {
				return vacancy
			}
		}
		if err := installation.ReauthorizeVersion(ctx, versions, tagPolicy, acquisitionErrors()); err != nil {
			return fmt.Errorf("skeleupdate: reauthorize version %q: %w", tag, err)
		}
	}
	return ctx.Err()
}
