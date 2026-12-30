//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestEnrollLocalOffline(t *testing.T) {
	const older, tag, newer = "v0.9.0", "1.0.0", "v2.0.0"
	cfg, bodies := installReleaseFixture(t, "", tag, older, newer)
	directory := writeLocalRelease(t, cfg, tag, bodies, 1)
	requests := testfixture.ServeInstallReleases(t, bodies)
	original := testfixture.SnapshotTree(t, directory)

	mustWorkspace(t, EnrollLocal(t.Context(), cfg, tag, directory))
	_, executable := assertPublicInstallation(t, cfg.InspectConfig, tag, "")
	if !reflect.DeepEqual(original, testfixture.SnapshotTree(t, directory)) || requests.Load() != 0 {
		t.Fatal("enrollment changed the source materials or made HTTP requests")
	}

	for _, tc := range []struct {
		name, tag string
		first     int
	}{{"older", older, 4}, {"same", tag, 1}, {"newer", newer, 7}} {
		t.Run(tc.name, func(t *testing.T) {
			source := directory
			if tc.tag != tag {
				source = writeLocalRelease(t, cfg, tc.tag, bodies, tc.first)
			}
			root := filepath.Dir(cfg.Home)
			before := testfixture.SnapshotTree(t, root)
			if err := EnrollLocal(t.Context(), cfg, tc.tag, source); !errors.Is(err, os.ErrExist) {
				t.Errorf("EnrollLocal on a managed installation = %v; want os.ErrExist", err)
			}
			_, active := assertPublicInstallation(t, cfg.InspectConfig, tag, "")
			if !os.SameFile(executable, active) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) || requests.Load() != 0 {
				t.Fatalf("rejected enrollment changed the winner or made HTTP requests: requests = %d", requests.Load())
			}
		})
	}
}

func TestEnrollLocalRejects(t *testing.T) {
	const tag = "v1.0.0"
	for _, tc := range []struct {
		name, material string
		want           error
	}{
		{"missing source component", "", ErrInvalidConfig},
		{"missing signature", preparedSignature, os.ErrNotExist},
		{"tampered manifest", preparedManifest, ErrAuthentication},
		{"tampered archive", "", ErrChecksumMismatch},
		{"oversized archive", "", ErrDownloadTooLarge},
		{"symlink archive", "", installation.ErrLayout},
		{"substituted archive from another signed release", "", ErrChecksumMismatch},
		{"wrong repository identity", "", ErrAuthentication},
		{"wrong product identity", "", ErrAuthentication},
		{"wrong tag identity", "", ErrAuthentication},
		{"cancel before acquisition", "", context.Canceled},
		{"prerelease tag", "", ErrInvalidConfig},
		{"occupied launcher", "", os.ErrExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const otherTag = "v2.0.0"
			cfg, bodies := installReleaseFixture(t, "", tag, otherTag)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			directory := writeLocalRelease(t, cfg, tag, bodies, 1)
			requests := testfixture.ServeInstallReleases(t, bodies)
			name, requestedTag, status := tc.material, tag, Absent
			if name == "" {
				name = cfg.AssetName(tag, "darwin_arm64")
			}
			path := filepath.Join(directory, name)
			switch tc.name {
			case "missing source component":
				directory = filepath.Dir(directory) + "/missing/../" + filepath.Base(directory)
			case "missing signature":
				mustWorkspace(t, os.Rename(path, path+".moved"))
			case "tampered manifest", "tampered archive":
				mustWorkspace(t, os.WriteFile(path, []byte("tampered"), 0644))
			case "oversized archive":
				cfg.MaxBytes = int64(len(bodies["assets/1"]) - 1)
			case "symlink archive":
				mustWorkspace(t, os.Rename(path, path+".moved"))
				mustWorkspace(t, os.Symlink(name+".moved", path))
			case "substituted archive from another signed release":
				mustWorkspace(t, os.Rename(path, path+".original"))
				mustWorkspace(t, os.WriteFile(path, bodies["assets/4"], 0644))
			case "wrong repository identity":
				cfg.Repository = "other"
			case "wrong product identity":
				cfg.Product = "other"
			case "wrong tag identity":
				requestedTag = otherTag
				mustWorkspace(t, os.Rename(path, filepath.Join(directory, cfg.AssetName(otherTag, "darwin_arm64"))))
			case "cancel before acquisition":
				cfg.AssetName = func(tag, platform string) string {
					cancel()
					return testfixture.InstallAssetName(tag, platform)
				}
			case "prerelease tag":
				requestedTag += "-rc.1"
			case "occupied launcher":
				status = Inconsistent
				mustWorkspace(t, os.WriteFile(cfg.Launcher, []byte("unmanaged"), 0700))
			}
			root := filepath.Dir(cfg.Home)
			before := testfixture.SnapshotTree(t, root)
			if err := EnrollLocal(ctx, cfg, requestedTag, directory); !errors.Is(err, tc.want) {
				t.Errorf("EnrollLocal = %v; want %v", err, tc.want)
			}
			if got, err := InspectInstallation(cfg.InspectConfig); err != nil || got != (InstallationInfo{Status: status}) {
				t.Errorf("InspectInstallation = %+v, %v; want %v and empty tags", got, err, status)
			}
			if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) || requests.Load() != 0 {
				t.Fatalf("rejected enrollment changed state or made HTTP requests: requests = %d", requests.Load())
			}
		})
	}
}

func writeLocalRelease(t *testing.T, cfg InstallConfig, tag string, bodies map[string][]byte, first int) string {
	t.Helper()
	directory := filepath.Join(filepath.Dir(cfg.Home), "release-"+tag)
	mustWorkspace(t, os.Mkdir(directory, 0755))
	for i, name := range []string{cfg.AssetName(tag, "darwin_arm64"), preparedManifest, preparedSignature} {
		mustWorkspace(t, os.WriteFile(filepath.Join(directory, name), bodies["assets/"+strconv.Itoa(first+i)], 0644))
	}
	return directory
}
