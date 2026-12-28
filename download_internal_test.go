package skeleupdate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const (
	downloadTag  = "2.0.0+original"
	archiveName  = "example_" + downloadTag + ".tar.gz"
	archiveBytes = "fixture bytes"
	assetBase    = "https://api.github.com/repos/example/project/releases/"
)

type downloadTransport func(*http.Request) (*http.Response, error)

func (f downloadTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type fixtureBody struct {
	io.Reader
	closed   bool
	closeErr error
}

func (b *fixtureBody) Close() error { b.closed = true; return b.closeErr }

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestDownloadPlatformGuard(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // No network access even if the platform guard regresses.
	want := context.Canceled
	if runtime.GOOS == "windows" {
		want = errors.ErrUnsupported
	}
	got, err := Download(ctx, DownloadConfig{Owner: "example", Repository: "project", Tag: downloadTag, AssetName: archiveName})
	if got != (DownloadedArtifact{}) || !errors.Is(err, want) {
		t.Fatalf("Download = %+v, %v; want zero result and %v", got, err, want)
	}
}

func TestDownloadFixtures(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(archiveBytes)))
	manifest := digest + "  " + archiveName + "\n"
	const checksumLimit = 64 << 10
	fullManifest := manifest
	for len(fullManifest) < checksumLimit {
		prefix := fmt.Sprintf("%s  other-%d-", digest, len(fullManifest))
		length := min(4096, checksumLimit-len(fullManifest))
		fullManifest += prefix + strings.Repeat("a", length-len(prefix)-1) + "\n"
	}

	for _, tc := range []struct {
		name       string
		modify     func(*downloadFixture)
		want       error
		also       error
		requests   int
		anyFailure bool
	}{
		{name: "verified bytes at explicit limit", modify: func(f *downloadFixture) { f.cfg.MaxBytes = int64(len(archiveBytes)) }, requests: 3},
		{name: "sticky shared directory", modify: func(f *downloadFixture) { f.dirMode = os.ModeSticky | 0777 }, requests: 3},
		{name: "non-sticky group-writable directory", modify: func(f *downloadFixture) { f.dirMode = 0770 }, want: os.ErrPermission, requests: 2},
		{name: "non-sticky other-writable directory", modify: func(f *downloadFixture) { f.dirMode = 0707 }, want: os.ErrPermission, requests: 2},
		{name: "non-sticky group-writable ancestor", modify: func(f *downloadFixture) { f.parentMode = 0770 }, want: os.ErrPermission, requests: 2},
		{name: "replaced artifact path", modify: func(f *downloadFixture) { f.replace = true }, anyFailure: true, requests: 3},
		{name: "valid manifest at 64 KiB and earlier deadline", modify: func(f *downloadFixture) {
			f.manifest, f.manifestSize, f.early = fullManifest, checksumLimit, true
		}, requests: 3},
		{name: "missing release", modify: func(f *downloadFixture) { f.metadataStatus = http.StatusNotFound }, want: ErrReleaseNotFound, requests: 1},
		{name: "rate limited", modify: func(f *downloadFixture) { f.metadataStatus = http.StatusTooManyRequests }, want: ErrRateLimited, requests: 1},
		{name: "missing artifact", modify: func(f *downloadFixture) { f.artifactCount = 0 }, want: ErrAssetNotFound, requests: 1},
		{name: "ambiguous artifact", modify: func(f *downloadFixture) { f.artifactCount = 2 }, want: ErrAmbiguousAsset, requests: 1},
		{name: "missing checksum asset", modify: func(f *downloadFixture) { f.checksumCount = 0 }, want: ErrChecksumNotFound, also: ErrAssetNotFound, requests: 1},
		{name: "ambiguous checksum asset", modify: func(f *downloadFixture) { f.checksumCount = 2 }, want: ErrAmbiguousChecksum, also: ErrAmbiguousAsset, requests: 1},
		{name: "checksum metadata exceeds limit", modify: func(f *downloadFixture) { f.manifestSize = checksumLimit + 1 }, want: ErrDownloadTooLarge, requests: 1},
		{name: "checksum body exceeds limit", modify: func(f *downloadFixture) {
			f.manifest, f.manifestSize = fullManifest+"a", checksumLimit
		}, want: ErrDownloadTooLarge, requests: 2},
		{name: "checksum body truncated", modify: func(f *downloadFixture) { f.manifestSize++ }, want: ErrIncompleteDownload, also: io.ErrUnexpectedEOF, requests: 2},
		{name: "no checksum record", modify: func(f *downloadFixture) { f.setManifest(fixtureLine) }, want: ErrChecksumNotFound, requests: 2},
		{name: "invalid checksum record", modify: func(f *downloadFixture) { f.setManifest(manifest + "bad record") }, want: ErrInvalidChecksum, requests: 2},
		{name: "duplicate checksum record", modify: func(f *downloadFixture) { f.setManifest(manifest + manifest) }, want: ErrAmbiguousChecksum, requests: 2},
		{name: "digest mismatch", modify: func(f *downloadFixture) { f.setManifest(fixtureDigest + "  " + archiveName) }, want: ErrChecksumMismatch, requests: 3},
		{name: "artifact exceeds default limit", modify: func(f *downloadFixture) { f.archiveSize = 128<<20 + 1 }, want: ErrDownloadTooLarge, requests: 2},
		{name: "artifact exceeds explicit limit", modify: func(f *downloadFixture) { f.cfg.MaxBytes = int64(len(archiveBytes) - 1) }, want: ErrDownloadTooLarge, requests: 2},
		{name: "advertised artifact excess", modify: func(f *downloadFixture) { f.contentLength = f.archiveSize + 1 }, want: ErrDownloadTooLarge, requests: 3},
		{name: "unknown length artifact excess", modify: func(f *downloadFixture) { f.archive = strings.NewReader(archiveBytes + "a") }, want: ErrDownloadTooLarge, requests: 3},
		{name: "unknown length artifact short", modify: func(f *downloadFixture) { f.archive = strings.NewReader(archiveBytes[:3]) }, want: ErrIncompleteDownload, also: io.ErrUnexpectedEOF, requests: 3},
		{name: "truncation during cancellation", modify: func(f *downloadFixture) {
			f.archive = readerFunc(func(p []byte) (int, error) {
				f.cancel()
				return copy(p, archiveBytes[:3]), io.ErrUnexpectedEOF
			})
		}, want: ErrIncompleteDownload, also: context.Canceled, requests: 3},
		{name: "cleanup failure preserves truncation cause", modify: func(f *downloadFixture) {
			f.unlink = true
			f.archive = strings.NewReader(archiveBytes[:3])
		}, want: ErrIncompleteDownload, also: os.ErrNotExist, requests: 3},
		{name: "cancellation at response close", modify: func(f *downloadFixture) { f.cancelOnClose = true }, want: context.Canceled, requests: 3},
		{name: "response close error", modify: func(f *downloadFixture) { f.closeErr = errors.New("fixture close failure") }, anyFailure: true, requests: 3},
		{name: "temporary file creation fails", modify: func(f *downloadFixture) { f.dir = filepath.Join(f.dir, "absent") }, want: os.ErrNotExist, requests: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(parent, "artifacts")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			existing := filepath.Join(dir, archiveName)
			if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			f := downloadFixture{
				cfg: DownloadConfig{Owner: "example", Repository: "project", Tag: downloadTag, AssetName: archiveName},
				dir: dir, metadataStatus: http.StatusOK, artifactCount: 1, checksumCount: 1,
				archive: strings.NewReader(archiveBytes), archiveSize: int64(len(archiveBytes)), contentLength: -1,
			}
			f.setManifest(manifest)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.cancel = cancel
			if tc.modify != nil {
				tc.modify(&f)
			}
			if runtime.GOOS == "windows" && (f.unlink || f.replace || f.dirMode != 0 || f.parentMode != 0) {
				t.Skip("fixture requires Unix permissions or unlinking an open file")
			}
			for path, mode := range map[string]os.FileMode{dir: f.dirMode, parent: f.parentMode} {
				if mode != 0 {
					if err := os.Chmod(path, mode); err != nil {
						t.Fatal(err)
					}
				}
			}
			start := time.Now()
			var deadline time.Time
			if f.early {
				deadline = start.Add(time.Minute)
				var stop context.CancelFunc
				ctx, stop = context.WithDeadline(ctx, deadline)
				defer stop()
			}
			got, err := download(ctx, f.cfg, downloadTransport(func(req *http.Request) (*http.Response, error) {
				d, ok := req.Context().Deadline()
				if !ok || f.early && !deadline.Equal(d) || !f.early && (d.Before(start.Add(2*time.Minute)) || d.After(time.Now().Add(2*time.Minute))) {
					t.Errorf("unexpected deadline: %v (present %v)", d, ok)
				}
				if deadline.IsZero() {
					deadline = d
				} else if !deadline.Equal(d) {
					t.Errorf("deadline changed between requests: %v != %v", d, deadline)
				}
				return f.respond(t, req), nil
			}), f.dir)
			if len(f.bodies) != tc.requests {
				t.Errorf("requests = %d; want %d", len(f.bodies), tc.requests)
			}
			for _, b := range f.bodies {
				if !b.closed {
					t.Error("response still open")
				}
			}
			if data, readErr := os.ReadFile(existing); readErr != nil || string(data) != "keep" {
				t.Fatalf("existing file changed: %q, %v", data, readErr)
			}
			entries, listErr := os.ReadDir(dir)
			if listErr != nil {
				t.Fatal(listErr)
			}
			if tc.want != nil || tc.anyFailure {
				wantFiles := 1
				if f.replace {
					wantFiles++
					if data, err := os.ReadFile(f.replacement); err != nil || string(data) != "replacement" {
						t.Fatalf("replacement file changed: %q, %v", data, err)
					}
				}
				if got != (DownloadedArtifact{}) || err == nil || tc.want != nil && !errors.Is(err, tc.want) || tc.also != nil && !errors.Is(err, tc.also) || len(entries) != wantFiles {
					t.Fatalf("Download = %+v, %v, %d files; want zero, %v / %v and no temporary files", got, err, len(entries), tc.want, tc.also)
				}
				return
			}
			if err != nil || got.Size != int64(len(archiveBytes)) || got.SHA256 != digest || filepath.Dir(got.Path) != dir || got.Path == existing || len(entries) != 2 {
				t.Fatalf("Download = %+v, %v, %d files; expected one new verified temporary file", got, err, len(entries))
			}
			if data, err := os.ReadFile(got.Path); err != nil || string(data) != archiveBytes {
				t.Fatalf("archive = %q, %v", data, err)
			}
			if err := os.Remove(got.Path); err != nil {
				t.Fatalf("caller could not remove artifact: %v", err)
			}
		})
	}
}

