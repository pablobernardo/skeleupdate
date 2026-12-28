//go:build unix

package skeleupdate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func TestCheckTempDirPath(t *testing.T) {
	uid := uint32(os.Geteuid())
	foreign := uint32(1)
	if uid == foreign {
		foreign++
	}
	paths := []string{"/", "/shared", "/shared/downloads"}
	for _, tc := range []struct {
		name   string
		edit   int
		mode   os.FileMode
		owner  uint32
		reject bool
	}{
		{name: "trusted sticky parent and private leaf"},
		{name: "foreign root", edit: 0, mode: os.ModeDir | 0755, owner: foreign, reject: true},
		{name: "foreign sticky parent", edit: 1, mode: os.ModeDir | os.ModeSticky | 0777, owner: foreign, reject: true},
		{name: "foreign private parent", edit: 1, mode: os.ModeDir | 0700, owner: foreign, reject: true},
		{name: "foreign private leaf", edit: 2, mode: os.ModeDir | 0700, owner: foreign, reject: true},
		{name: "symlink after resolution", edit: 1, mode: os.ModeSymlink | 0777, owner: uid, reject: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metadata := []tempDirInfo{
				{mode: os.ModeDir | 0755, owner: 0},
				{mode: os.ModeDir | os.ModeSticky | 0777, owner: 0},
				{mode: os.ModeDir | 0700, owner: uid},
			}
			if tc.reject {
				metadata[tc.edit] = tempDirInfo{mode: tc.mode, owner: tc.owner}
			}
			var visited []string
			err := checkTempDirPath(paths[len(paths)-1], func(path string) (os.FileInfo, error) {
				visited = append(visited, path)
				index := slices.Index(paths, path)
				if index < 0 {
					t.Fatalf("unexpected lookup of %q", path)
				}
				return metadata[index], nil
			})
			wantVisits := paths
			if tc.reject {
				want := fmt.Sprintf("unsafe temporary directory %q: %v", paths[tc.edit], os.ErrPermission)
				if !errors.Is(err, os.ErrPermission) || err.Error() != want {
					t.Errorf("checkTempDirPath error = %v; want %q wrapping permission error", err, want)
				}
				wantVisits = paths[:tc.edit+1]
			} else if err != nil {
				t.Errorf("checkTempDirPath error = %v; want nil", err)
			}
			if !slices.Equal(visited, wantVisits) {
				t.Errorf("lookups = %q; want %q", visited, wantVisits)
			}
		})
	}
}

type tempDirInfo struct {
	os.FileInfo
	mode  os.FileMode
	owner uint32
}

func (i tempDirInfo) Mode() os.FileMode { return i.mode }
func (i tempDirInfo) Sys() any          { return &syscall.Stat_t{Uid: i.owner} }

func TestProtectedTempDirResolvesSymlink(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "artifacts")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(parent, "alias")
	if err := os.Symlink("artifacts", alias); err != nil {
		t.Fatal(err)
	}
	if got, err := protectedTempDir(alias); got != dir || err != nil {
		t.Fatalf("protectedTempDir(%q) = %q, %v; want %q, nil", alias, got, err, dir)
	}
}
