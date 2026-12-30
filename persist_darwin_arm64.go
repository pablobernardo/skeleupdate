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