func TestDownloadDeadlineDuringTempSetup(t *testing.T) {
	for _, stage := range []string{"validation", "creation", "replacement"} {
		t.Run(stage, func(t *testing.T) {
			if stage == "replacement" && runtime.GOOS == "windows" {
				t.Skip("fixture requires unlinking an open file")
			}
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				f := downloadFixture{
					cfg: DownloadConfig{Owner: "example", Repository: "project", Tag: downloadTag, AssetName: archiveName},
					dir: dir, metadataStatus: http.StatusOK, artifactCount: 1, checksumCount: 1, archiveSize: int64(len(archiveBytes)),
				}
				f.setManifest(fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(archiveBytes)), archiveName))
				transport := downloadTransport(func(req *http.Request) (*http.Response, error) {
					return f.respond(t, req), nil
				})
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				release := make(chan struct{})
				var entered, finished bool
				pause := func() { entered = true; <-release }
				var file *os.File
				var got DownloadedArtifact
				var err error
				go func() {
					got, err = downloadWithTempSetup(ctx, f.cfg, lookupManifest, transport, func() (string, error) {
						if stage == "validation" {
							pause()
						}
						return protectedTempDir(dir)
					}, func(dir, pattern string) (*os.File, error) {
						var createErr error
						file, createErr = os.CreateTemp(dir, pattern)
						if stage != "validation" {
							pause()
						}
						return file, createErr
					})
					finished = true
				}()
				time.Sleep(2 * time.Second) // Virtual time; setup is still blocked.
				synctest.Wait()
				if !entered || !finished {
					t.Errorf("after deadline: setup blocked = %v, Download returned = %v; want both true", entered, finished)
				}
				if stage == "replacement" && file != nil {
					if err := os.Remove(file.Name()); err != nil {
						t.Error(err)
					} else if err := os.WriteFile(file.Name(), []byte("replacement"), 0600); err != nil {
						t.Error(err)
					}
				}
				close(release)
				synctest.Wait()
				if got != (DownloadedArtifact{}) || !errors.Is(err, context.DeadlineExceeded) || len(f.bodies) != 2 || !f.bodies[0].closed || !f.bodies[1].closed {
					t.Errorf("Download = %+v, %v; responses = %+v; want zero result, deadline exceeded, and two closed responses", got, err, f.bodies)
				}
				if stage == "validation" && file != nil || stage != "validation" && file == nil {
					t.Errorf("unexpected creation result: %v", file)
				}
				if file != nil {
					if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
						t.Errorf("late file was not closed: %v", err)
					}
				}
				if stage == "replacement" && file != nil {
					if data, err := os.ReadFile(file.Name()); err != nil || string(data) != "replacement" {
						t.Fatalf("replacement file changed: %q, %v", data, err)
					}
				} else if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
					t.Fatalf("temporary entries = %v, %v; want none", entries, err)
				}
			})
		})
	}
}

