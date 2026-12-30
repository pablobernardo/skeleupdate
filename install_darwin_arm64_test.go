//go:build cgo && !ios

package skeleupdate

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"aead.dev/minisign"
	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestPublicRollbackLifecycle(t *testing.T) {
	const a, b, c = "v1.0.0", "2.0.0", "v3.0.0"

	t.Run("retained target requires reverse approval", func(t *testing.T) {
		cfg, requests := installFixture(t, "", a, b, c)
		ctx := t.Context()
		assertRequests := func(want int32) {
			t.Helper()
			if got := requests.Load(); got != want {
				t.Fatalf("HTTP requests = %d; want %d", got, want)
			}
		}

		mustWorkspace(t, Install(ctx, cfg, a))
		assertPublicInstallation(t, cfg.InspectConfig, a, "")
		assertRequests(4)
		mustWorkspace(t, Install(ctx, cfg, b))

		// A fresh caller needs only its configured layout, with no tag
		// history or knowledge of how the installation is stored.
		info, originalB := assertPublicInstallation(t, cfg.InspectConfig, b, a)
		assertRequests(8)
		mustWorkspace(t, Rollback(ctx, cfg, info.ActiveTag, info.PreviousTag))
		info, originalA := assertPublicInstallation(t, cfg.InspectConfig, a, b)
		assertRequests(8)

		if err := Install(ctx, cfg, info.PreviousTag); !errors.Is(err, os.ErrExist) {
			t.Fatalf("Install retained tag = %v; want os.ErrExist", err)
		}
		info, activeA := assertPublicInstallation(t, cfg.InspectConfig, a, b)
		if !os.SameFile(originalA, activeA) {
			t.Fatal("Install of a retained tag replaced the active executable")
		}
		assertRequests(8)

		// A separately approved reverse rollback proves the retained B
		// still verifies offline, with its original executable and bytes.
		mustWorkspace(t, Rollback(ctx, cfg, info.ActiveTag, info.PreviousTag))
		_, activeB := assertPublicInstallation(t, cfg.InspectConfig, b, a)
		if !os.SameFile(originalB, activeB) {
			t.Fatal("Install of a retained tag replaced its executable")
		}
		assertRequests(8)

		mustWorkspace(t, Install(ctx, cfg, c))
		info, _ = assertPublicInstallation(t, cfg.InspectConfig, c, b)
		assertRequests(12)
		mustWorkspace(t, Rollback(ctx, cfg, info.ActiveTag, info.PreviousTag))
		assertPublicInstallation(t, cfg.InspectConfig, b, c)
		assertRequests(12)
	})

	t.Run("direct update and rollback", func(t *testing.T) {
		cfg, requests := installFixture(t, "", a, c)
		ctx := t.Context()
		mustWorkspace(t, Install(ctx, cfg, a))
		assertPublicInstallation(t, cfg.InspectConfig, a, "")
		mustWorkspace(t, Install(ctx, cfg, c))
		info, _ := assertPublicInstallation(t, cfg.InspectConfig, c, a)
		if got := requests.Load(); got != 8 {
			t.Fatalf("fixture requests before rollback = %d; want 8", got)
		}
		mustWorkspace(t, Rollback(ctx, cfg, info.ActiveTag, info.PreviousTag))
		assertPublicInstallation(t, cfg.InspectConfig, a, c)
		if got := requests.Load(); got != 8 {
			t.Fatalf("fixture requests after rollback = %d; want 8", got)
		}
	})
}

func assertPublicInstallation(t *testing.T, cfg InspectConfig, active, previous string) (InstallationInfo, os.FileInfo) {
	t.Helper()
	info, err := InspectInstallation(cfg)
	want := InstallationInfo{Status: Managed, ActiveTag: active, PreviousTag: previous}
	if err != nil || info != want {
		t.Fatalf("InspectInstallation = %+v, %v; want %+v", info, err, want)
	}
	if status, err := Inspect(cfg); err != nil || status != info.Status {
		t.Fatalf("Inspect = %v, %v; want %v", status, err, info.Status)
	}
	// The launcher is the consumer's configured path. Read, never run it.
	data, err := os.ReadFile(cfg.Launcher)
	if err != nil || string(data) != string(testfixture.SyntheticPreparedExecutable())+active {
		t.Fatalf("launcher does not select the signed executable for %q: %v", active, err)
	}
	executable, err := os.Stat(cfg.Launcher)
	mustWorkspace(t, err)
	return info, executable
}

