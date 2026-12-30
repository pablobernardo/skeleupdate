//go:build cgo

package skeleupdate

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"aead.dev/minisign"
	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func publicationFixture(t *testing.T) (InspectConfig, func(string) (installation.PreparedPolicy, http.RoundTripper)) {
	t.Helper()
	root := t.TempDir()
	cfg := InspectConfig{Product: "demo", Executable: "demo", Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo")}
	public, private, err := minisign.GenerateEdDSAKey(nil)
	mustWorkspace(t, err)
	return cfg, func(tag string) (installation.PreparedPolicy, http.RoundTripper) {
		name := func(tag, platform string) string { return "demo_" + tag + "_" + platform + ".tar.gz" }
		policy := installation.PreparedPolicy{
			Product: "demo", Executable: "demo", AssetName: name, Notices: []string{"LICENSE"},
			Owner: "example", Repository: "tools", ReleaseProduct: "demo", PublicKey: public.String(),
		}.ForInstallationTag(tag)
		entries := testfixture.SkeleFooEntries()[:2]
		entries[0].Header.Name, entries[0].Body = "demo", string(testfixture.SyntheticPreparedExecutable())+tag
		entries[1].Header.Name, entries[1].Body = "LICENSE", "synthetic notice for "+tag
		archive := testfixture.PreparedGzip(t, testfixture.PreparedTar(t, entries))
		manifest := fmt.Sprintf("%x  %s", sha256.Sum256(archive), policy.ArtifactName)
		reader := minisign.NewReader(strings.NewReader(manifest))
		_, err := io.Copy(io.Discard, reader)
		mustWorkspace(t, err)
		signature := reader.SignWithComments(private, "skeleupdate-v1 github.com/example/tools demo "+tag, "synthetic fixture")
		metadata := fmt.Appendf(nil, `{"id":1,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"id":1,"state":"uploaded","name":%q,"size":%d},{"id":2,"state":"uploaded","name":"SHA256SUMS","size":%d},{"id":3,"state":"uploaded","name":"SHA256SUMS.minisig","size":%d}]}`, tag, policy.ArtifactName, len(archive), len(manifest), len(signature))
		responses := map[string][]byte{"tags/" + tag: metadata, "assets/1": archive, "assets/2": []byte(manifest), "assets/3": signature}
		transport := testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
			const base = "https://api.github.com/repos/example/tools/releases/"
			endpoint, ok := strings.CutPrefix(req.URL.String(), base)
			body, exists := responses[endpoint]
			if !ok || !exists {
				t.Fatalf("unexpected request: %s", req.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
		})
		return policy, transport
	}
}

// Create a confirmed layout directly, not by exercising the T3 activation path.
func confirmedPublicationFixture(t *testing.T, cfg InspectConfig, release func(string) (installation.PreparedPolicy, http.RoundTripper)) installationRecord {
	t.Helper()
	versions := filepath.Join(cfg.Home, "versions")
	mustWorkspace(t, os.MkdirAll(versions, 0700))
	mustWorkspace(t, os.Mkdir(filepath.Join(cfg.Home, "state"), 0700))
	for _, tag := range []string{"v1.0.0", "v2.0.0"} {
		p, transport := release(tag)
		work := t.TempDir()
		mustWorkspace(t, os.Chmod(work, 0700))
		stage, err := installation.PrepareVersion(t.Context(), work, p, installation.RemoteRelease(transport, acquisitionErrors()), acquisitionErrors())
		mustWorkspace(t, err)
		mustWorkspace(t, os.Rename(stage, filepath.Join(versions, tag)))
	}
	state := installationRecord{Schema: 2, Product: cfg.Product, Executable: cfg.Executable, Home: cfg.Home, Launcher: cfg.Launcher, Active: "v2.0.0", Previous: "v1.0.0"}
	data, err := json.Marshal(state)
	mustWorkspace(t, err)
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "state", "installation.json"), data, 0600))
	mustWorkspace(t, os.Symlink("versions/v2.0.0", filepath.Join(cfg.Home, "current")))
	mustWorkspace(t, os.Symlink(filepath.Join(cfg.Home, "current", cfg.Executable), cfg.Launcher))
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "keep"), []byte("user data"), 0644))
	mustWorkspace(t, os.Mkdir(filepath.Join(versions, "unregistered"), 0755))
	return state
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
			want := installationRecord{Schema: 2, Product: cfg.Product, Executable: cfg.Executable, Home: cfg.Home, Launcher: cfg.Launcher}
			if update {
				want = confirmedPublicationFixture(t, cfg, release)
			}
			before := testfixture.SnapshotTree(t, root)
			want.Pending = "v3.0.0"
			policy, transport := release(want.Pending)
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
			err := withInstallationPublication(t.Context(), cfg, policy, nil, wrapped, func(tx *lockedInstallation) error {
				continued = true
				assertPublicationLocked(t, root)
				assertPublicationLocked(t, cfg.Home)
				assertPendingPublication(t, cfg, want)
				got, status, err := tx.validate(t.Context(), policy)
				if err != nil || status != RecoveryRequired || got != want {
					t.Fatalf("under-lock validation = %+v, %v, %v; want pending record", got, status, err)
				}
				return nil
			})
			mustWorkspace(t, err)
			if !continued || requests != 4 {
				t.Fatalf("continued = %t, requests = %d; want true, 4", continued, requests)
			}
			assertPendingPublication(t, cfg, want)
			version := filepath.Join(cfg.Home, "versions", want.Pending)
			testfixture.AssertPreparedNames(t, version, preparedEvidenceDir, "LICENSE", "demo")
			testfixture.AssertPreparedNames(t, filepath.Join(version, preparedEvidenceDir), preparedManifest, preparedSignature, preparedArchive)
			got, err := os.ReadFile(filepath.Join(version, "demo"))
			mustWorkspace(t, err)
			if !bytes.Equal(got, append(testfixture.SyntheticPreparedExecutable(), want.Pending...)) {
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

func assertPendingPublication(t *testing.T, cfg InspectConfig, want installationRecord) {
	t.Helper()
	status, err := Inspect(cfg)
	if err != nil || status != RecoveryRequired {
		t.Fatalf("Inspect = %v, %v; want RecoveryRequired", status, err)
	}
	data, err := os.ReadFile(filepath.Join(cfg.Home, "state", "installation.json"))
	mustWorkspace(t, err)
	wantData, err := json.Marshal(want)
	mustWorkspace(t, err)
	if !bytes.Equal(data, wantData) {
		t.Fatalf("record = %s; want %s", data, wantData)
	}
	tag := want.Active
	if tag == "" {
		tag = want.Pending
		if _, err := os.Lstat(cfg.Launcher); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("initial launcher must remain absent: %v", err)
		}
	}
	got, err := os.Readlink(filepath.Join(cfg.Home, "current"))
	if err != nil || got != "versions/"+tag {
		t.Fatalf("current = %q, %v; want versions/%s", got, err, tag)
	}
}

