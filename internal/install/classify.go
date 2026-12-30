//go:build darwin || linux

package install

import (
	"os"
	"path/filepath"
)

// LayoutStatus describes the administrative layout, not its authenticity.
type LayoutStatus uint8

const (
	Absent LayoutStatus = iota + 1
	Managed
	RecoveryRequired
	Inconsistent
)

// Classify returns the record only for a coherent managed layout or transition,
// from the same read as the layout checks. Layout paths must already be clean
// and absolute. This does not lock or authorize the installation.
func Classify(cfg Layout) (LayoutStatus, Record, error) {
	var empty Record
	home, err := inspectLocation(cfg.Home, nil)
	if err != nil {
		return 0, empty, err
	}
	if home != nil && !home.IsDir() {
		return Inconsistent, empty, nil
	}
	launcher, err := inspectLocation(cfg.Launcher, home)
	if err != nil {
		return 0, empty, err
	}
	if home == nil && launcher == nil {
		return Absent, empty, nil
	}
	if home == nil {
		return Inconsistent, empty, nil
	}
	if launcher != nil {
		if launcher.Mode()&os.ModeSymlink == 0 {
			return Inconsistent, empty, nil
		}
		launcherTarget, err := os.Readlink(cfg.Launcher)
		if err != nil {
			return 0, empty, err
		}
		if launcherTarget != filepath.Join(cfg.Home, "current", cfg.Executable) {
			return Inconsistent, empty, nil
		}
	}

	state, err := readRecord(cfg)
	// A missing launcher is inconsistent unless the record establishes an
	// initial publication. An unreadable record cannot establish one.
	if launcher == nil && (err != nil || state.Active() != "") {
		return Inconsistent, empty, nil
	}
	if err != nil {
		return 0, empty, err
	}
	current := filepath.Join(cfg.Home, "current")
	if _, err := Entry(current, os.ModeSymlink); err != nil {
		return 0, empty, err
	}
	target, err := os.Readlink(current)
	if err != nil {
		return 0, empty, err
	}
	activeCurrent := state.Active() != "" && target == filepath.Join("versions", state.Active())
	pendingCurrent := state.Pending() != "" && target == filepath.Join("versions", state.Pending())
	rollbackCurrent := state.RollbackPending() && target == filepath.Join("versions", state.Previous())
	if !activeCurrent && !pendingCurrent && !rollbackCurrent {
		return Inconsistent, empty, nil
	}
	versions := filepath.Join(cfg.Home, "versions")
	if _, err := Entry(versions, os.ModeDir); err != nil {
		return 0, empty, err
	}
	for _, tag := range []string{state.Active(), state.Previous()} {
		if tag != "" {
			if err := inspectVersion(versions, tag, cfg.Executable, false); err != nil {
				return 0, empty, err
			}
		}
	}
	if state.Pending() != "" {
		// A schema 2 update records intent before publishing the version. An
		// occupied but invalid version is not equivalent to an absent version.
		if err := inspectVersion(versions, state.Pending(), cfg.Executable, state.UsesBoundFormat() && activeCurrent); err != nil {
			return 0, empty, err
		}
	}
	if state.Pending() != "" || state.RollbackPending() {
		return RecoveryRequired, state, nil
	}
	return Managed, state, nil
}
