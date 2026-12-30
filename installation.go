//go:build darwin || linux

package skeleupdate

import (
	"os"
	"path/filepath"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

func init() { inspectInstallation = inspectLocalInstallation }

func inspectLocalInstallation(cfg InspectConfig) (InstallationInfo, bool, error) {
	status, record, err := classifyInstallation(cfg)
	if err == installation.ErrLayout {
		return InstallationInfo{Status: Inconsistent}, false, nil
	}
	if err != nil {
		return InstallationInfo{}, false, err
	}
	info := InstallationInfo{Status: status, ActiveTag: record.Active(), PreviousTag: record.Previous()}
	return info, status == Managed && record.UsesBoundFormat(), nil
}

// classifyInstallation returns the record only for a coherent managed layout
// or transition, so callers work from the same read as the layout checks.
func classifyInstallation(cfg InspectConfig) (InstallationStatus, installation.Record, error) {
	var empty installation.Record
	home, err := installation.InspectLocation(cfg.Home, nil)
	if err != nil {
		return 0, empty, err
	}
	if home != nil && !home.IsDir() {
		return Inconsistent, empty, nil
	}
	launcher, err := installation.InspectLocation(cfg.Launcher, home)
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

	state, err := installation.ReadRecord(installation.Layout(cfg))
	// A missing launcher is inconsistent unless the record establishes an
	// initial publication. An unreadable record cannot establish one.
	if launcher == nil && (err != nil || state.Active() != "") {
		return Inconsistent, empty, nil
	}
	if err != nil {
		return 0, empty, err
	}
	current := filepath.Join(cfg.Home, "current")
	if _, err := installation.Entry(current, os.ModeSymlink); err != nil {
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
	if _, err := installation.Entry(versions, os.ModeDir); err != nil {
		return 0, empty, err
	}
	for _, tag := range []string{state.Active(), state.Previous()} {
		if tag != "" {
			if err := installation.InspectVersion(versions, tag, cfg.Executable, false); err != nil {
				return 0, empty, err
			}
		}
	}
	if state.Pending() != "" {
		// A schema 2 update records intent before publishing the version. An
		// occupied but invalid version is not equivalent to an absent version.
		if err := installation.InspectVersion(versions, state.Pending(), cfg.Executable, state.UsesBoundFormat() && activeCurrent); err != nil {
			return 0, empty, err
		}
	}
	if state.Pending() != "" || state.RollbackPending() {
		return RecoveryRequired, state, nil
	}
	return Managed, state, nil
}
