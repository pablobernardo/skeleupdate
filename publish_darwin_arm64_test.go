//go:build cgo

package skeleupdate

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"aead.dev/minisign"
	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

// Independent on-disk fixture names; changes to the engine must not change them.
const (
	installationRecordName = "installation.json"
	preparedEvidenceDir    = ".skeleupdate-evidence"
	preparedManifest       = "SHA256SUMS"
	preparedSignature      = "SHA256SUMS.minisig"
	preparedArchive        = "archive.tar.gz"
)

func publicationFixture(t *testing.T) (InspectConfig, func(string) (installation.PreparedPolicy, http.RoundTripper)) {
	t.Helper()
	root := t.TempDir()
	cfg := InspectConfig{Product: "demo", Executable: "demo", Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo")}
	publicKey, release := testfixture.SignedInstallReleases(t, cfg.Executable)
	return cfg, func(tag string) (installation.PreparedPolicy, http.RoundTripper) {
		policy := installation.PreparedPolicy{
			Product: cfg.Product, Executable: cfg.Executable, AssetName: testfixture.InstallAssetName, Notices: []string{"LICENSE"},
			Owner: "example", Repository: "tools", ReleaseProduct: cfg.Product, PublicKey: publicKey,
		}.ForInstallationTag(tag)
		return policy, release(tag, policy.ArtifactName)
	}
}

const fixtureActive, fixturePrevious = "v2.0.0", "v1.0.0"

func boundRecordBytes(cfg InspectConfig, active, previous, pending string) string {
	return testfixture.BoundRecordBytes(cfg.Product, cfg.Home, cfg.Launcher, cfg.Executable, active, previous, pending)
}

// Create a confirmed layout directly, not by exercising the T3 activation path.
func confirmedPublicationFixture(t *testing.T, cfg InspectConfig, release func(string) (installation.PreparedPolicy, http.RoundTripper)) {
	t.Helper()
	versions := filepath.Join(cfg.Home, "versions")
	mustWorkspace(t, os.MkdirAll(versions, 0700))
	mustWorkspace(t, os.Mkdir(filepath.Join(cfg.Home, "state"), 0700))
	for _, tag := range []string{fixturePrevious, fixtureActive} {
		p, transport := release(tag)
		root := t.TempDir()
		stage := InspectConfig{Product: cfg.Product, Executable: cfg.Executable, Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, cfg.Executable)}
		mustWorkspace(t, withInstallationPublication(t.Context(), stage, p, nil, transport, nil))
		mustWorkspace(t, os.Rename(filepath.Join(stage.Home, "versions", tag), filepath.Join(versions, tag)))
	}
	data := boundRecordBytes(cfg, fixtureActive, fixturePrevious, "")
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "state", "installation.json"), []byte(data), 0600))
	mustWorkspace(t, os.Symlink("versions/"+fixtureActive, filepath.Join(cfg.Home, "current")))
	mustWorkspace(t, os.Symlink(filepath.Join(cfg.Home, "current", cfg.Executable), cfg.Launcher))
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "keep"), []byte("user data"), 0644))
	mustWorkspace(t, os.Mkdir(filepath.Join(versions, "unregistered"), 0755))
}