type downloadFixture struct {
	cfg                                      DownloadConfig
	dir, manifest                            string
	manifestSize, archiveSize, contentLength int64
	metadataStatus                           int
	artifactCount, checksumCount             int
	early, cancelOnClose, unlink, replace    bool
	dirMode, parentMode                      os.FileMode
	replacement                              string
	archive                                  io.Reader
	closeErr                                 error
	cancel                                   context.CancelFunc
	bodies                                   []*fixtureBody
}

func (f *downloadFixture) setManifest(text string) {
	f.manifest, f.manifestSize = text, int64(len(text))
}

func (f *downloadFixture) respond(t *testing.T, req *http.Request) *http.Response {
	t.Helper()
	b := &fixtureBody{}
	status, length := http.StatusOK, int64(-1)
	var endpoint, accept string
	switch len(f.bodies) {
	case 0:
		endpoint, accept, status = "tags/"+downloadTag, "application/vnd.github+json", f.metadataStatus
		var assets []string
		for range f.artifactCount {
			assets = append(assets, fmt.Sprintf(`{"name":%q,"state":"uploaded","id":11,"size":%d}`, archiveName, f.archiveSize))
		}
		for range f.checksumCount {
			assets = append(assets, fmt.Sprintf(`{"name":"SHA256SUMS","state":"uploaded","id":12,"size":%d}`, f.manifestSize))
		}
		b.Reader = strings.NewReader(fmt.Sprintf(`{"id":1,"tag_name":%q,"draft":false,"prerelease":false,"assets":[%s]}`, downloadTag, strings.Join(assets, ",")))
	case 1:
		endpoint, accept, b.Reader = "assets/12", "application/octet-stream", strings.NewReader(f.manifest)
	case 2:
		endpoint, accept, length, b.Reader, b.closeErr = "assets/11", "application/octet-stream", f.contentLength, f.archive, f.closeErr
		f.checkTemporaryFile(t)
	default:
		t.Fatalf("unexpected extra request: %s", req.URL)
	}
	if req.Method != http.MethodGet || req.URL.String() != assetBase+endpoint || req.Header.Get("Accept") != accept {
		t.Errorf("unexpected request: %s %s (Accept %q)", req.Method, req.URL, req.Header.Get("Accept"))
	}
	f.bodies = append(f.bodies, b)
	resp := &http.Response{StatusCode: status, ContentLength: length, Body: b}
	if len(f.bodies) == 3 && f.cancelOnClose {
		resp.Body = cancelOnClose{b, f.cancel}
	}
	return resp
}