func assertPublicationLocked(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	mustWorkspace(t, err)
	defer func() { mustWorkspace(t, f.Close()) }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("%q not exclusively locked: %v", path, err)
	}
}

// Plant the destination during download: enrollment relies on exclusive Home
// publication, while update must detect the collision before recording intent.
func TestInstallationPublicationDownloadCollision(t *testing.T) {
	for _, update := range []bool{false, true} {
		name := "Home"
		if update {
			name = "version"
		}
		t.Run(name, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			target := cfg.Home
			root := filepath.Dir(cfg.Home)
			recordPath := filepath.Join(cfg.Home, "state", installationRecordName)
			var recordInfo os.FileInfo
			if update {
				confirmedPublicationFixture(t, cfg, release)
				target = filepath.Join(cfg.Home, "versions", "v3.0.0")
				var err error
				recordInfo, err = os.Lstat(recordPath)
				mustWorkspace(t, err)
			}
			before := testfixture.SnapshotTree(t, root)
			policy, transport := release("v3.0.0")
			var foreign os.FileInfo
			err := withInstallationPublication(t.Context(), cfg, policy, nil, testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.HasSuffix(req.URL.Path, "/assets/1") {
					mustWorkspace(t, os.Mkdir(target, 0700))
					info, err := os.Lstat(target)
					mustWorkspace(t, err)
					foreign = info
				}
				return transport.RoundTrip(req)
			}), func(*lockedInstallation) error { t.Fatal("failed rename entered continuation"); return nil })
			if update {
				var pathErr *os.PathError
				if !errors.As(err, &pathErr) || pathErr.Op != "require vacant installation entry" ||
					pathErr.Path != target || pathErr.Err != os.ErrExist {
					t.Fatalf("publication = %v; want PathError for occupied version %q", err, target)
				}
			} else {
				var linkErr *os.LinkError
				if !errors.As(err, &linkErr) || linkErr.Op != "publish installation entry exclusively" ||
					filepath.Dir(linkErr.Old) != root || !strings.HasPrefix(filepath.Base(linkErr.Old), ".skeleupdate-") ||
					linkErr.New != target || linkErr.Err != syscall.EEXIST {
					t.Fatalf("publication = %v; want exclusive rename LinkError to %q", err, target)
				}
			}
			got, err := os.Lstat(target)
			mustWorkspace(t, err)
			if foreign == nil || !os.SameFile(foreign, got) {
				t.Fatal("foreign destination was replaced")
			}
			after := testfixture.SnapshotTree(t, root)
			delete(after, target)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("download collision changed existing entries, including the installation record")
			}
			if update {
				info, err := os.Lstat(recordPath)
				mustWorkspace(t, err)
				if !os.SameFile(recordInfo, info) {
					t.Fatal("download collision replaced the confirmed record")
				}
			}
		})
	}
}