func TestInstallationPublication(t *testing.T) {
	for _, update := range []bool{false, true} {
		name := "initial"
		if update {
			name = "update"
		}
		t.Run(name, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			root := filepath.Dir(cfg.Home)
			mustWorkspace(t, os.WriteFile(filepath.Join(root, "keep"), []byte("shared data"), 0644))
			active, previous := "", ""
			if update {
				confirmedPublicationFixture(t, cfg, release)
				active, previous = fixtureActive, fixturePrevious
			}
			before := testfixture.SnapshotTree(t, root)
			const pending = "v3.0.0"
			policy, transport := release(pending)
			requests := 0
			wrapped := testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
				requests++
				assertPublicationLocked(t, root)
				if update {
					assertPublicationLocked(t, cfg.Home)
				} else if _, err := os.Lstat(cfg.Home); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("Home visible during preparation: %v", err)
				}
				return transport.RoundTrip(req)
			})
			continued := false
			err := withInstallationPublication(t.Context(), cfg, policy, nil, wrapped, func(tx installation.Transaction) error {
				continued = true
				assertPublicationLocked(t, root)
				assertPublicationLocked(t, cfg.Home)
				assertPendingPublication(t, cfg, active, previous, pending)
				_, want, err := installation.Classify(installation.Layout(cfg))
				mustWorkspace(t, err)
				got, status, err := tx.Validate(t.Context(), policy, false)
				if err != nil || status != installation.RecoveryRequired || got != want {
					t.Fatalf("under-lock validation = %+v, %v, %v; want pending record", got, status, err)
				}
				return nil
			})
			mustWorkspace(t, err)
			if !continued || requests != 4 {
				t.Fatalf("continued = %t, requests = %d; want true, 4", continued, requests)
			}
			assertPendingPublication(t, cfg, active, previous, pending)
			version := filepath.Join(cfg.Home, "versions", pending)
			testfixture.AssertPreparedNames(t, version, preparedEvidenceDir, "LICENSE", "demo")
			testfixture.AssertPreparedNames(t, filepath.Join(version, preparedEvidenceDir), preparedManifest, preparedSignature, preparedArchive)
			got, err := os.ReadFile(filepath.Join(version, "demo"))
			mustWorkspace(t, err)
			if !bytes.Equal(got, append(testfixture.SyntheticPreparedExecutable(), pending...)) {
				t.Fatal("published executable differs from the signed payload")
			}
			if update {
				after := testfixture.SnapshotTree(t, root)
				for path, value := range before {
					if path != filepath.Join(cfg.Home, "state", "installation.json") && after[path] != value {
						t.Errorf("existing entry changed: %q", path)
					}
				}
				testfixture.AssertPreparedNames(t, root, "demo", "home", "keep")
				testfixture.AssertPreparedNames(t, cfg.Home, "current", "keep", "state", "versions")
				testfixture.AssertPreparedNames(t, filepath.Join(cfg.Home, "versions"), "unregistered", "v1.0.0", "v2.0.0", "v3.0.0")
			} else {
				testfixture.AssertPreparedNames(t, root, "home", "keep")
				testfixture.AssertPreparedNames(t, cfg.Home, "current", "state", "versions")
				testfixture.AssertPreparedNames(t, filepath.Join(cfg.Home, "versions"), "v3.0.0")
			}
			testfixture.AssertPreparedNames(t, filepath.Join(cfg.Home, "state"), "installation.json")
		})
	}
}

func assertPendingPublication(t *testing.T, cfg InspectConfig, active, previous, pending string) {
	t.Helper()
	status, err := Inspect(cfg)
	if err != nil || status != RecoveryRequired {
		t.Fatalf("Inspect = %v, %v; want RecoveryRequired", status, err)
	}
	assertStoredRecordBytes(t, cfg, boundRecordBytes(cfg, active, previous, pending))
	tag := active
	if tag == "" {
		tag = pending
		if _, err := os.Lstat(cfg.Launcher); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("initial launcher must remain absent: %v", err)
		}
	}
	got, err := os.Readlink(filepath.Join(cfg.Home, "current"))
	if err != nil || got != "versions/"+tag {
		t.Fatalf("current = %q, %v; want versions/%s", got, err, tag)
	}
}

func assertStoredRecordBytes(t *testing.T, cfg InspectConfig, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(cfg.Home, "state", installationRecordName))
	mustWorkspace(t, err)
	if string(data) != want {
		t.Fatalf("record = %s; want %s", data, want)
	}
}

func mustWorkspace(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertPublicationLocked(t *testing.T, path string) {
	t.Helper()
	testfixture.AssertInstallationLocked(t, path)
}

func TestInstallationPublicationContinuationFailure(t *testing.T) {
	for _, name := range []string{"initial", "update"} {
		t.Run(name, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			active, previous := "", ""
			if name == "update" {
				confirmedPublicationFixture(t, cfg, release)
				active, previous = fixtureActive, fixturePrevious
			}
			const pending = "v3.0.0"
			policy, transport := release(pending)
			root := filepath.Dir(cfg.Home)
			failure := errors.New("synthetic continuation failure")
			var snapshot map[string]string
			err := withInstallationPublication(t.Context(), cfg, policy, nil, transport, func(installation.Transaction) error {
				assertPublicationLocked(t, root)
				assertPublicationLocked(t, cfg.Home)
				assertPendingPublication(t, cfg, active, previous, pending)
				snapshot = testfixture.SnapshotTree(t, root)
				return failure
			})
			if !errors.Is(err, failure) {
				t.Fatalf("publication = %v; want continuation failure", err)
			}
			mustWorkspace(t, withLockedInstallation(t.Context(), cfg, func(installation.Transaction) error {
				if !reflect.DeepEqual(snapshot, testfixture.SnapshotTree(t, root)) {
					t.Fatal("failed continuation changed the pending installation")
				}
				return nil
			}))
		})
	}
}

func TestInstallationPublicationRefusesWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		update bool
		change func(*testing.T, *InspectConfig, *installation.PreparedPolicy)
		want   error
	}{
		{"foreign Home", false, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.Mkdir(cfg.Home, 0700))
		}, installation.ErrLayout},
		{"foreign launcher", false, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.WriteFile(cfg.Launcher, []byte("foreign"), 0600))
		}, installation.ErrLayout},
		{"unsafe Home parent", false, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.Chmod(filepath.Dir(cfg.Home), 0770))
		}, os.ErrPermission},
		{"unsafe launcher parent", false, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			parent := filepath.Join(filepath.Dir(cfg.Home), "bin")
			mustWorkspace(t, os.Mkdir(parent, 0700))
			mustWorkspace(t, os.Chmod(parent, 0770))
			cfg.Launcher = filepath.Join(parent, "demo")
		}, os.ErrPermission},
		{"symlink launcher parent", false, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			parent := filepath.Join(filepath.Dir(cfg.Home), "bin")
			mustWorkspace(t, os.Symlink(filepath.Dir(cfg.Home), parent))
			cfg.Launcher = filepath.Join(parent, "demo")
		}, installation.ErrLayout},
		{"occupied version", true, func(t *testing.T, cfg *InspectConfig, p *installation.PreparedPolicy) {
			mustWorkspace(t, os.Symlink("missing", filepath.Join(cfg.Home, "versions", p.Tag)))
		}, os.ErrExist},
		{"not strictly newer", true, func(_ *testing.T, _ *InspectConfig, p *installation.PreparedPolicy) {
			p.Tag = "2.0.0+build"
			p.ArtifactName = p.AssetName(p.Tag, "darwin_arm64")
		}, ErrInvalidVersion},
		{"prerelease", false, func(_ *testing.T, _ *InspectConfig, p *installation.PreparedPolicy) {
			p.Tag = "v3.0.0-rc.1"
			p.ArtifactName = p.AssetName(p.Tag, "darwin_arm64")
		}, ErrInvalidConfig},
		{"wrong asset convention", false, func(_ *testing.T, _ *InspectConfig, p *installation.PreparedPolicy) { p.ArtifactName = "wrong.tar.gz" }, ErrInvalidConfig},
		{"legacy record", true, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "state", "installation.json"), []byte(`{"schema":1,"product":"demo","active":"v2.0.0"}`), 0600))
		}, installation.ErrLayout},
		{"tampered active", true, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "versions", "v2.0.0", "LICENSE"), []byte("Synthetic notice for v2.0.0"), 0600))
		}, ErrChecksumMismatch},
		{"missing retained evidence", true, func(t *testing.T, cfg *InspectConfig, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.Remove(filepath.Join(cfg.Home, "versions", "v1.0.0", preparedEvidenceDir, preparedArchive)))
		}, installation.ErrLayout},
		{"foreign retained policy", true, func(t *testing.T, _ *InspectConfig, p *installation.PreparedPolicy) {
			public, _, err := minisign.GenerateEdDSAKey(nil)
			mustWorkspace(t, err)
			p.PublicKey = public.String()
		}, ErrAuthentication},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			root := filepath.Dir(cfg.Home)
			if tc.update {
				confirmedPublicationFixture(t, cfg, release)
			}
			policy, _ := release("v3.0.0")
			tc.change(t, &cfg, &policy)
			before := testfixture.SnapshotTree(t, root)
			err := withInstallationPublication(t.Context(), cfg, policy, nil, testfixture.RoundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("refusal attempted a request")
				return nil, nil
			}), func(installation.Transaction) error { t.Fatal("refusal entered continuation"); return nil })
			if !errors.Is(err, tc.want) {
				t.Errorf("publication = %v; want %v", err, tc.want)
			}
			if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
				t.Fatal("refusal modified the installation or its surroundings")
			}
		})
	}
}