func (f *downloadFixture) checkTemporaryFile(t *testing.T) {
	t.Helper()
	files, err := os.ReadDir(f.dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("expected private temporary file during streaming, got %v, %v", files, err)
	}
	for _, file := range files {
		if file.Name() == archiveName {
			continue
		}
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
			t.Fatalf("temporary file is not private: %v, %v", info, err)
		}
		// Simulate the temporary path disappearing before Download's cleanup.
		if f.unlink || f.replace {
			path := filepath.Join(f.dir, file.Name())
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if f.replace {
				f.replacement = path
				if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

type cancelOnClose struct {
	*fixtureBody
	cancel context.CancelFunc
}

func (b cancelOnClose) Close() error {
	b.cancel()
	return b.fixtureBody.Close()
}

func TestDownloadRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(*DownloadConfig)
		cause  error
	}{
		{"negative limit", func(c *DownloadConfig) { c.MaxBytes = -1 }, ErrInvalidConfig},
		{"invalid owner", func(c *DownloadConfig) { c.Owner = ".." }, ErrInvalidConfig},
		{"invalid repository", func(c *DownloadConfig) { c.Repository = "other/project" }, ErrInvalidConfig},
		{"missing tag", func(c *DownloadConfig) { c.Tag = "" }, ErrInvalidConfig},
		{"partial tag", func(c *DownloadConfig) { c.Tag = "v2.0" }, ErrInvalidConfig},
		{"prerelease tag", func(c *DownloadConfig) { c.Tag = "v2.0.0-rc.1" }, ErrInvalidConfig},
		{"missing asset name", func(c *DownloadConfig) { c.AssetName = "" }, ErrInvalidConfig},
		{"reserved checksum name", func(c *DownloadConfig) { c.AssetName = "SHA256SUMS" }, ErrInvalidConfig},
		{"unsafe asset name", func(c *DownloadConfig) { c.AssetName = "../archive" }, ErrInvalidConfig},
		{"already canceled", nil, context.Canceled},
		{"expired deadline", nil, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			cfg := DownloadConfig{Owner: "example", Repository: "project", Tag: downloadTag, AssetName: archiveName}
			switch tc.cause {
			case context.Canceled:
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = canceled
			case context.DeadlineExceeded:
				expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Minute))
				defer cancel()
				ctx = expired
			default:
				tc.modify(&cfg)
			}
			dir := t.TempDir()
			got, err := download(ctx, cfg, downloadTransport(func(*http.Request) (*http.Response, error) {
				t.Fatal("invalid input made a request")
				return nil, nil
			}), dir)
			entries, listErr := os.ReadDir(dir)
			if got != (DownloadedArtifact{}) || !errors.Is(err, tc.cause) || listErr != nil || len(entries) != 0 {
				t.Fatalf("Download = %+v, %v; files = %v, %v; want zero, %v, no files", got, err, entries, listErr, tc.cause)
			}
		})
	}
}

