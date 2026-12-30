package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const installationRecordName = "installation.json"

// The caller holds exclusion and has validated the state directory and any
// record being replaced. Once renamed, a record is never rolled back here, even
// if the parent sync fails; the next operation must inspect the visible state.
func persistInstallationRecord(cfg Layout, dir *os.File, record Record, invalidConfig *error) (err error) {
	data, err := record.EncodeForStorage(cfg, invalidConfig)
	if err != nil {
		return err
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
			cleanupErr := samePreparationEntry(tmp.Name(), created)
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

func writeInstallationRecord(cfg Layout, home string, device int32, record Record, invalidConfig *error) (err error) {
	dir, err := openWritableDirectory(filepath.Join(home, "state"), device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	return persistInstallationRecord(cfg, dir, record, invalidConfig)
}
