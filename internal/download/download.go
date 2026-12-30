// Package download acquires exact GitHub release assets as verified temporary files.
package download

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
)

const defaultMaxDownload = 128 << 20

// Artifact describes the file transferred to the caller on success.
type Artifact struct {
	Path   string
	Size   int64
	SHA256 string
}

// Fetch acquires an artifact under a single deadline. Nil trust selects a
// checksum-only download; non-nil trust requires an authenticated manifest.
func Fetch(ctx context.Context, owner, repo, tag, name string, maxBytes int64, transport http.RoundTripper, dir string, trust *Trust, errs Errors) (Artifact, error) {
	return fetch(ctx, owner, repo, tag, name, maxBytes, transport, trust, errs, func() (string, error) { return protectedTempDir(dir) }, os.CreateTemp)
}

func fetch(ctx context.Context, owner, repo, tag, name string, maxBytes int64, transport http.RoundTripper, trust *Trust, errs Errors, resolveDir func() (string, error), createFile func(string, string) (*os.File, error)) (result Artifact, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return result, err
	}
	if maxBytes < 0 || !release.ValidAssetBasename(name) {
		return result, *errs.InvalidConfig
	}
	if maxBytes == 0 {
		maxBytes = defaultMaxDownload
	}

	standard, ok := transport.(*http.Transport)
	if transport == nil {
		standard, ok = http.DefaultTransport.(*http.Transport)
		if !ok {
			return result, errors.New("skeleupdate: Download requires http.DefaultTransport to be a *http.Transport")
		}
	}
	if ok {
		if standard == nil {
			return result, errors.New("skeleupdate: nil HTTP transport")
		}
		// net/http can replay a GET on a reused connection or over HTTP/2.
		// Apply the no-retry policy only to this operation's transport.
		singleAttempt := standard.Clone()
		singleAttempt.DisableKeepAlives = true
		singleAttempt.Protocols = new(http.Protocols)
		singleAttempt.Protocols.SetHTTP1(true)
		singleAttempt.TLSNextProto = nil
		if singleAttempt.TLSClientConfig != nil {
			singleAttempt.TLSClientConfig.NextProtos = []string{"http/1.1"}
		}
		transport = singleAttempt
	}

	client := github.NewAssetClient(transport, *errs.RateLimited)
	artifact, sums, err := lookupManifest(ctx, client, owner, repo, tag, name, trust, errs)
	if err != nil {
		return result, err
	}
	expected, err := ParseChecksums(string(sums), name, errs)
	if err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	file, err := waitForTempArtifact(ctx, resolveDir, createFile)
	if err != nil {
		return result, err
	}
	defer func() {
		err = finishTempArtifact(ctx, file, err)
		if err != nil {
			result = Artifact{}
		}
	}()

	hash := sha256.New()
	size, err := client.Copy(ctx, owner, repo, artifact, io.MultiWriter(file, hash), maxBytes)
	digest := hash.Sum(nil)
	if err != nil {
		err = errs.classify(err)
	} else if !bytes.Equal(digest, expected[:]) {
		err = *errs.ChecksumMismatch
	}
	if err != nil {
		return result, err
	}
	return Artifact{Path: file.Name(), Size: size, SHA256: hex.EncodeToString(digest)}, nil
}