func TestDownloadDoesNotReplayManifestRequest(t *testing.T) {
	manifest := fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(archiveBytes)), archiveName)
	var lookups, manifests, artifacts atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/project/releases/tags/" + downloadTag:
			lookups.Add(1)
			fmt.Fprintf(w, `{"id":1,"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"name":%q,"state":"uploaded","id":11,"size":%d},{"name":"SHA256SUMS","state":"uploaded","id":12,"size":%d}]}`, downloadTag, archiveName, len(archiveBytes), len(manifest))
		case "/repos/example/project/releases/assets/12":
			if manifests.Add(1) == 1 {
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Errorf("cannot interrupt first manifest response: %v", err)
					return
				}
				if err := conn.Close(); err != nil {
					t.Errorf("close interrupted connection: %v", err)
				}
				return
			}
			fmt.Fprint(w, manifest)
		case "/repos/example/project/releases/assets/11":
			artifacts.Add(1)
			fmt.Fprint(w, archiveBytes)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	transport := cloneLoopbackTransport(t, srv)
	dir := t.TempDir()
	cfg := DownloadConfig{Owner: "example", Repository: "project", Tag: downloadTag, AssetName: archiveName}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := download(ctx, cfg, transport, dir)
	entries, listErr := os.ReadDir(dir)
	if got != (DownloadedArtifact{}) || err == nil || lookups.Load() != 1 || manifests.Load() != 1 || artifacts.Load() != 0 || listErr != nil || len(entries) != 0 {
		t.Fatalf("Download = %+v, %v; lookups = %d, manifests = %d, artifacts = %d; temp entries = %v, %v; want zero result, an error, 1 lookup, 1 manifest, 0 artifacts and no files", got, err, lookups.Load(), manifests.Load(), artifacts.Load(), entries, listErr)
	}
}

