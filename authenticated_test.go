package skeleupdate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"

	acquisition "github.com/pablobernardo/skeleupdate/internal/download"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestAuthenticatedPlatformGuard(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	want := context.Canceled
	if runtime.GOOS == "windows" {
		want = errors.ErrUnsupported
	}
	got, err := DownloadAuthenticated(ctx, AuthenticatedDownloadConfig{})
	if got != (AuthenticatedArtifact{}) || !errors.Is(err, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestAuthenticatedDownload(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile("internal/authenticity/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	key := strings.Split(read("test.pub"), "\n")[1]
	sums, modern := read("SHA256SUMS"), read("modern")
	full := strings.Replace(modern, "untrusted comment: ", "untrusted comment: "+strings.Repeat("x", 4096-len(modern)), 1)
	for _, tc := range []struct {
		name                   string
		change                 func(*AuthenticatedDownloadConfig)
		sig, manifest, archive string
		wantErr                error
		requests               string
	}{
		{"official", nil, modern, sums, "demo", nil, "MSCA"},
		{"limit", nil, full, sums, "demo", nil, "MSCA"},
		{"undeclared extra byte", nil, full + "x", sums, "demo", ErrDownloadTooLarge, "MS"},
		{"missing", nil, "", sums, "demo", ErrAssetNotFound, "M"},
		{"legacy", nil, read("legacy"), sums, "demo", ErrAuthentication, "MSC"},
		{"other key", func(c *AuthenticatedDownloadConfig) {
			c.PublicKey = "RWRXzoMI2e7RFmMaW+oszz14WSSYLYgdmm2KXr3TLrqm118gkeGa8t3Z"
		}, modern, sums, "demo", ErrAuthentication, "MSC"},
		{"other product", func(c *AuthenticatedDownloadConfig) { c.Product = "other" }, modern, sums, "demo", ErrAuthentication, "MSC"},
		{"other repository", func(c *AuthenticatedDownloadConfig) { c.Repository = "Tools" }, modern, sums, "demo", ErrAuthentication, "MSC"},
		{"other owner", func(c *AuthenticatedDownloadConfig) { c.Owner = "someone" }, modern, sums, "demo", ErrAuthentication, "MSC"},
		{"different tag spelling", func(c *AuthenticatedDownloadConfig) { c.Tag = "1.2.3" }, modern, sums, "demo", ErrAuthentication, "MSC"},
		{"other version", func(c *AuthenticatedDownloadConfig) { c.Tag = "v1.2.4" }, modern, sums, "demo", ErrAuthentication, "MSC"},
		{"invalid product", func(c *AuthenticatedDownloadConfig) { c.Product = "demo extra" }, modern, sums, "demo", ErrInvalidConfig, ""},
		{"no key", func(c *AuthenticatedDownloadConfig) { c.PublicKey = "" }, modern, sums, "demo", ErrInvalidConfig, ""},
		{"unsigned name", func(c *AuthenticatedDownloadConfig) { c.AssetName = "other" }, modern, sums, "demo", ErrChecksumNotFound, "MSC"},
		{"replaced pair", nil, modern, fmt.Sprintf("%x  archive.tar.gz\n", sha256.Sum256([]byte("fake"))), "fake", ErrAuthentication, "MSC"},
		{"replaced artifact", nil, modern, sums, "fake", ErrChecksumMismatch, "MSCA"},
		{"canceled", nil, modern, sums, "demo", context.Canceled, "MS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := AuthenticatedDownloadConfig{DownloadConfig: DownloadConfig{Owner: "example", Repository: "tools", Tag: "v1.2.3", AssetName: "archive.tar.gz"}, Product: "demo", PublicKey: key}
			if tc.change != nil {
				tc.change(&cfg)
			}
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var requests string
			transport := testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
				base := "https://api.github.com/repos/" + cfg.Owner + "/" + cfg.Repository + "/releases/"
				var body string
				switch req.URL.String() {
				case base + "tags/" + cfg.Tag:
					requests += "M"
					signature := ""
					if tc.sig != "" {
						signature = fmt.Sprintf(`,{"name":"SHA256SUMS.minisig","id":3,"state":"uploaded","size":%d}`, min(len(tc.sig), 4096))
					}
					body = fmt.Sprintf(`{"id":1,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"id":1,"state":"uploaded","name":%q,"size":4},{"id":2,"state":"uploaded","name":"SHA256SUMS","size":%d}%s]}`, cfg.Tag, cfg.AssetName, len(tc.manifest), signature)
				case base + "assets/3":
					requests += "S"
					body = tc.sig
					if tc.wantErr == context.Canceled {
						cancel()
					}
				case base + "assets/2":
					requests += "C"
					body = tc.manifest
				case base + "assets/1":
					requests += "A"
					body = tc.archive
				default:
					t.Fatalf("unexpected request: %s", req.URL)
				}
				return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			trust := acquisition.Trust{Product: cfg.Product, PublicKey: cfg.PublicKey}
			var proof, wantProof [2]string
			keep := func(manifest, signature string) { proof = [2]string{manifest, signature} }
			switch tc.name {
			case "official", "unsigned name", "replaced artifact":
				trust.KeepEvidence = keep
				wantProof = [2]string{tc.manifest, tc.sig}
			case "replaced pair":
				trust.KeepEvidence = keep
			}
			got, err := downloadAuthenticated(ctx, cfg.DownloadConfig, trust, transport, dir)
			if proof != wantProof {
				t.Errorf("evidence was not recorded at authentication: got present %v, want exact bytes (present %v)", proof != ([2]string{}), wantProof != ([2]string{}))
			}
			if !errors.Is(err, tc.wantErr) || requests != tc.requests {
				t.Fatalf("err=%v requests=%s", err, requests)
			}
			if err != nil {
				if got != (AuthenticatedArtifact{}) {
					t.Fatal("partial result")
				}
			} else {
				file := got.Artifact()
				data, err := os.ReadFile(file.Path)
				if err != nil || string(data) != "demo" || file.SHA256 != sums[:64] || file.Size != 4 {
					t.Fatalf("file=%+v err=%v", file, err)
				}
				if err := os.Remove(file.Path); err != nil {
					t.Fatal(err)
				}
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("temporary entries=%v err=%v", entries, err)
			}
		})
	}
}
