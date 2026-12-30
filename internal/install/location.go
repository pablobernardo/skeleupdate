//go:build darwin || linux

package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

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
			return nil, ErrLayout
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
			return "", false, ErrLayout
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

func inspectVersion(versions, tag, executable string, allowAbsent bool) error {
	dir := filepath.Join(versions, tag)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if allowAbsent {
			return nil
		}
		return ErrLayout
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return ErrLayout
	}
	info, err = Entry(filepath.Join(dir, executable), 0)
	if err == nil && info.Mode().Perm()&0111 == 0 {
		return ErrLayout
	}
	return err
}
