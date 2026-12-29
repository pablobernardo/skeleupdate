//go:build darwin || linux

package skeleupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var errInstallationLayout = errors.New("skeleupdate: inconsistent installation layout")

func init() { inspectInstallation = inspectLocalInstallation }

func inspectLocalInstallation(cfg InspectConfig) (InstallationInfo, bool, error) {
	status, record, err := classifyInstallation(cfg)
	if err == errInstallationLayout {
		return InstallationInfo{Status: Inconsistent}, false, nil
	}
	if err != nil {
		return InstallationInfo{}, false, err
	}
	info := InstallationInfo{Status: status, ActiveTag: record.Active, PreviousTag: record.Previous}
	return info, status == Managed && record.usesBoundFormat(), nil
}

// classifyInstallation returns the record only for a coherent managed layout
// or transition, so callers work from the same read as the layout checks.
func classifyInstallation(cfg InspectConfig) (InstallationStatus, installationRecord, error) {
	var empty installationRecord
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

	state, err := readInspectionRecord(cfg)
	// A missing launcher is inconsistent unless the record establishes an
	// initial publication. An unreadable record cannot establish one.
	if launcher == nil && (err != nil || state.Active != "") {
		return Inconsistent, empty, nil
	}
	if err != nil {
		return 0, empty, err
	}
	current := filepath.Join(cfg.Home, "current")
	if _, err := installationEntry(current, os.ModeSymlink); err != nil {
		return 0, empty, err
	}
	target, err := os.Readlink(current)
	if err != nil {
		return 0, empty, err
	}
	activeCurrent := state.Active != "" && target == filepath.Join("versions", state.Active)
	pendingCurrent := state.Pending != "" && target == filepath.Join("versions", state.Pending)
	rollbackCurrent := state.Rollback && target == filepath.Join("versions", state.Previous)
	if !activeCurrent && !pendingCurrent && !rollbackCurrent {
		return Inconsistent, empty, nil
	}
	versions := filepath.Join(cfg.Home, "versions")
	if _, err := installationEntry(versions, os.ModeDir); err != nil {
		return 0, empty, err
	}
	for _, tag := range []string{state.Active, state.Previous} {
		if tag != "" {
			if err := inspectVersion(versions, tag, cfg.Executable, false); err != nil {
				return 0, empty, err
			}
		}
	}
	if state.Pending != "" {
		// A schema 2 update records intent before publishing the version. An
		// occupied but invalid version is not equivalent to an absent version.
		if err := inspectVersion(versions, state.Pending, cfg.Executable, state.usesBoundFormat() && activeCurrent); err != nil {
			return 0, empty, err
		}
	}
	if state.Pending != "" || state.Rollback {
		return RecoveryRequired, state, nil
	}
	return Managed, state, nil
}

// Check parents before looking up a supplied location. A genuinely missing
// ancestor proves absence; a dangling or inaccessible parent link does not.
// Once inside home, do not follow a parent link, even when home was reached
// using a different spelling of its path.
func inspectLocation(path string, home os.FileInfo) (os.FileInfo, error) {
	parts := strings.Split(path[1:], "/") // already a clean absolute Unix path
	parent, physical := "/", "/"
	insideHome := home != nil && home.Name() == "/"
	for _, part := range parts[:len(parts)-1] {
		parent = filepath.Join(parent, part)
		info, err := os.Lstat(parent)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if insideHome && !info.IsDir() {
			return nil, errInstallationLayout
		}
		linked := info.Mode()&os.ModeSymlink != 0
		if linked {
			info, err = os.Stat(parent)
			if err != nil {
				return nil, err
			}
		}
		if !info.IsDir() {
			return nil, &os.PathError{Op: "inspect parent", Path: parent, Err: syscall.ENOTDIR}
		}
		if home == nil {
			continue
		}
		if linked {
			// Stat above preserves kernel errors before we examine how the link resolves.
			physical, insideHome, err = inspectLinkedParent(physical, part, home)
			if err != nil {
				return nil, err
			}
		} else {
			physical = filepath.Join(physical, part)
			insideHome = insideHome || os.SameFile(info, home)
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

// Walk a trusted link from a physical parent outside Home. Its target may
// visit Home before reaching the final directory. Keep dot-dot components
// until their preceding components have been resolved.
func inspectLinkedParent(parent, link string, home os.FileInfo) (string, bool, error) {
	const maxLinks = 40 // Bound the walk even if a link changes after Stat.
	parts := []string{link}
	homeRoot := ""
	links := 0
	var root *os.Root
	for len(parts) > 0 {
		part := parts[0]
		parts = parts[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if parent == homeRoot {
				homeRoot = ""
			}
			parent = filepath.Dir(parent)
			continue
		}

		path := filepath.Join(parent, part)
		name, readlink := path, os.Readlink
		info, err := os.Lstat(path)
		if errors.Is(err, syscall.ENAMETOOLONG) {
			// The kernel can resolve short aliases whose expanded path does not
			// fit in one syscall. Root looks up the physical path component-wise.
			if root == nil {
				root, err = os.OpenRoot("/")
				if err != nil {
					return "", false, err
				}
				defer root.Close()
			}
			name, readlink = strings.TrimPrefix(path, "/"), root.Readlink
			info, err = root.Lstat(name)
		}
		if err != nil {
			return "", false, err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			if !info.IsDir() {
				return "", false, &os.PathError{Op: "inspect parent", Path: path, Err: syscall.ENOTDIR}
			}
			parent = path
			if homeRoot == "" && os.SameFile(info, home) {
				homeRoot = parent
			}
			continue
		}
		if homeRoot != "" {
			return "", false, errInstallationLayout
		}
		if links == maxLinks {
			return "", false, &os.PathError{Op: "inspect parent", Path: path, Err: syscall.ELOOP}
		}
		links++
		target, err := readlink(name)
		if err != nil {
			return "", false, err
		}
		if filepath.IsAbs(target) {
			parent = "/"
		}
		parts = append(strings.Split(target, "/"), parts...)
	}
	return parent, homeRoot != "", nil
}

func installationEntry(path string, kind os.FileMode) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && info.Mode().Type() != kind {
		return nil, errInstallationLayout
	}
	return info, err
}

func inspectVersion(versions, tag, executable string, allowAbsent bool) error {
	dir := filepath.Join(versions, tag)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if allowAbsent {
			return nil
		}
		return errInstallationLayout
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errInstallationLayout
	}
	info, err = installationEntry(filepath.Join(dir, executable), 0)
	if err == nil && info.Mode().Perm()&0111 == 0 {
		return errInstallationLayout
	}
	return err
}
