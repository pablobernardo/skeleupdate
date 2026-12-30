package download

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func waitForTempArtifact(ctx context.Context, resolveDir func() (string, error), createFile func(string, string) (*os.File, error)) (*os.File, error) {
	ready := make(chan *os.File)  // The receiver owns the file only after handoff.
	failed := make(chan error, 1) // Preserve errors already reported when cancellation wins.
	go func() {
		if ctx.Err() != nil {
			return
		}
		dir, err := resolveDir()
		if err != nil {
			failed <- fmt.Errorf("check temporary directory: %w", err)
			return
		}
		if ctx.Err() != nil {
			return
		}
		file, err := createFile(dir, "skeleupdate-*")
		if err != nil {
			failed <- fmt.Errorf("create temporary artifact: %w", err)
			return
		}
		if ctx.Err() == nil {
			select {
			case ready <- file:
				return
			case <-ctx.Done():
			}
		}
		// The caller no longer waits for cleanup or its errors.
		_ = finishTempArtifact(ctx, file, ctx.Err())
	}()

	var err error
	select {
	case file := <-ready:
		return file, nil
	case err = <-failed:
	case <-ctx.Done():
		select {
		case err = <-failed:
		default:
		}
	}
	if cause := ctx.Err(); cause != nil {
		return nil, errors.Join(err, cause)
	}
	return nil, err
}

func finishTempArtifact(ctx context.Context, file *os.File, err error) error {
	// Compare while the original file is still open, so a replacement
	// cannot reuse its identity. Do not remove a replacement path.
	opened, statErr := file.Stat()
	named, pathErr := os.Lstat(file.Name())
	if closeErr := file.Close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("close temporary artifact: %w", closeErr))
	}
	if cause := ctx.Err(); cause != nil && !errors.Is(err, cause) {
		err = errors.Join(err, cause)
	}
	switch {
	case statErr != nil || pathErr != nil:
		err = errors.Join(err, fmt.Errorf("verify temporary artifact path: %w", errors.Join(statErr, pathErr)))
	case !os.SameFile(opened, named):
		err = errors.Join(err, errors.New("skeleupdate: temporary artifact path was replaced"))
	case err != nil:
		if removeErr := os.Remove(file.Name()); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remove temporary artifact: %w", removeErr))
		}
	}
	return err
}

func protectedTempDir(dir string) (string, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		return filepath.Abs(resolved)
	}
	if !filepath.IsAbs(resolved) {
		absolute, err := filepath.Abs(resolved)
		if err != nil {
			return "", err
		}
		// Making a relative path absolute can introduce symlinks from the working directory.
		resolved, err = filepath.EvalSymlinks(absolute)
		if err != nil {
			return "", err
		}
	}
	if err := checkTempDirPath(resolved, os.Lstat); err != nil {
		return "", err
	}
	return resolved, nil
}

// checkTempDirPath requires a resolved absolute path. Check each parent before
// looking up its child so no lookup descends through an unchecked component.
func checkTempDirPath(dir string, lstat func(string) (os.FileInfo, error)) error {
	paths := []string{dir}
	for path := dir; path != filepath.Dir(path); {
		path = filepath.Dir(path)
		paths = append(paths, path)
	}
	for i := len(paths) - 1; i >= 0; i-- {
		path := paths[i]
		info, err := lstat(path)
		if err != nil {
			return err
		}
		mode := info.Mode()
		if !mode.IsDir() || !trustedTempDirOwner(info) || mode.Perm()&0022 != 0 && mode&os.ModeSticky == 0 {
			return fmt.Errorf("unsafe temporary directory %q: %w", path, os.ErrPermission)
		}
	}
	return nil
}