func TestInstallAndRecover(t *testing.T) {
	const first, second, third = "v1.0.0", "2.0.0", "v3.0.0"
	cfg, requests := installFixture(t, "", first, second, third)
	root := filepath.Dir(cfg.Home)
	shared := filepath.Join(root, "shared")
	mustWorkspace(t, os.WriteFile(shared, []byte("shared data"), 0644))

	mustWorkspace(t, Install(t.Context(), cfg, first))
	assertInstalled(t, cfg, first, "")
	launcher, err := os.Lstat(cfg.Launcher)
	mustWorkspace(t, err)
	keep := filepath.Join(cfg.Home, "keep")
	mustWorkspace(t, os.WriteFile(keep, []byte("user data"), 0644))

	mustWorkspace(t, Install(t.Context(), cfg, second))
	assertInstalled(t, cfg, second, first)
	assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
	if got := requests.Load(); got != 8 {
		t.Fatalf("initial and update made %d requests; want 8", got)
	}

	// Stage the precise interruption between exclusive publication and the
	// current switch, without asking the public API to expose a crash hook.
	policy := cfg.preparedPolicy().ForInstallationTag(third)
	mustWorkspace(t, withInstallationPublication(t.Context(), cfg.InspectConfig, policy, nil, nil, nil))
	pending := installationRecord{Schema: 2, Product: cfg.Product, Home: cfg.Home, Launcher: cfg.Launcher,
		Executable: cfg.Executable, Active: second, Previous: first, Pending: third}
	assertPendingPublication(t, cfg.InspectConfig, pending)
	before := testfixture.SnapshotTree(t, root)

	denyInstallNetwork(t)
	mustWorkspace(t, Recover(t.Context(), cfg))
	assertActivationConfirmed(t, cfg.InspectConfig, pending, before, false)
	assertInstalled(t, cfg, third, second)
	assertActivationLinkIdentity(t, cfg.Launcher, launcher, true)
	for path, want := range map[string]string{shared: "shared data", keep: "user data"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Errorf("%q = %q, %v; want %q", path, got, err, want)
		}
	}

	confirmed := testfixture.SnapshotTree(t, root)
	mustWorkspace(t, Recover(t.Context(), cfg))
	wrong := cfg
	wrong.AssetName = func(tag, platform string) string { return "other_" + cfg.AssetName(tag, platform) }
	if err := Recover(t.Context(), wrong); !errors.Is(err, ErrChecksumNotFound) {
		t.Fatalf("Recover with a different asset name = %v; want ErrChecksumNotFound", err)
	}
	if !reflect.DeepEqual(confirmed, testfixture.SnapshotTree(t, root)) || requests.Load() != 12 {
		t.Fatal("confirmed recovery changed the layout or made HTTP requests")
	}
}

func TestInstallRefusesSignedUnusableRelease(t *testing.T) {
	const tag = "v1.0.0"
	for _, tc := range []struct {
		name     string
		want     error
		requests int32
	}{
		{"wrong asset with same digest", ErrChecksumNotFound, 3},
		{"incompatible Mach-O", installation.ErrPreparedExecutable, 4},
		{"oversized decompressed archive", ErrDownloadTooLarge, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, requests := installFixture(t, tc.name, tag)
			root := filepath.Dir(cfg.Home)
			mustWorkspace(t, os.WriteFile(filepath.Join(root, "keep"), []byte("shared data"), 0644))
			before := testfixture.SnapshotTree(t, root)
			if err := Install(t.Context(), cfg, tag); !errors.Is(err, tc.want) {
				t.Errorf("Install = %v; want %v", err, tc.want)
			}
			if got := requests.Load(); got != tc.requests {
				t.Errorf("Install made %d requests; want %d", got, tc.requests)
			}
			status, err := Inspect(cfg.InspectConfig)
			if err != nil || status != Absent || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
				t.Fatalf("rejected Install changed layout: Inspect = %v, %v; want unchanged Absent", status, err)
			}
		})
	}
}

