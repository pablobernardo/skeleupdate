package skeleupdate

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"golang.org/x/sys/unix"
)

// activate shares the offline transition between the publication continuation
// and recovery. The caller holds the parent and Home locks throughout. Home's
// descriptor may still be named for the private sibling used in enrollment.
func (tx *lockedInstallation) activate(ctx context.Context, policy preparedVersionPolicy, recovering bool) (err error) {
	record, status, err := tx.validateForActivation(ctx, policy, recovering)
	if err != nil {
		return err
	}
	switch status {
	case Managed:
		return nil
	case RecoveryRequired:
	default:
		return installation.ErrLayout
	}
	if record.Rollback {
		return tx.recoverRollback(record)
	}
	if record.Active == "" {
		if err := tx.activateInitialLauncher(recovering); err != nil {
			return err
		}
		return tx.confirmActivation(record)
	}

	versions, err := openWritableInstallationDirectory(filepath.Join(tx.cfg.Home, "versions"), tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, versions.Close()) }()
	if vacancy := requireInstallationVacancy(versions, record.Pending); vacancy == nil {
		if !recovering {
			return installation.ErrLayout
		}
		// The validator requires current to select Active when Pending is
		// absent. Cancel only the intent, never adopt or delete staging.
		record.Pending = ""
		return writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record)
	} else if !errors.Is(vacancy, os.ErrExist) {
		return vacancy
	}
	// Publication may have stopped after the exclusive version rename but
	// before syncing this directory.
	if err := versions.Sync(); err != nil {
		return err
	}
	if err := tx.switchInstallationCurrent(record); err != nil {
		return err
	}
	return tx.confirmAndRetireActivation(versions, record)
}

func (tx *lockedInstallation) confirmAndRetireActivation(versions *os.File, record installationRecord) error {
	if err := tx.confirmActivation(record); err != nil {
		return err
	}
	if record.Previous != "" {
		if err := retireInstallationEvidence(versions, record.Previous, tx.device); err != nil {
			return fmt.Errorf("skeleupdate: activation confirmed; retire evidence for %q: %w", record.Previous, err)
		}
	}
	return nil
}

func (tx *lockedInstallation) activateInitialLauncher(recovering bool) error {
	// Recovery may have arrived after Home was renamed but before its parent
	// was synced. Make that boundary precede publication of the launcher.
	if err := tx.homeParent.Sync(); err != nil {
		return err
	}
	parent := int(tx.launcherParent.Fd())
	name := filepath.Base(tx.cfg.Launcher)
	target := filepath.Join(tx.cfg.Home, "current", tx.cfg.Executable)
	err := unix.Symlinkat(target, parent, name)
	if recovering && errors.Is(err, os.ErrExist) {
		buf := make([]byte, len(target)+1)
		n, readErr := unix.Readlinkat(parent, name, buf)
		if readErr != nil {
			return fmt.Errorf("skeleupdate: read existing launcher: %w", readErr)
		}
		if string(buf[:n]) != target {
			return installation.ErrLayout
		}
		err = nil
	}
	if err != nil {
		return &os.LinkError{Op: "create installation launcher", Old: target, New: tx.cfg.Launcher, Err: err}
	}
	// Also sync when recovering an exact launcher left by an interrupted call.
	return tx.launcherParent.Sync()
}

// recoverRollback never makes the switch: only a caller with an explicit
// pair may do that. Recovery preserves whichever verified side is visible.
func (tx *lockedInstallation) recoverRollback(record installationRecord) error {
	current, err := os.Readlink(filepath.Join(tx.cfg.Home, "current"))
	if err != nil {
		return err
	}
	switch current {
	case filepath.Join("versions", record.Active):
		record.Rollback = false
		return writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record)
	case filepath.Join("versions", record.Previous):
		return tx.confirmActivation(record)
	default:
		return installation.ErrLayout
	}
}

func (tx *lockedInstallation) switchInstallationCurrent(record installationRecord) error {
	tag := record.Pending
	if record.Rollback {
		tag = record.Previous
	}
	target := filepath.Join("versions", tag)
	current, err := os.Readlink(filepath.Join(tx.cfg.Home, "current"))
	if err != nil {
		return err
	}
	if current == target {
		return nil
	}
	if current != filepath.Join("versions", record.Active) {
		return installation.ErrLayout
	}
	fd := int(tx.home.Fd())
	tmp := ".current-" + rand.Text()
	if err := unix.Symlinkat(target, fd, tmp); err != nil {
		return fmt.Errorf("skeleupdate: stage current link: %w", err)
	}
	if err := unix.Renameat(fd, tmp, fd, "current"); err != nil {
		return errors.Join(fmt.Errorf("skeleupdate: replace current link: %w", err), unix.Unlinkat(fd, tmp, 0))
	}
	return nil
}

func (tx *lockedInstallation) confirmActivation(record installationRecord) error {
	// Sync Home even on resumption, when this call did not replace current.
	if err := tx.home.Sync(); err != nil {
		return err
	}
	if record.Rollback {
		record.Active, record.Previous, record.Rollback = record.Previous, record.Active, false
	} else {
		record.Previous, record.Active, record.Pending = record.Active, record.Pending, ""
	}
	return writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record)
}

// Only the Previous authenticated by this transaction can be retired, and
// only after the new record is synced. Do not rediscover obsolete evidence.
func retireInstallationEvidence(versions *os.File, tag string, device int32) (err error) {
	version, _, err := installation.OpenPreparedEntry(versions, tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	proof, _, err := installation.OpenPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, proof.Close()) }()
	names := []string{preparedManifest, preparedSignature, preparedArchive}
	if err := installation.ExactPreparedEntries(proof, names...); err != nil {
		return err
	}
	// Recheck all types, modes and ownership before unlinking any known file.
	for _, name := range names {
		f, _, err := installation.OpenPreparedEntry(proof, name, 0, 0600, device)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	for _, name := range names {
		if err := unix.Unlinkat(int(proof.Fd()), name, 0); err != nil {
			return fmt.Errorf("skeleupdate: retire evidence file %q: %w", name, err)
		}
	}
	if err := unix.Unlinkat(int(version.Fd()), preparedEvidenceDir, unix.AT_REMOVEDIR); err != nil {
		return fmt.Errorf("skeleupdate: retire evidence directory for %q: %w", tag, err)
	}
	return version.Sync()
}
