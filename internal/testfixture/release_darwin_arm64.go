package testfixture

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"aead.dev/minisign"
)

// AddSignedRelease adds one synthetic demo release to the endpoint bodies.
// Index is zero-based: release and asset IDs follow the caller's tag order.
// The caller owns the signing key and can reuse it across releases.
func AddSignedRelease(t *testing.T, bodies map[string][]byte, private minisign.PrivateKey, index int, tag, asset, executableName, defect string) {
	t.Helper()
	executable := SyntheticPreparedExecutable()
	if defect == "incompatible Mach-O" {
		executable = EditMachOWord(4, 0x01000007)(executable) // CPU_TYPE_X86_64
	}
	entries := SkeleFooEntries()[:2]
	entries[0].Header.Name, entries[0].Body = executableName, string(executable)+tag
	if defect == "oversized decompressed archive" {
		entries[0].Body += strings.Repeat("a", 32<<20)
	}
	entries[1].Header.Name, entries[1].Body = "LICENSE", "synthetic notice for "+tag
	archive := PreparedGzip(t, PreparedTar(t, entries))
	signedName := asset
	if defect == "wrong asset with same digest" {
		signedName = "other_" + asset
	}
	manifest := fmt.Sprintf("%x  %s", sha256.Sum256(archive), signedName)
	reader := minisign.NewReader(strings.NewReader(manifest))
	_, err := io.Copy(io.Discard, reader)
	if err != nil {
		t.Fatal(err)
	}
	signature := reader.SignWithComments(private, "skeleupdate-v1 github.com/example/tools demo "+tag, "synthetic fixture")
	base := 3*index + 1
	bodies["tags/"+tag] = fmt.Appendf(nil, `{"id":%d,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"id":%d,"state":"uploaded","name":%q,"size":%d},{"id":%d,"state":"uploaded","name":"SHA256SUMS","size":%d},{"id":%d,"state":"uploaded","name":"SHA256SUMS.minisig","size":%d}]}`,
		index+1, tag, base, asset, len(archive), base+1, len(manifest), base+2, len(signature))
	for j, body := range [][]byte{archive, []byte(manifest), signature} {
		bodies[fmt.Sprintf("assets/%d", base+j)] = body
	}
}

// SignedInstallReleases provides single-release transports signed by one fixture key.
func SignedInstallReleases(t *testing.T, executable string) (string, func(tag, asset string) http.RoundTripper) {
	t.Helper()
	public, private, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return public.String(), func(tag, asset string) http.RoundTripper {
		t.Helper()
		responses := make(map[string][]byte)
		AddSignedRelease(t, responses, private, 0, tag, asset, executable, "")
		return InstallReleaseTransport(t, responses)
	}
}

// BoundRecordBytes spells out the on-disk contract independently of the codec.
func BoundRecordBytes(product, home, launcher, executable, active, previous, pending string) string {
	quote := func(s string) string {
		data, _ := json.Marshal(s) // Strings are always encodable.
		return string(data)
	}
	data := fmt.Sprintf(`{"schema":2,"product":%s,"home":%s,"launcher":%s,"executable":%s,"active":%s`,
		quote(product), quote(home), quote(launcher), quote(executable), quote(active))
	if previous != "" {
		data += `,"previous":` + quote(previous)
	}
	if pending != "" {
		data += `,"pending":` + quote(pending)
	}
	return data + "}"
}

// InstallAssetName names the demo archive in the synthetic release.
func InstallAssetName(tag, platform string) string {
	return "demo_" + tag + "_" + platform + ".tar.gz"
}

// InstallReleaseTransport serves synthetic release bodies without dialing.
func InstallReleaseTransport(t *testing.T, responses map[string][]byte) http.RoundTripper {
	t.Helper()
	return RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		const base = "https://api.github.com/repos/example/tools/releases/"
		endpoint, ok := strings.CutPrefix(req.URL.String(), base)
		body, exists := responses[endpoint]
		if !ok || !exists {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
}