func TestRecoverRefusesCancellationWithAlteredPrevious(t *testing.T) {
	const first, second, pending = "v1.0.0", "v2.0.0", "v3.0.0"
	cfg, requests := installFixture(t, "", first, second)
	mustWorkspace(t, Install(t.Context(), cfg, first))
	mustWorkspace(t, Install(t.Context(), cfg, second))
	denyInstallNetwork(t)
	mustWorkspace(t, withLockedInstallation(t.Context(), cfg.InspectConfig, func(tx *lockedInstallation) error {
		record, err := readInspectionRecord(cfg.InspectConfig)
		if err != nil {
			return err
		}
		record.Pending = pending // Intent exists; the pending version was never published.
		return writeInstallationRecord(cfg.InspectConfig, cfg.Home, tx.device, record)
	}))
	previous := filepath.Join(cfg.Home, "versions", first, cfg.Executable)
	original, err := os.ReadFile(previous)
	mustWorkspace(t, err)
	altered := append([]byte(nil), original...)
	altered[len(altered)-1] ^= 1
	mustWorkspace(t, os.WriteFile(previous, altered, 0700))
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	if err := Recover(t.Context(), cfg); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("Recover = %v; want ErrChecksumMismatch", err)
	}
	status, err := Inspect(cfg.InspectConfig)
	if err != nil || status != RecoveryRequired || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) || requests.Load() != 8 {
		t.Fatalf("rejected Recover changed state: Inspect = %v, %v; want unchanged RecoveryRequired and no requests", status, err)
	}

	// With the original evidence and bytes restored, the same intent can be
	// canceled without adopting any staging or changing the active version.
	mustWorkspace(t, os.WriteFile(previous, original, 0700))
	before = testfixture.SnapshotTree(t, root)
	record, err := readInspectionRecord(cfg.InspectConfig)
	mustWorkspace(t, err)
	mustWorkspace(t, Recover(t.Context(), cfg))
	assertActivationConfirmed(t, cfg.InspectConfig, record, before, true)
	assertInstalled(t, cfg, second, first)
}

func TestInstallationRetirementFailureAfterConfirmation(t *testing.T) {
	cfg, requests := installFixture(t, "", crashOldest, crashActive, crashTarget)
	ctx := t.Context()
	mustWorkspace(t, Install(ctx, cfg, crashOldest))
	mustWorkspace(t, Install(ctx, cfg, crashActive))
	root := filepath.Dir(cfg.Home)
	policy := cfg.preparedPolicy().ForInstallationTag(crashTarget)
	var before map[string]string
	var pending installationRecord
	err := withInstallationPublication(ctx, cfg.InspectConfig, policy, nil, nil, func(tx *lockedInstallation) error {
		record, status, err := tx.validate(ctx, policy)
		mustWorkspace(t, err)
		if status != RecoveryRequired {
			t.Fatalf("after publication: got %v; want RecoveryRequired", status)
		}
		pending = record
		versions, err := installation.OpenWritableDirectory(filepath.Join(cfg.Home, "versions"), tx.device)
		mustWorkspace(t, err)
		defer func() { mustWorkspace(t, versions.Close()) }()
		mustWorkspace(t, tx.switchInstallationCurrent(record))
		// Simulate obsolete evidence becoming unavailable after validation.
		// Move it aside rather than deleting it; recovery must not touch it.
		proof := filepath.Join(versions.Name(), record.Previous, preparedEvidenceDir)
		mustWorkspace(t, os.Rename(proof, filepath.Join(root, "obsolete-proof")))
		before = testfixture.SnapshotTree(t, root)
		return tx.confirmAndRetireActivation(versions, record)
	})
	if !errors.Is(err, os.ErrNotExist) || !strings.HasPrefix(err.Error(), `skeleupdate: activation confirmed; retire evidence for "`+crashOldest+`": `) {
		t.Fatalf("activation = %v; want a post-confirmation error wrapping os.ErrNotExist", err)
	}
	assertActivationConfirmed(t, cfg.InspectConfig, pending, before, false)
	assertInstalled(t, cfg, crashTarget, crashActive)
	confirmed := testfixture.SnapshotTree(t, root)
	denyInstallNetwork(t)
	for attempt := 1; attempt <= 2; attempt++ {
		mustWorkspace(t, Recover(ctx, cfg))
		if !reflect.DeepEqual(confirmed, testfixture.SnapshotTree(t, root)) || requests.Load() != 12 {
			t.Fatalf("Recover #%d changed confirmed state or made a request", attempt)
		}
	}
}

