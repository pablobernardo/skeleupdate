//go:build cgo

package install

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"aead.dev/minisign"
	"github.com/pablobernardo/skeleupdate/internal/download"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

// Independent on-disk fixture names; changes to the engine must not change them.
const (
	fixtureEvidenceDir       = ".skeleupdate-evidence"
	fixtureEvidenceManifest  = "SHA256SUMS"
	fixtureEvidenceSignature = "SHA256SUMS.minisig"
	fixtureEvidenceArchive   = "archive.tar.gz"
)

var (
	errEvidenceAuthentication = errors.New("evidence test: authentication")
	errEvidenceRateLimited    = errors.New("evidence test: rate limited")

	evidenceTestErrors = download.Errors{
		InvalidConfig:    &errExtractInvalidConfig,
		RateLimited:      &errEvidenceRateLimited,
		ChecksumMismatch: &errExtractChecksumMismatch,
		DownloadTooLarge: &errExtractDownloadTooLarge,
		Authentication:   &errEvidenceAuthentication,
	}
)

func evidenceFixture(t *testing.T, executable []byte) (PreparedPolicy, map[string][]byte) {
	t.Helper()
	const tag = "v2.0.0"
	name := func(tag, platform string) string { return "demo_" + tag + "_" + platform + ".tar.gz" }
	public, private, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	policy := PreparedPolicy{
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
	if err != nil {
		t.Fatal(err)
	}
	signature := reader.SignWithComments(private, "skeleupdate-v1 github.com/example/tools demo "+tag, "synthetic fixture")
	return policy, map[string][]byte{
		fixtureEvidenceManifest:  []byte(manifest),
		fixtureEvidenceSignature: signature,
		fixtureEvidenceArchive:   archive,
	}
}

func TestPrepareInstallationEvidence(t *testing.T) {
	workspace := t.TempDir()
	if err := os.Chmod(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	policy, evidence := evidenceFixture(t, testfixture.SyntheticPreparedExecutable())
	var requests string
	transport := testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		const base = "https://api.github.com/repos/example/tools/releases/"
		var body []byte
		switch req.URL.String() {
		case base + "tags/" + policy.Tag:
			requests += "M"
			body = fmt.Appendf(nil, `{"id":1,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"id":1,"state":"uploaded","name":%q,"size":%d},{"id":2,"state":"uploaded","name":"SHA256SUMS","size":%d},{"id":3,"state":"uploaded","name":"SHA256SUMS.minisig","size":%d}]}`, policy.Tag, policy.ArtifactName, len(evidence[fixtureEvidenceArchive]), len(evidence[fixtureEvidenceManifest]), len(evidence[fixtureEvidenceSignature]))
		case base + "assets/3":
			requests += "S"
			body = evidence[fixtureEvidenceSignature]
		case base + "assets/2":
			requests += "C"
			body = evidence[fixtureEvidenceManifest]
		case base + "assets/1":
			requests += "A"
			body = evidence[fixtureEvidenceArchive]
		default:
			t.Fatalf("unexpected request: %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	version, err := PrepareVersion(t.Context(), workspace, policy, RemoteRelease(transport, evidenceTestErrors), evidenceTestErrors)
	if err != nil {
		t.Fatal(err)
	}
	if requests != "MSCA" || filepath.Dir(version) != workspace {
		t.Fatalf("requests = %q, version = %q; want signed lookup and direct workspace child", requests, version)
	}
	testfixture.AssertPreparedNames(t, version, fixtureEvidenceDir, "LICENSE", policy.Executable)
	proof := filepath.Join(version, fixtureEvidenceDir)
	testfixture.AssertPreparationMode(t, version, os.ModeDir|0700)
	testfixture.AssertPreparationMode(t, proof, os.ModeDir|0700)
	testfixture.AssertPreparedNames(t, proof, fixtureEvidenceManifest, fixtureEvidenceSignature, fixtureEvidenceArchive)
	for name, want := range evidence {
		path := filepath.Join(proof, name)
		testfixture.AssertPreparationMode(t, path, 0600)
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s did not retain the exact bytes: %v", name, err)
		}
	}
	parent, err := os.Open(workspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := parent.Close(); err != nil {
			t.Fatal(err)
		}
	})
	if err := ReauthorizeVersion(t.Context(), parent, policy, evidenceTestErrors); err != nil {
		t.Fatal(err)
	}
	if requests != "MSCA" {
		t.Fatalf("offline reauthorization made a request: %q", requests)
	}
}

func TestReauthorizePreparedVersion(t *testing.T) {
	// Make any accidental call through the default HTTP transport fail locally.
	original := http.DefaultTransport
	networkCalls := 0
	http.DefaultTransport = testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		networkCalls++
		return nil, fmt.Errorf("unexpected offline request: %s", req.URL)
	})
	t.Cleanup(func() {
		http.DefaultTransport = original
		if networkCalls != 0 {
			t.Errorf("reauthorization made %d network calls", networkCalls)
		}
	})
	const proof = fixtureEvidenceDir + "/"
	modify := func(name string) func(*testing.T, string, *PreparedPolicy) {
		return func(t *testing.T, dir string, _ *PreparedPolicy) {
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data[0] ^= 0x80
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	remove := func(name string) func(*testing.T, string, *PreparedPolicy) {
		return func(t *testing.T, dir string, _ *PreparedPolicy) {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name     string
		change   func(*testing.T, string, *PreparedPolicy)
		want     error
		badMachO bool
	}{
		{name: "exact version"},
		{name: "tampered manifest", change: modify(proof + fixtureEvidenceManifest), want: errEvidenceAuthentication},
		{name: "tampered signature", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			// The untrusted comment is not authenticated; corrupt the packet instead.
			path := filepath.Join(dir, proof+fixtureEvidenceSignature)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data[bytes.IndexByte(data, '\n')+1] = '!'
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
		}, want: errEvidenceAuthentication},
		{name: "tampered archive", change: modify(proof + fixtureEvidenceArchive), want: errExtractChecksumMismatch},
		{name: "tampered executable", change: modify("demo"), want: errExtractChecksumMismatch},
		{name: "tampered notice", change: modify("LICENSE"), want: errExtractChecksumMismatch},
		{name: "missing archive", change: remove(proof + fixtureEvidenceArchive), want: ErrLayout},
		{name: "missing manifest", change: remove(proof + fixtureEvidenceManifest), want: ErrLayout},
		{name: "missing signature", change: remove(proof + fixtureEvidenceSignature), want: ErrLayout},
		{name: "missing notice", change: remove("LICENSE"), want: ErrLayout},
		{name: "wrong policy key", change: func(t *testing.T, _ string, p *PreparedPolicy) {
			other, _, err := minisign.GenerateEdDSAKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			p.PublicKey = other.String()
		}, want: errEvidenceAuthentication},
		{name: "wrong policy repository", change: func(_ *testing.T, _ string, p *PreparedPolicy) {
			p.Repository = "other"
		}, want: errEvidenceAuthentication},
		{name: "wrong policy product", change: func(_ *testing.T, _ string, p *PreparedPolicy) {
			p.Product, p.ReleaseProduct = "other", "other"
		}, want: errEvidenceAuthentication},
		{name: "wrong policy tag", change: func(_ *testing.T, _ string, p *PreparedPolicy) {
			p.Tag = "2.0.0"
			p.ArtifactName = p.AssetName(p.Tag, "darwin_arm64")
		}, want: errEvidenceAuthentication},
		{name: "wrong policy artifact", change: func(_ *testing.T, _ string, p *PreparedPolicy) {
			p.ArtifactName = "other_darwin_arm64.tar.gz"
		}, want: errExtractInvalidConfig},
		{name: "signed but incompatible Mach-O", badMachO: true, want: ErrPreparedExecutable},
		{name: "wrong payload mode", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			if err := os.Chmod(filepath.Join(dir, "demo"), 0755); err != nil {
				t.Fatal(err)
			}
		}, want: os.ErrPermission},
		{name: "evidence too large for policy", change: func(_ *testing.T, _ string, p *PreparedPolicy) {
			p.MaxBytes = 1
		}, want: errExtractDownloadTooLarge},
		{name: "extra payload", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			if err := os.WriteFile(filepath.Join(dir, "extra"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}, want: ErrLayout},
		{name: "extra evidence", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			if err := os.WriteFile(filepath.Join(dir, proof, "extra"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}, want: ErrLayout},
		{name: "evidence with ACL", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			out, err := exec.Command("/bin/chmod", "+a", "group:everyone allow read", filepath.Join(dir, proof, fixtureEvidenceArchive)).CombinedOutput()
			if err != nil {
				t.Fatalf("set fixture ACL: %v: %s", err, out)
			}
		}, want: os.ErrPermission},
		{name: "symlinked evidence directory", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			target := filepath.Join(filepath.Dir(dir), "outside")
			if err := os.Rename(filepath.Join(dir, fixtureEvidenceDir), target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(dir, fixtureEvidenceDir)); err != nil {
				t.Fatal(err)
			}
		}, want: ErrLayout},
		{name: "hardlinked evidence", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			if err := os.Link(filepath.Join(dir, proof, fixtureEvidenceArchive), filepath.Join(filepath.Dir(dir), "alias")); err != nil {
				t.Fatal(err)
			}
		}, want: os.ErrPermission},
		{name: "hardlinked payload", change: func(t *testing.T, dir string, _ *PreparedPolicy) {
			if err := os.Link(filepath.Join(dir, "demo"), filepath.Join(filepath.Dir(dir), "alias")); err != nil {
				t.Fatal(err)
			}
		}, want: os.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			executable := testfixture.SyntheticPreparedExecutable()
			if tc.badMachO {
				executable = testfixture.EditMachOWord(40, 2)(executable)
			}
			policy, evidence := evidenceFixture(t, executable)
			name := policy.Tag
			dir := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Join(dir, fixtureEvidenceDir), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "demo"), executable, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("synthetic notice"), 0600); err != nil {
				t.Fatal(err)
			}
			for name, data := range evidence {
				if err := os.WriteFile(filepath.Join(dir, proof, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.change != nil {
				tc.change(t, dir, &policy)
			}
			if policy.Tag != name {
				// Simulate replay in the directory for the requested tag.
				target := filepath.Join(root, "between-tags")
				if err := os.Rename(dir, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(target, filepath.Join(root, policy.Tag)); err != nil {
					t.Fatal(err)
				}
			}
			before := testfixture.SnapshotTree(t, root)
			parent, err := os.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := parent.Close(); err != nil {
					t.Fatal(err)
				}
			})
			if err := ReauthorizeVersion(t.Context(), parent, policy, evidenceTestErrors); !errors.Is(err, tc.want) {
				t.Errorf("reauthorization = %v; want %v", err, tc.want)
			}
			if after := testfixture.SnapshotTree(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("reauthorization modified the fixture")
			}
		})
	}
}