func TestDownloadUsesHTTP1WithHTTP2EnabledTransport(t *testing.T) {
	var protocol, requests, proxyLookups atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		protocol.Store(int32(r.ProtoMajor))
		requests.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	transport := cloneLoopbackTransport(t, srv)
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	transport.Protocols.SetHTTP2(true)
	transport.TLSClientConfig.NextProtos = []string{"h2", "http/1.1"}
	transport.Proxy = func(*http.Request) (*url.URL, error) {
		proxyLookups.Add(1)
		return nil, nil
	}
	cfg := DownloadConfig{Owner: "example", Repository: "project", Tag: downloadTag, AssetName: archiveName}
	got, err := download(t.Context(), cfg, transport, t.TempDir())
	if got != (DownloadedArtifact{}) || !errors.Is(err, ErrRateLimited) || protocol.Load() != 1 || requests.Load() != 1 || proxyLookups.Load() != 1 {
		t.Fatalf("Download = %+v, %v; HTTP version = %d, requests = %d, proxy lookups = %d; want zero result, rate limit, HTTP/1, one request and one proxy lookup", got, err, protocol.Load(), requests.Load(), proxyLookups.Load())
	}
	protos := transport.TLSClientConfig.NextProtos
	if transport.DisableKeepAlives || !transport.Protocols.HTTP2() || len(protos) != 2 || protos[0] != "h2" || protos[1] != "http/1.1" {
		t.Fatal("Download changed the input transport")
	}
}

func cloneLoopbackTransport(t *testing.T, srv *httptest.Server) *http.Transport {
	t.Helper()
	transport := srv.Client().Transport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	// Keep the server certificate trusted and dial only the loopback listener.
	addr := srv.Listener.Addr().(*net.TCPAddr)
	transport.TLSClientConfig.ServerName = addr.IP.String()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "api.github.com:443" {
			return nil, fmt.Errorf("unexpected dial: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr.String())
	}
	return transport
}

func TestCheckPreservesOriginalTag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `[{"id":1,"tag_name":%q,"assets":[{"name":%q,"state":"uploaded"}],"draft":false,"prerelease":false}]`, downloadTag, archiveName)
	}))
	defer srv.Close()
	var selected string
	got, err := check(t.Context(), Config{Owner: "example", Repository: "project", CurrentVersion: "1.0.0", AssetName: func(tag string) string {
		selected = tag
		return "example_" + tag + ".tar.gz"
	}}, srv.URL)
	want := Result{CurrentVersion: "1.0.0", LatestVersion: downloadTag, Status: UpdateAvailable, AssetName: archiveName}
	if err != nil || got != want || selected != downloadTag {
		t.Fatalf("Check = %+v, %v, selector called with %q; want %+v", got, err, selected, want)
	}
}
