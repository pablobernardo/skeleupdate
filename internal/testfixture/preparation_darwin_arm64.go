package testfixture

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// SyntheticPreparedExecutable returns header bytes only, not a runnable binary.
func SyntheticPreparedExecutable() []byte {
	// Thin LE 64-bit ARM64 MH_EXECUTE with LC_BUILD_VERSION for macOS and
	// LC_UUID. There are no segments or instructions; this cannot run.
	var data []byte
	for _, word := range []uint32{
		0xfeedfacf, 0x0100000c, 0, 2, 2, 48, 0, 0,
		0x32, 24, 1, 0, 0, 0,
		0x1b, 24, 1, 2, 3, 4,
	} {
		data = binary.LittleEndian.AppendUint32(data, word)
	}
	return data
}

// EditMachOWord edits one little-endian Mach-O word in place.
func EditMachOWord(offset int, word uint32) func([]byte) []byte {
	return func(p []byte) []byte {
		binary.LittleEndian.PutUint32(p[offset:], word)
		return p
	}
}

// SnapshotTree records entry modes, regular file contents and symlink targets.
func SnapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	state := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var data string
		switch {
		case info.Mode().IsRegular():
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			data = string(body)
		case info.Mode()&os.ModeSymlink != 0:
			data, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		state[path] = info.Mode().String() + ":" + data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// AssertPreparationMode checks an entry's exact mode without following symlinks.
func AssertPreparationMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != want {
		t.Fatalf("%q: info %v, err %v; want mode %v", path, info, err, want)
	}
}

// AssertInstallationLocked probes for exclusive exclusion using a second descriptor.
func AssertInstallationLocked(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("%q not exclusively locked: %v", path, err)
	}
}
