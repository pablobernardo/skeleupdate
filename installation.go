//go:build darwin || linux

package skeleupdate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const installationRecordLimit = 4096

var errInstallationLayout = errors.New("skeleupdate: inconsistent installation layout")

type installationRecord struct {
	Schema  int    `json:"schema"`
	Product string `json:"product"`
	Active  string `json:"active"`
	Pending string `json:"pending,omitempty"`
}

func init() { inspectInstallation = inspectLocalInstallation }

func inspectLocalInstallation(cfg InspectConfig) (InstallationStatus, error) {
	status, err := classifyInstallation(cfg)
	if err == errInstallationLayout {
		return Inconsistent, nil
	}
	return status, err
}

func classifyInstallation(cfg InspectConfig) (InstallationStatus, error) {
	home, err := inspectLocation(cfg.Home, nil)
	if err != nil {
		return 0, err
	}
	if home != nil && !home.IsDir() {
		return Inconsistent, nil
	}
	launcher, err := inspectLocation(cfg.Launcher, home)
	if err != nil {
		return 0, err
	}
	if home == nil && launcher == nil {
		return Absent, nil
	}
	if home == nil || launcher == nil || launcher.Mode()&os.ModeSymlink == 0 {
		return Inconsistent, nil
	}
	launcherTarget, err := os.Readlink(cfg.Launcher)
	if err != nil {
		return 0, err
	}
	if launcherTarget != filepath.Join(cfg.Home, "current", cfg.Executable) {
		return Inconsistent, nil
	}

	state, err := readInstallationRecord(cfg)
	if err != nil {
		return 0, err
	}
	current := filepath.Join(cfg.Home, "current")
	if _, err := installationEntry(current, os.ModeSymlink); err != nil {
		return 0, err
	}
	target, err := os.Readlink(current)
	if err != nil {
		return 0, err
	}
	if target != filepath.Join("versions", state.Active) &&
		(state.Pending == "" || target != filepath.Join("versions", state.Pending)) {
		return Inconsistent, nil
	}
	versions := filepath.Join(cfg.Home, "versions")
	if _, err := installationEntry(versions, os.ModeDir); err != nil {
		return 0, err
	}
	if err := inspectVersion(versions, state.Active, cfg.Executable); err != nil {
		return 0, err
	}
	if state.Pending == "" {
		return Managed, nil
	}
	if err := inspectVersion(versions, state.Pending, cfg.Executable); err != nil {
		return 0, err
	}
	return RecoveryRequired, nil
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

func inspectVersion(versions, tag, executable string) error {
	dir := filepath.Join(versions, tag)
	if _, err := installationEntry(dir, os.ModeDir); err != nil {
		return err
	}
	info, err := installationEntry(filepath.Join(dir, executable), 0)
	if err == nil && info.Mode().Perm()&0111 == 0 {
		return errInstallationLayout
	}
	return err
}

func readInstallationRecord(cfg InspectConfig) (installationRecord, error) {
	var state installationRecord
	dir := filepath.Join(cfg.Home, "state")
	if _, err := installationEntry(dir, os.ModeDir); err != nil {
		return state, err
	}
	path := filepath.Join(dir, "installation.json")
	info, err := installationEntry(path, 0)
	if err != nil {
		return state, err
	}
	// Do not follow a replacement symlink or wait for a FIFO writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return state, err
	}
	opened, err := f.Stat()
	if err == nil && (!opened.Mode().IsRegular() || !os.SameFile(opened, info)) {
		err = fmt.Errorf("skeleupdate: installation record changed during inspection: %q", path)
	}
	var data []byte
	if err == nil {
		data, err = io.ReadAll(io.LimitReader(f, installationRecordLimit+1))
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return state, err
	}
	if len(data) > installationRecordLimit || json.Unmarshal(data, &state) != nil ||
		state.Schema != 1 || state.Product != cfg.Product || !installationTag(state.Active) ||
		state.Pending != "" && (!installationTag(state.Pending) || strings.EqualFold(state.Active, state.Pending)) {
		return state, errInstallationLayout
	}
	// Reject alternative spellings, unknown or duplicate keys, and null fields.
	canonical, _ := json.Marshal(state) // Only strings and an integer.
	if !bytes.Equal(data, canonical) {
		return state, errInstallationLayout
	}
	return state, nil
}

func installationTag(tag string) bool {
	return len(tag) <= 255 && fullVersion(tag) != ""
}