func assertInstalled(t *testing.T, cfg InstallConfig, active, previous string) {
	t.Helper()
	status, err := Inspect(cfg.InspectConfig)
	if err != nil || status != Managed {
		t.Fatalf("Inspect = %v, %v; want Managed", status, err)
	}
	record, err := readInspectionRecord(cfg.InspectConfig)
	mustWorkspace(t, err)
	if record.Active != active || record.Previous != previous || record.Pending != "" {
		t.Fatalf("record = %+v; want active %q, previous %q and no pending", record, active, previous)
	}
	for _, tag := range []string{active, previous} {
		if tag == "" {
			continue
		}
		version := filepath.Join(cfg.Home, "versions", tag)
		for name, want := range map[string]string{
			cfg.Executable: string(testfixture.SyntheticPreparedExecutable()) + tag,
			"LICENSE":      "synthetic notice for " + tag,
		} {
			got, err := os.ReadFile(filepath.Join(version, name))
			if err != nil || string(got) != want {
				t.Errorf("%s/%s = %q, %v; want the signed bytes", tag, name, got, err)
			}
		}
	}
}

func denyInstallNetwork(t *testing.T) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		t.Errorf("unexpected offline request: %s", req.URL)
		return nil, errors.New("test disallows network access")
	})
	t.Cleanup(func() { http.DefaultTransport = original })
}

func installFixture(t *testing.T, defect string, tags ...string) (InstallConfig, *atomic.Int32) {
	t.Helper()
	cfg, bodies := installReleaseFixture(t, defect, tags...)
	return cfg, serveInstallReleases(t, bodies)
}

func installAssetName(tag, platform string) string {
	return "demo_" + tag + "_" + platform + ".tar.gz"
}

func installReleaseFixture(t *testing.T, defect string, tags ...string) (InstallConfig, map[string][]byte) {
	t.Helper()
	root := t.TempDir()
	public, private, err := minisign.GenerateEdDSAKey(nil)
	mustWorkspace(t, err)
	cfg := InstallConfig{
		InspectConfig: InspectConfig{
			Product: "demo", Executable: "demo", Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo"),
		},
		Owner: "example", Repository: "tools", PublicKey: public.String(), Notices: []string{"LICENSE"},
		AssetName: installAssetName,
	}
	bodies := make(map[string][]byte)
	for i, tag := range tags {
		asset := cfg.AssetName(tag, "darwin_arm64")
		executable := testfixture.SyntheticPreparedExecutable()
		if defect == "incompatible Mach-O" {
			executable = testfixture.EditMachOWord(4, 0x01000007)(executable) // CPU_TYPE_X86_64
		}
		entries := testfixture.SkeleFooEntries()[:2]
		entries[0].Header.Name, entries[0].Body = cfg.Executable, string(executable)+tag
		if defect == "oversized decompressed archive" {
			entries[0].Body += strings.Repeat("a", 32<<20)
		}
		entries[1].Header.Name, entries[1].Body = "LICENSE", "synthetic notice for "+tag
		archive := testfixture.PreparedGzip(t, testfixture.PreparedTar(t, entries))
		signedName := asset
		if defect == "wrong asset with same digest" {
			signedName = "other_" + asset
		}
		manifest := fmt.Sprintf("%x  %s", sha256.Sum256(archive), signedName)
		reader := minisign.NewReader(strings.NewReader(manifest))
		_, err := io.Copy(io.Discard, reader)
		mustWorkspace(t, err)
		signature := reader.SignWithComments(private, "skeleupdate-v1 github.com/example/tools demo "+tag, "synthetic fixture")
		base := 3*i + 1
		bodies["tags/"+tag] = fmt.Appendf(nil, `{"id":%d,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"id":%d,"state":"uploaded","name":%q,"size":%d},{"id":%d,"state":"uploaded","name":"SHA256SUMS","size":%d},{"id":%d,"state":"uploaded","name":"SHA256SUMS.minisig","size":%d}]}`,
			i+1, tag, base, asset, len(archive), base+1, len(manifest), base+2, len(signature))
		for j, body := range [][]byte{archive, []byte(manifest), signature} {
			bodies[fmt.Sprintf("assets/%d", base+j)] = body
		}
	}
	return cfg, bodies
}

func serveInstallReleases(t *testing.T, bodies map[string][]byte) *atomic.Int32 {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		endpoint, ok := strings.CutPrefix(r.URL.Path, "/repos/example/tools/releases/")
		body, exists := bodies[endpoint]
		if !ok || !exists {
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	original := http.DefaultTransport
	http.DefaultTransport = cloneLoopbackTransport(t, srv)
	t.Cleanup(func() { http.DefaultTransport = original })
	return &requests
}
