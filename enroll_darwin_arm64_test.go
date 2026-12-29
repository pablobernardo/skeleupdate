//go:build cgo && !ios

package skeleupdate

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func TestEnrollLocalOffline(t *testing.T) {
	const tag, newer = "1.0.0", "v2.0.0"
	cfg, bodies := installReleaseFixture(t, "", tag, newer)
	directory := writeLocalRelease(t, cfg, tag, bodies, 1)
	second := writeLocalRelease(t, cfg, newer, bodies, 4)
	requests := serveInstallReleases(t, bodies)
	original := snapshotEvidenceFixture(t, directory)

	mustWorkspace(t, EnrollLocal(t.Context(), cfg, tag, directory))
	assertPublicInstallation(t, cfg.InspectConfig, tag, "")
	if !reflect.DeepEqual(original, snapshotEvidenceFixture(t, directory)) {
		t.Fatal("enrollment changed the source materials")
	}

	root := filepath.Dir(cfg.Home)
	before := snapshotEvidenceFixture(t, root)
	if err := EnrollLocal(t.Context(), cfg, newer, second); !errors.Is(err, os.ErrExist) {
		t.Errorf("EnrollLocal on a managed installation = %v; want os.ErrExist", err)
	}
	assertPublicInstallation(t, cfg.InspectConfig, tag, "")
	if !reflect.DeepEqual(before, snapshotEvidenceFixture(t, root)) || requests.Load() != 0 {
		t.Fatalf("rejected enrollment changed state or made HTTP requests: requests = %d", requests.Load())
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
		{"symlink archive", "", errInstallationLayout},
		{"prerelease tag", "", ErrInvalidConfig},
		{"occupied launcher", "", os.ErrExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, bodies := installReleaseFixture(t, "", tag)
			directory := writeLocalRelease(t, cfg, tag, bodies, 1)
			requests := serveInstallReleases(t, bodies)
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
			case "prerelease tag":
				requestedTag += "-rc.1"
			case "occupied launcher":
				status = Inconsistent
				mustWorkspace(t, os.WriteFile(cfg.Launcher, []byte("unmanaged"), 0700))
			}
			root := filepath.Dir(cfg.Home)
			before := snapshotEvidenceFixture(t, root)
			if err := EnrollLocal(t.Context(), cfg, requestedTag, directory); !errors.Is(err, tc.want) {
				t.Errorf("EnrollLocal = %v; want %v", err, tc.want)
			}
			if got, err := InspectInstallation(cfg.InspectConfig); err != nil || got != (InstallationInfo{Status: status}) {
				t.Errorf("InspectInstallation = %+v, %v; want %v and empty tags", got, err, status)
			}
			if !reflect.DeepEqual(before, snapshotEvidenceFixture(t, root)) || requests.Load() != 0 {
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
