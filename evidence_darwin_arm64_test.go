//go:build cgo

package skeleupdate

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"aead.dev/minisign"
	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

// Independent on-disk fixture names; changes to the engine must not change them.
const (
	preparedEvidenceDir = ".skeleupdate-evidence"
	preparedManifest    = "SHA256SUMS"
	preparedSignature   = "SHA256SUMS.minisig"
	preparedArchive     = "archive.tar.gz"
)

func evidenceFixture(t *testing.T, executable []byte) (installation.PreparedPolicy, map[string][]byte) {
	t.Helper()
	const tag = "v2.0.0"
	name := func(tag, platform string) string { return "demo_" + tag + "_" + platform + ".tar.gz" }
	public, private, err := minisign.GenerateEdDSAKey(nil)
	mustWorkspace(t, err)
	policy := installation.PreparedPolicy{
		Product: "demo", Executable: "demo", AssetName: name, Notices: []string{"LICENSE"},
		Owner: "example", Repository: "tools", ReleaseProduct: "demo", PublicKey: public.String(),
	}.ForInstallationTag(tag)
	entries := testfixture.SkeleFooEntries()[:2]
	entries[0].Header.Name, entries[0].Body = "demo", string(executable)
	entries[1].Header.Name, entries[1].Body = "LICENSE", "synthetic notice"
	archive := testfixture.PreparedGzip(t, testfixture.PreparedTar(t, entries))
	// No trailing LF, so reserialization would change the signed bytes.
	manifest := fmt.Sprintf("%x  %s", sha256.Sum256(archive), policy.ArtifactName)
	reader := minisign.NewReader(strings.NewReader(manifest))
	_, err = io.Copy(io.Discard, reader)
	mustWorkspace(t, err)
	signature := reader.SignWithComments(private, "skeleupdate-v1 github.com/example/tools demo "+tag, "synthetic fixture")
	return policy, map[string][]byte{
		preparedManifest:  []byte(manifest),
		preparedSignature: signature,
		preparedArchive:   archive,
	}
}

