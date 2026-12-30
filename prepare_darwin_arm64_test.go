//go:build cgo

package skeleupdate

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"
	payloadarchive "github.com/pablobernardo/skeleupdate/internal/archive"
	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestPrepareInstallationVersion(t *testing.T) {
	const (
		tag          = "v3.0.0"
		platform     = "darwin_arm64"
		base         = "https://api.github.com/repos/example/tools/releases/"
		identity     = "skeleupdate-v1 github.com/example/tools demo " + tag
		expectedName = "skelefoo_v3.0.0_darwin_arm64.tar.gz"
	)
	name := func(tag, platform string) string { return "skelefoo_" + tag + "_" + platform + ".tar.gz" }
	callbackErr := errors.New("trusted callback failed")
	for _, tc := range []struct {
		name, comment, requests  string
		editRelease              func(*installation.PreparedPolicy)
		editExecutable           func([]byte) []byte
		want                     error
		wrongPin, badSignature   bool
		missingNotice, tampered  bool
		large, unsafe, unmanaged bool
	}{
		{name: "stages signed version", requests: "MSCA"},
		{name: "callback error", want: callbackErr, requests: "MSCA"},
		{name: "unsafe existing home", unsafe: true, want: os.ErrPermission},
		{name: "unmanaged layout", unmanaged: true, want: installation.ErrLayout},
		{name: "other local product policy", editRelease: func(c *installation.PreparedPolicy) { c.ReleaseProduct = "other" }, want: ErrInvalidConfig},
		{name: "other signed product", comment: "skeleupdate-v1 github.com/example/tools other " + tag, want: ErrAuthentication, requests: "MSC"},
		{name: "other signed owner", comment: "skeleupdate-v1 github.com/other/tools demo " + tag, want: ErrAuthentication, requests: "MSC"},
		{name: "other signed repository", comment: "skeleupdate-v1 github.com/example/other demo " + tag, want: ErrAuthentication, requests: "MSC"},
		{name: "other signed tag", comment: "skeleupdate-v1 github.com/example/tools demo 3.0.0", want: ErrAuthentication, requests: "MSC"},
		{name: "wrong pin", wrongPin: true, want: ErrAuthentication, requests: "MSC"},
		{name: "invalid signature", badSignature: true, want: ErrAuthentication, requests: "MSC"},
		{name: "other artifact", editRelease: func(c *installation.PreparedPolicy) {
			c.ArtifactName = "skelefoo_alt_v3.0.0_darwin_arm64.tar.gz"
		}, want: ErrInvalidConfig},
		{name: "other platform name", editRelease: func(c *installation.PreparedPolicy) {
			c.ArtifactName = "skelefoo_v3.0.0_linux_arm64.tar.gz"
		}, want: ErrInvalidConfig},
		{name: "tampered archive", tampered: true, want: ErrChecksumMismatch, requests: "MSCA"},
		{name: "missing notice", missingNotice: true, want: tar.ErrHeader, requests: "MSCA"},
		{name: "archive exceeds preparation cap by one", large: true, want: ErrDownloadTooLarge, requests: "MSC"},
		{name: "archive exceeds preparation cap with larger caller limit", large: true, editRelease: func(c *installation.PreparedPolicy) {
			c.MaxBytes = payloadarchive.MaxCompressedBytes + 1
		}, want: ErrDownloadTooLarge, requests: "MSC"},
		{name: "stricter caller limit", editRelease: func(c *installation.PreparedPolicy) { c.MaxBytes = 1 }, want: ErrDownloadTooLarge, requests: "MSC"},
		{name: "canceled during archive download", want: context.Canceled, requests: "MSCA"},
		{name: "fat Mach-O", editExecutable: editPreparedTestWord(0, 0xbebafeca), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "x86-64 Mach-O", editExecutable: editPreparedTestWord(4, 0x01000007), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "arm64e Mach-O", editExecutable: editPreparedTestWord(8, 2), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "Mach-O dylib", editExecutable: editPreparedTestWord(12, 6), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "iOS ARM64", editExecutable: editPreparedTestWord(40, 2), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "missing macOS build command", editExecutable: editPreparedTestWord(32, 0x1b), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "truncated Mach-O", editExecutable: func(p []byte) []byte { return p[:40] }, want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "oversized command count", editExecutable: editPreparedTestWord(16, 0xffffffff), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "oversized command", editExecutable: editPreparedTestWord(36, 0xfffffff8), want: installation.ErrPreparedExecutable, requests: "MSCA"},
		{name: "oversized build tool count", editExecutable: editPreparedTestWord(52, 0xffffffff), want: installation.ErrPreparedExecutable, requests: "MSCA"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, current := workspaceFixture(t)
			root := filepath.Dir(cfg.Home)

			local := cfg
			if tc.unmanaged {
				local.Launcher += "-absent"
			}
			if tc.unsafe {
				mustWorkspace(t, os.Chmod(cfg.Home, 0720))
			}
			before := snapshotEvidenceFixture(t, root)
			public, private, err := minisign.GenerateEdDSAKey(nil)
			mustWorkspace(t, err)
			policy := installation.PreparedPolicy{
				Product: cfg.Product, Executable: cfg.Executable, AssetName: name,
				Owner: "example", Repository: "tools", ReleaseProduct: "demo", PublicKey: public.String(),
				Tag: tag, ArtifactName: expectedName,
			}
			if tc.wrongPin {
				other, _, err := minisign.GenerateEdDSAKey(nil)
				mustWorkspace(t, err)
				policy.PublicKey = other.String()
			}
			if tc.editRelease != nil {
				tc.editRelease(&policy)
			}

			entries := testfixture.SkeleFooEntries()
			executable := syntheticPreparedExecutable()
			if tc.editExecutable != nil {
				executable = tc.editExecutable(executable)
			}
			entries[0].Header.Name, entries[0].Body = cfg.Executable, string(executable)
			policy.Notices = []string{"LICENSE", "LICENSE-TEMPLATES", "THIRD_PARTY_NOTICES"}
			if tc.missingNotice {
				entries = entries[:len(entries)-1]
			}
			archive := testfixture.PreparedGzip(t, testfixture.PreparedTar(t, entries))
			manifest := fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), policy.ArtifactName)
			signed := manifest
			if tc.badSignature {
				signed += "different signed bytes"
			}
			reader := minisign.NewReader(strings.NewReader(signed))
			_, err = io.Copy(io.Discard, reader)
			mustWorkspace(t, err)
			signature := reader.SignWithComments(private, cmp.Or(tc.comment, identity), "offline fixture")
			if tc.tampered {
				archive[0] ^= 1
			}
			archiveSize := len(archive)
			if tc.large {
				archiveSize = payloadarchive.MaxCompressedBytes + 1
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var requests, workspace string
			transport := downloadTransport(func(req *http.Request) (*http.Response, error) {
				var body io.Reader
				switch req.URL.String() {
				case base + "tags/" + tag:
					requests += "M"
					body = strings.NewReader(fmt.Sprintf(`{"id":1,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"id":1,"state":"uploaded","name":%q,"size":%d},{"id":2,"state":"uploaded","name":"SHA256SUMS","size":%d},{"id":3,"state":"uploaded","name":"SHA256SUMS.minisig","size":%d}]}`, tag, policy.ArtifactName, archiveSize, len(manifest), len(signature)))
					found, err := filepath.Glob(filepath.Join(cfg.Home, ".skeleupdate-*"))
					if err != nil || len(found) != 1 {
						t.Fatalf("expected one private workspace during lookup: %v, %v", found, err)
					}
					workspace = found[0]
				case base + "assets/3":
					requests += "S"
					body = bytes.NewReader(signature)
				case base + "assets/2":
					requests += "C"
					body = strings.NewReader(manifest)
				case base + "assets/1":
					requests += "A"
					files, err := os.ReadDir(workspace)
					if err != nil || len(files) != 1 || !strings.HasPrefix(files[0].Name(), "skeleupdate-") {
						t.Fatalf("download not contained in its workspace: %v, %v", files, err)
					}
					assertPreparationMode(t, filepath.Join(workspace, files[0].Name()), 0600)
					body = bytes.NewReader(archive)
				default:
					t.Fatalf("unexpected request: %s", req.URL)
				}
				response := &http.Response{StatusCode: http.StatusOK, ContentLength: -1, Body: io.NopCloser(body)}
				if tc.want == context.Canceled && strings.HasSuffix(requests, "A") {
					response.Body = cancelOnClose{&fixtureBody{Reader: body}, cancel}
				}
				return response, nil
			})

			calls := 0
			err = withTestScratch(t, local, current, func(dir string) error {
				payload, err := installation.PrepareVersion(ctx, dir, policy, installation.RemoteRelease(transport, acquisitionErrors()), acquisitionErrors())
				if err != nil {
					return err
				}
				calls++
				if tc.want != nil && tc.want != callbackErr {
					t.Fatal("rejected input reached the trusted callback")
				}
				if workspace == "" || filepath.Dir(payload) != workspace {
					t.Fatalf("payload %q not in a dedicated subdirectory of %q", payload, workspace)
				}
				assertPreparationMode(t, workspace, os.ModeDir|0700)
				assertPreparationMode(t, payload, os.ModeDir|0700)
				testfixture.AssertPreparedNames(t, payload, preparedEvidenceDir, "LICENSE", "LICENSE-TEMPLATES", "THIRD_PARTY_NOTICES", cfg.Executable)
				for i, entry := range entries {
					path := filepath.Join(payload, entry.Header.Name)
					mode := os.FileMode(0600)
					if i == 0 {
						mode = 0700
					}
					assertPreparationMode(t, path, mode)
					got, err := os.ReadFile(path)
					if err != nil || string(got) != entry.Body {
						t.Fatalf("payload %q = %q, %v", path, got, err)
					}
				}
				assertPublicationLocked(t, cfg.Home)
				assertWorkspacePreserved(t, cfg, before, dir)
				return tc.want
			})
			wantCalls := 0
			if tc.want == nil || tc.want == callbackErr {
				wantCalls = 1
			}
			if !errors.Is(err, tc.want) || calls != wantCalls || requests != tc.requests {
				t.Errorf("err = %v, callback calls = %d, requests = %q; want %v, %d, %q", err, calls, requests, tc.want, wantCalls, tc.requests)
			}

			assertWorkspacePreserved(t, cfg, before)
			if tc.unsafe {
				assertPreparationMode(t, cfg.Home, os.ModeDir|0720)
			}
		})
	}
}

// Exercise the real lock, validation and scratch lifetime without publishing.
func withTestScratch(t *testing.T, cfg InspectConfig, current installation.PreparedPolicy, use func(string) error) error {
	t.Helper()
	return withLockedInstallation(t.Context(), cfg, func(tx *lockedInstallation) (err error) {
		if _, _, err := tx.validate(t.Context(), current); err != nil {
			return err
		}
		scratch, err := installation.NewScratch(tx.home, tx.device)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, scratch.Close()) }()
		return use(scratch.Dir().Name())
	})
}

func assertPreparationMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != want {
		t.Fatalf("%q: info %v, err %v; want mode %v", path, info, err, want)
	}
}

func syntheticPreparedExecutable() []byte {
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

func editPreparedTestWord(offset int, word uint32) func([]byte) []byte {
	return func(p []byte) []byte {
		binary.LittleEndian.PutUint32(p[offset:], word)
		return p
	}
}
