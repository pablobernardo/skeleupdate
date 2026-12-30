package skeleupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"golang.org/x/sys/unix"
)

const installationRecordName = "installation.json"

// The caller holds exclusion and has validated the state directory and any
// record being replaced. Once renamed, a record is never rolled back here, even
// if the parent sync fails; the next operation must inspect the visible state.
func persistInstallationRecord(cfg InspectConfig, dir *os.File, record installationRecord) (err error) {
	if record.Schema != 2 || !record.validFor(cfg) {
		return installation.ErrLayout
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(data) > installationRecordLimit {
		return fmt.Errorf("skeleupdate: installation record exceeds %d bytes: %w", installationRecordLimit, ErrInvalidConfig)
	}
	tmp, err := os.CreateTemp(dir.Name(), ".installation-")
	if err != nil {
		return err
	}
	created, err := tmp.Stat()
	if err != nil {
		return errors.Join(err, tmp.Close()) // No proven identity to remove.
	}
	closed, renamed := false, false
	defer func() {
		if !renamed {
			cleanupErr := installation.SamePreparationEntry(tmp.Name(), created)
			if cleanupErr == nil {
				cleanupErr = os.Remove(tmp.Name())
			}
			err = errors.Join(err, cleanupErr)
		}
		if !closed {
			err = errors.Join(err, tmp.Close())
		}
	}()
	if created.Mode().Perm() != 0600 {
		return os.ErrPermission
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	err = tmp.Close()
	closed = true
	if err != nil {
		return err
	}
	fd := int(dir.Fd())
	if err := unix.Renameat(fd, filepath.Base(tmp.Name()), fd, installationRecordName); err != nil {
		return fmt.Errorf("skeleupdate: replace installation record: %w", err)
	}
	renamed = true
	return dir.Sync()
}

// The evidence preparation path already verified exact entries, modes and
// bytes. Flush only those known entries and their directories before rename.
func syncInstallationVersion(parent *os.File, policy preparedVersionPolicy, device int32) (err error) {
	version, _, err := installation.OpenPreparedEntry(parent, policy.release.Tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	syncFile := func(dir *os.File, name string, mode os.FileMode) error {
		f, _, err := installation.OpenPreparedEntry(dir, name, 0, mode, device)
		if err != nil {
			return err
		}
		return errors.Join(f.Sync(), f.Close())
	}
	if err := syncFile(version, policy.executable, 0700); err != nil {
		return err
	}
	for _, name := range policy.notices {
		if err := syncFile(version, name, 0600); err != nil {
			return err
		}
	}
	evidence, _, err := installation.OpenPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, evidence.Close()) }()
	for _, name := range []string{preparedManifest, preparedSignature, preparedArchive} {
		if err := syncFile(evidence, name, 0600); err != nil {
			return err
		}
	}
	if err := evidence.Sync(); err != nil {
		return err
	}
	return version.Sync()
}