func TestPrepareInstallationEvidence(t *testing.T) {
	workspace := t.TempDir()
	mustWorkspace(t, os.Chmod(workspace, 0700))
	policy, evidence := evidenceFixture(t, syntheticPreparedExecutable())
	var requests string
	transport := downloadTransport(func(req *http.Request) (*http.Response, error) {
		const base = "https://api.github.com/repos/example/tools/releases/"
		var body []byte
		switch req.URL.String() {
		case base + "tags/" + policy.Tag:
			requests += "M"
			body = fmt.Appendf(nil, `{"id":1,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"id":1,"state":"uploaded","name":%q,"size":%d},{"id":2,"state":"uploaded","name":"SHA256SUMS","size":%d},{"id":3,"state":"uploaded","name":"SHA256SUMS.minisig","size":%d}]}`, policy.Tag, policy.ArtifactName, len(evidence[preparedArchive]), len(evidence[preparedManifest]), len(evidence[preparedSignature]))
		case base + "assets/3":
			requests += "S"
			body = evidence[preparedSignature]
		case base + "assets/2":
			requests += "C"
			body = evidence[preparedManifest]
		case base + "assets/1":
			requests += "A"
			body = evidence[preparedArchive]
		default:
			t.Fatalf("unexpected request: %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	version, err := installation.PrepareVersion(t.Context(), workspace, policy, installation.RemoteRelease(transport, acquisitionErrors()), acquisitionErrors())
	mustWorkspace(t, err)
	if requests != "MSCA" || filepath.Dir(version) != workspace {
		t.Fatalf("requests = %q, version = %q; want signed lookup and direct workspace child", requests, version)
	}
	testfixture.AssertPreparedNames(t, version, preparedEvidenceDir, "LICENSE", policy.Executable)
	proof := filepath.Join(version, preparedEvidenceDir)
	assertPreparationMode(t, version, os.ModeDir|0700)
	assertPreparationMode(t, proof, os.ModeDir|0700)
	testfixture.AssertPreparedNames(t, proof, preparedManifest, preparedSignature, preparedArchive)
	for name, want := range evidence {
		path := filepath.Join(proof, name)
		assertPreparationMode(t, path, 0600)
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s did not retain the exact bytes: %v", name, err)
		}
	}
	parent, err := os.Open(workspace)
	mustWorkspace(t, err)
	t.Cleanup(func() { mustWorkspace(t, parent.Close()) })
	mustWorkspace(t, installation.ReauthorizeVersion(t.Context(), parent, policy, acquisitionErrors()))
	if requests != "MSCA" {
		t.Fatalf("offline reauthorization made a request: %q", requests)
	}
}

func TestReauthorizePreparedVersion(t *testing.T) {
	// Make any accidental call through the default HTTP transport fail locally.
	original := http.DefaultTransport
	networkCalls := 0
	http.DefaultTransport = downloadTransport(func(req *http.Request) (*http.Response, error) {
		networkCalls++
		return nil, fmt.Errorf("unexpected offline request: %s", req.URL)
	})
	t.Cleanup(func() {
		http.DefaultTransport = original
		if networkCalls != 0 {
			t.Errorf("reauthorization made %d network calls", networkCalls)
		}
	})
	const proof = preparedEvidenceDir + "/"
	modify := func(name string) func(*testing.T, string, *installation.PreparedPolicy) {
		return func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			mustWorkspace(t, err)
			data[0] ^= 0x80
			mustWorkspace(t, os.WriteFile(path, data, 0600))
		}
	}
	remove := func(name string) func(*testing.T, string, *installation.PreparedPolicy) {
		return func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.Remove(filepath.Join(dir, name)))
		}
	}
	for _, tc := range []struct {
		name     string
		change   func(*testing.T, string, *installation.PreparedPolicy)
		want     error
		badMachO bool
	}{
		{name: "exact version"},
		{name: "tampered manifest", change: modify(proof + preparedManifest), want: ErrAuthentication},
		{name: "tampered signature", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			// The untrusted comment is not authenticated; corrupt the packet instead.
			path := filepath.Join(dir, proof+preparedSignature)
			data, err := os.ReadFile(path)
			mustWorkspace(t, err)
			data[bytes.IndexByte(data, '\n')+1] = '!'
			mustWorkspace(t, os.WriteFile(path, data, 0600))
		}, want: ErrAuthentication},
		{name: "tampered archive", change: modify(proof + preparedArchive), want: ErrChecksumMismatch},
		{name: "tampered executable", change: modify("demo"), want: ErrChecksumMismatch},
		{name: "tampered notice", change: modify("LICENSE"), want: ErrChecksumMismatch},
		{name: "missing archive", change: remove(proof + preparedArchive), want: installation.ErrLayout},
		{name: "missing manifest", change: remove(proof + preparedManifest), want: installation.ErrLayout},
		{name: "missing signature", change: remove(proof + preparedSignature), want: installation.ErrLayout},
		{name: "missing notice", change: remove("LICENSE"), want: installation.ErrLayout},
		{name: "wrong policy key", change: func(t *testing.T, _ string, p *installation.PreparedPolicy) {
			other, _, err := minisign.GenerateEdDSAKey(nil)
			mustWorkspace(t, err)
			p.PublicKey = other.String()
		}, want: ErrAuthentication},
		{name: "wrong policy repository", change: func(_ *testing.T, _ string, p *installation.PreparedPolicy) {
			p.Repository = "other"
		}, want: ErrAuthentication},
		{name: "wrong policy product", change: func(_ *testing.T, _ string, p *installation.PreparedPolicy) {
			p.Product, p.ReleaseProduct = "other", "other"
		}, want: ErrAuthentication},
		{name: "wrong policy tag", change: func(_ *testing.T, _ string, p *installation.PreparedPolicy) {
			p.Tag = "2.0.0"
			p.ArtifactName = p.AssetName(p.Tag, "darwin_arm64")
		}, want: ErrAuthentication},
		{name: "wrong policy artifact", change: func(_ *testing.T, _ string, p *installation.PreparedPolicy) {
			p.ArtifactName = "other_darwin_arm64.tar.gz"
		}, want: ErrInvalidConfig},
		{name: "signed but incompatible Mach-O", badMachO: true, want: installation.ErrPreparedExecutable},
		{name: "wrong payload mode", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.Chmod(filepath.Join(dir, "demo"), 0755))
		}, want: os.ErrPermission},
		{name: "evidence too large for policy", change: func(_ *testing.T, _ string, p *installation.PreparedPolicy) {
			p.MaxBytes = 1
		}, want: ErrDownloadTooLarge},
		{name: "extra payload", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.WriteFile(filepath.Join(dir, "extra"), nil, 0600))
		}, want: installation.ErrLayout},
		{name: "extra evidence", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.WriteFile(filepath.Join(dir, proof, "extra"), nil, 0600))
		}, want: installation.ErrLayout},
		{name: "evidence with ACL", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			out, err := exec.Command("/bin/chmod", "+a", "group:everyone allow read", filepath.Join(dir, proof, preparedArchive)).CombinedOutput()
			if err != nil {
				t.Fatalf("set fixture ACL: %v: %s", err, out)
			}
		}, want: os.ErrPermission},
		{name: "symlinked evidence directory", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			target := filepath.Join(filepath.Dir(dir), "outside")
			mustWorkspace(t, os.Rename(filepath.Join(dir, preparedEvidenceDir), target))
			mustWorkspace(t, os.Symlink(target, filepath.Join(dir, preparedEvidenceDir)))
		}, want: installation.ErrLayout},
		{name: "hardlinked evidence", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.Link(filepath.Join(dir, proof, preparedArchive), filepath.Join(filepath.Dir(dir), "alias")))
		}, want: os.ErrPermission},
		{name: "hardlinked payload", change: func(t *testing.T, dir string, _ *installation.PreparedPolicy) {
			mustWorkspace(t, os.Link(filepath.Join(dir, "demo"), filepath.Join(filepath.Dir(dir), "alias")))
		}, want: os.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			executable := syntheticPreparedExecutable()
			if tc.badMachO {
				executable = editPreparedTestWord(40, 2)(executable)
			}
			policy, evidence := evidenceFixture(t, executable)
			name := policy.Tag
			dir := filepath.Join(root, name)
			mustWorkspace(t, os.MkdirAll(filepath.Join(dir, preparedEvidenceDir), 0700))
			mustWorkspace(t, os.WriteFile(filepath.Join(dir, "demo"), executable, 0700))
			mustWorkspace(t, os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("synthetic notice"), 0600))
			for name, data := range evidence {
				mustWorkspace(t, os.WriteFile(filepath.Join(dir, proof, name), data, 0600))
			}
			if tc.change != nil {
				tc.change(t, dir, &policy)
			}
			if policy.Tag != name {
				// Simulate replay in the directory for the requested tag.
				target := filepath.Join(root, "between-tags")
				mustWorkspace(t, os.Rename(dir, target))
				mustWorkspace(t, os.Rename(target, filepath.Join(root, policy.Tag)))
			}
			before := snapshotEvidenceFixture(t, root)
			parent, err := os.Open(root)
			mustWorkspace(t, err)
			t.Cleanup(func() { mustWorkspace(t, parent.Close()) })
			if err := installation.ReauthorizeVersion(t.Context(), parent, policy, acquisitionErrors()); !errors.Is(err, tc.want) {
				t.Errorf("reauthorization = %v; want %v", err, tc.want)
			}
			if after := snapshotEvidenceFixture(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("reauthorization modified the fixture")
			}
		})
	}
}

func snapshotEvidenceFixture(t *testing.T, root string) map[string]string {
	t.Helper()
	state := make(map[string]string)
	mustWorkspace(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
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
	}))
	return state
}