func TestInstallationPublicationPostIntentCollision(t *testing.T) {
	cfg, release := publicationFixture(t)
	want := confirmedPublicationFixture(t, cfg, release)
	want.Pending = "v3.0.0"
	policy, transport := release(want.Pending)
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	target := filepath.Join(cfg.Home, "versions", want.Pending)
	var foreign os.FileInfo
	err := withLockedInstallation(t.Context(), cfg, func(tx *lockedInstallation) error {
		return installation.StageVersion(t.Context(), tx.home, tx.device, policy, installation.RemoteRelease(transport, acquisitionErrors()), acquisitionErrors(), func() error {
			if err := writeInstallationRecord(cfg, cfg.Home, tx.device, want); err != nil {
				return err
			}
			mustWorkspace(t, os.Mkdir(target, 0700))
			var err error
			foreign, err = os.Lstat(target)
			return err
		})
	})
	var linkErr *os.LinkError
	if !errors.As(err, &linkErr) || linkErr.Op != "publish installation entry exclusively" ||
		filepath.Dir(filepath.Dir(linkErr.Old)) != cfg.Home || !strings.HasPrefix(filepath.Base(filepath.Dir(linkErr.Old)), ".skeleupdate-") ||
		filepath.Base(linkErr.Old) != want.Pending || linkErr.New != target || linkErr.Err != syscall.EEXIST {
		t.Fatalf("post-intent publication = %v; want exclusive rename LinkError to %q", err, target)
	}
	got, err := os.Lstat(target)
	mustWorkspace(t, err)
	if foreign == nil || !os.SameFile(foreign, got) {
		t.Fatal("foreign destination was replaced")
	}
	testfixture.AssertPreparedNames(t, target)
	state, err := readInspectionRecord(cfg)
	mustWorkspace(t, err)
	if state != want {
		t.Fatalf("record = %+v; want pending intent %+v", state, want)
	}
	after := testfixture.SnapshotTree(t, root)
	delete(after, target)
	delete(after, filepath.Join(cfg.Home, "state", installationRecordName))
	delete(before, filepath.Join(cfg.Home, "state", installationRecordName))
	if !reflect.DeepEqual(before, after) {
		t.Fatal("post-intent collision changed entries other than the pending record")
	}
}

func TestInstallationPublicationContinuationFailure(t *testing.T) {
	for _, name := range []string{"initial", "update"} {
		t.Run(name, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			want := installationRecord{Schema: 2, Product: cfg.Product, Executable: cfg.Executable, Home: cfg.Home, Launcher: cfg.Launcher}
			if name == "update" {
				want = confirmedPublicationFixture(t, cfg, release)
			}
			want.Pending = "v3.0.0"
			policy, transport := release(want.Pending)
			root := filepath.Dir(cfg.Home)
			failure := errors.New("synthetic continuation failure")
			var pending map[string]string
			err := withInstallationPublication(t.Context(), cfg, policy, nil, transport, func(*lockedInstallation) error {
				assertPublicationLocked(t, root)
				assertPublicationLocked(t, cfg.Home)
				assertPendingPublication(t, cfg, want)
				pending = testfixture.SnapshotTree(t, root)
				return failure
			})
			if !errors.Is(err, failure) {
				t.Fatalf("publication = %v; want continuation failure", err)
			}
			mustWorkspace(t, withLockedInstallation(t.Context(), cfg, func(*lockedInstallation) error {
				if !reflect.DeepEqual(pending, testfixture.SnapshotTree(t, root)) {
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
			}), func(*lockedInstallation) error { t.Fatal("refusal entered continuation"); return nil })
			if !errors.Is(err, tc.want) {
				t.Errorf("publication = %v; want %v", err, tc.want)
			}
			if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
				t.Fatal("refusal modified the installation or its surroundings")
			}
		})
	}
}
