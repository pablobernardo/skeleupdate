package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type assetTransportFunc func(*http.Request) (*http.Response, error)

func (f assetTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type assetFixtureBody struct {
	io.Reader
	closed   bool
	closeErr error
}

func (b *assetFixtureBody) Close() error { b.closed = true; return b.closeErr }

type assetReadError struct {
	payload    string
	err        error
	beforeRead func()
}

func (r assetReadError) Read(p []byte) (int, error) {
	if r.beforeRead != nil {
		r.beforeRead()
	}
	return copy(p, r.payload), r.err
}

const (
	fixtureRepo = "https://api.github.com/repos/example/project/releases/"
	fixtureCDN  = "https://release-assets.githubusercontent.com/"
	assetJSON   = `{"name":"archive","state":"uploaded","id":11,"size":3}`
	sumsJSON    = `{"name":"SHA256SUMS","state":"uploaded","id":12,"size":0}`
	releaseJSON = `{"id":1,"tag_name":"v1.2.3+build","draft":false,"prerelease":false,"assets":[` + assetJSON + `,` + sumsJSON + `]}`
)

func TestSignedLookup(t *testing.T) {
	const sig = `,{"name":"SHA256SUMS.minisig","state":"uploaded","id":13,"size":3}`
	for _, tc := range []struct {
		name, extra, body string
		wantErr           error
	}{
		{"valid", sig, "abc", nil},
		{"absent", "", "", ErrAssetNotFound},
		{"not uploaded", strings.Replace(sig, "uploaded", "new", 1), "", ErrAssetNotFound},
		{"duplicate", sig + sig, "", ErrAmbiguousAsset},
		{"artifact ID", strings.Replace(sig, "13", "11", 1), "", ErrInvalidSignatureAsset},
		{"manifest ID", strings.Replace(sig, "13", "12", 1), "", ErrInvalidSignatureAsset},
		{"oversized manifest", sig, "", ErrAssetTooLarge},
		{"over limit", strings.Replace(sig, `"size":3`, `"size":4097`, 1), "", ErrAssetTooLarge},
		{"truncated", sig, "ab", io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := NewAssetClient(assetTransportFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				body := strings.TrimSuffix(releaseJSON, "]}") + tc.extra + "]}"
				if tc.name == "oversized manifest" {
					body = strings.Replace(body, `"size":0`, `"size":65537`, 1)
				}
				if calls == 1 {
					assertAssetRequest(t, req, fixtureRepo+"tags/v1.2.3+build", "application/vnd.github+json")
				} else {
					assertAssetRequest(t, req, fixtureRepo+"assets/13", "application/octet-stream")
					body = tc.body
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: -1}, nil
			}), nil)
			got, data, err := client.LookupSigned(t.Context(), "example", "project", "v1.2.3+build", "archive")
			wantCalls := 1
			if tc.body != "" {
				wantCalls++
			}
			if !errors.Is(err, tc.wantErr) || calls != wantCalls {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
			if err != nil {
				if got != (ReleaseAssets{}) || data != nil {
					t.Fatal("partial result")
				}
				return
			}
			if got.Artifact.ID != 11 || got.Checksums.ID != 12 || string(data) != tc.body {
				t.Fatalf("got %+v %q", got, data)
			}
		})
	}
}

func TestAssetLookupRejectsInvalidCoordinatesAndTags(t *testing.T) {
	for _, tc := range []struct {
		name, owner, repo, tag string
	}{
		{"empty owner", "", "project", "v1.2.3"},
		{"dot repository", "example", "..", "v1.2.3"},
		{"invalid character", "ex/ample", "project", "v1.2.3"},
		{"shorthand", "example", "project", "v1.2"},
		{"prerelease", "example", "project", "v1.2.3-rc.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewAssetClient(assetTransportFunc(func(req *http.Request) (*http.Response, error) {
				t.Fatalf("unexpected request: %s", req.URL)
				return nil, nil
			}), nil)
			got, err := client.Lookup(t.Context(), tc.owner, tc.repo, tc.tag, "archive")
			if got != (ReleaseAssets{}) || err != ErrInvalidConfig {
				t.Fatalf("Lookup = %+v, %v; want zero result and %v", got, err, ErrInvalidConfig)
			}
		})
	}
}

func TestAssetLookup(t *testing.T) {
	const limit = 2 << 20
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"exact tag and names, with an unuploaded duplicate", strings.Replace(releaseJSON, assetJSON, assetJSON+`,`+strings.Replace(assetJSON, `"uploaded"`, `"new"`, 1), 1), true},
		{"ignore unrelated signatures", strings.Replace(releaseJSON, `]}`, `,{"name":"SHA256SUMS.minisig","state":"uploaded"}]}`, 1), true},
		{"2 MiB", releaseJSON + strings.Repeat(" ", limit-len(releaseJSON)), true},
		{"over 2 MiB", releaseJSON + strings.Repeat(" ", limit+1-len(releaseJSON)), false},
		{"wrong tag", strings.Replace(releaseJSON, "v1.2.3+build", "v1.2.3", 1), false},
		{"draft", strings.Replace(releaseJSON, `"draft":false`, `"draft":true`, 1), false},
		{"prerelease", strings.Replace(releaseJSON, `"prerelease":false`, `"prerelease":true`, 1), false},
		{"unknown draft status", strings.Replace(releaseJSON, `"draft":false,`, "", 1), false},
		{"missing artifact", strings.Replace(releaseJSON, assetJSON+`,`, "", 1), false},
		{"missing checksums", strings.Replace(releaseJSON, `,`+sumsJSON, "", 1), false},
		{"duplicate artifact", strings.Replace(releaseJSON, assetJSON, assetJSON+`,`+assetJSON, 1), false},
		{"duplicate checksums", strings.Replace(releaseJSON, sumsJSON, sumsJSON+`,`+sumsJSON, 1), false},
		{"shared ID", strings.Replace(releaseJSON, `"id":12`, `"id":11`, 1), false},
		{"missing ID", strings.Replace(releaseJSON, `"id":11,`, "", 1), false},
		{"null size", strings.Replace(releaseJSON, `"size":0`, `"size":null`, 1), false},
		{"negative size", strings.Replace(releaseJSON, `"size":3`, `"size":-1`, 1), false},
		{"case mismatch", strings.Replace(releaseJSON, `"SHA256SUMS"`, `"sha256sums"`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &assetFixtureBody{Reader: strings.NewReader(tc.body)}
			calls := 0
			client := NewAssetClient(assetTransportFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				assertAssetRequest(t, req, fixtureRepo+"tags/v1.2.3+build", "application/vnd.github+json")
				return &http.Response{StatusCode: 200, Body: body, ContentLength: -1}, nil
			}), errRateLimited)
			got, err := client.Lookup(t.Context(), "example", "project", "v1.2.3+build", "archive")
			want := ReleaseAssets{}
			if tc.want {
				want = ReleaseAssets{Artifact: ReleaseAsset{ID: 11, Size: 3}, Checksums: ReleaseAsset{ID: 12, Size: 0}}
			}
			if got != want || (err == nil) != tc.want || calls != 1 || !body.closed {
				t.Fatalf("got %+v, %v, %d requests, closed=%v; want %+v, success=%v, one request, closed body", got, err, calls, body.closed, want, tc.want)
			}
		})
	}
}

func TestAssetRateLimitDuringCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	limited := errors.New("rate limited")
	body := &assetFixtureBody{Reader: http.NoBody}
	client := NewAssetClient(assetTransportFunc(func(*http.Request) (*http.Response, error) {
		cancel()
		return &http.Response{StatusCode: http.StatusTooManyRequests, Body: body}, nil
	}), limited)
	var dst strings.Builder
	n, err := client.Copy(ctx, "example", "project", ReleaseAsset{ID: 1, Size: 1}, &dst, 1)
	if n != 0 || dst.Len() != 0 || !body.closed || !errors.Is(err, limited) || !errors.Is(err, context.Canceled) {
		t.Fatalf("Copy = %d, %v; output %q, closed %v", n, err, dst.String(), body.closed)
	}
}

func TestAssetHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		status  int
		header  http.Header
		body    string
		limited bool
	}{
		{302, http.Header{"Location": {fixtureCDN + "?secret=fixture"}}, "", false},
		{404, nil, "private fixture", false},
		{429, nil, "", true},
		{403, http.Header{"X-Ratelimit-Remaining": {"0"}}, "", true},
		{403, nil, `{"message":"secondary rate limit"}`, true},
	} {
		t.Run(fmt.Sprint(tc.status, tc.header), func(t *testing.T) {
			calls := 0
			body := &assetFixtureBody{Reader: strings.NewReader(tc.body)}
			client := NewAssetClient(assetTransportFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, Header: tc.header, Body: body, ContentLength: -1}, nil
			}), errRateLimited)
			got, err := client.Lookup(t.Context(), "example", "project", "v1.2.3+build", "archive")
			if got != (ReleaseAssets{}) || err == nil || errors.Is(err, errRateLimited) != tc.limited || strings.Contains(err.Error(), "fixture") || calls != 1 || !body.closed {
				t.Fatalf("got %+v, %v, %d requests, closed=%v; want safe HTTP error, one request, closed body", got, err, calls, body.closed)
			}
		})
	}
}

func assertAssetRequest(t *testing.T, req *http.Request, endpoint, accept string) {
	t.Helper()
	if req.Method != http.MethodGet || req.URL.String() != endpoint || req.Header.Get("Accept") != accept {
		t.Errorf("unexpected request: %s %s (Accept %q)", req.Method, req.URL, req.Header.Get("Accept"))
	}
	for _, name := range []string{"Authorization", "Cookie", "Referer"} {
		if req.Header.Get(name) != "" {
			t.Errorf("unexpected %s header", name)
		}
	}
}

func TestAssetCopy(t *testing.T) {
	const signed = fixtureCDN + "archive?secret=fixture"
	for _, tc := range []struct {
		name, payload, output string
		redirects             []string
		length, max           int64
		wantRequests          int
		wantErr               string
		cause                 error
	}{
		{name: "direct at limit", payload: "abc", output: "abc", length: 3, max: 3, wantRequests: 1},
		{name: "three redirects", redirects: []string{signed, signed, signed}, payload: "abc", output: "abc", length: -1, max: 3, wantRequests: 4},
		{name: "fourth redirect not followed", redirects: []string{signed, signed, signed, signed}, max: 3, wantRequests: 4, wantErr: "redirect limit"},
		{name: "invalid next hop", redirects: []string{signed, "https://release-assets.githubusercontent.com.evil.invalid/?secret=fixture"}, max: 3, wantRequests: 2, wantErr: "invalid redirect"},
		{name: "HTTP not followed", redirects: []string{strings.Replace(signed, "https:", "http:", 1)}, max: 3, wantRequests: 1, wantErr: "invalid redirect"},
		{name: "userinfo not followed", redirects: []string{strings.Replace(signed, "https://", "https://fixture@", 1)}, max: 3, wantRequests: 1, wantErr: "invalid redirect"},
		{name: "malformed location", redirects: []string{"https://%zz/?secret=fixture"}, max: 3, wantRequests: 1, wantErr: "invalid redirect"},
		{name: "transport URL not leaked", redirects: []string{signed}, max: 3, wantRequests: 2, wantErr: "request failed"},
		{name: "limit before request", max: 2, wantErr: "size limit"},
		{name: "advertised excess", length: 4, max: 3, wantRequests: 1, wantErr: "size mismatch"},
		{name: "advertised short", length: 2, max: 3, wantRequests: 1, wantErr: "truncated", cause: io.ErrUnexpectedEOF},
		{name: "unknown excess", payload: "abcd", output: "abc", length: -1, max: 3, wantRequests: 1, wantErr: "size mismatch"},
		{name: "unknown short", payload: "ab", output: "ab", length: -1, max: 3, wantRequests: 1, wantErr: "truncated", cause: io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bodies []*assetFixtureBody
			calls := 0
			client := NewAssetClient(assetTransportFunc(func(req *http.Request) (*http.Response, error) {
				if calls == 0 {
					assertAssetRequest(t, req, fixtureRepo+"assets/11", "application/octet-stream")
				} else {
					assertAssetRequest(t, req, signed, "")
					if !bodies[calls-1].closed {
						t.Error("redirect body still open")
					}
				}
				calls++
				if tc.name == "transport URL not leaked" && calls == 2 {
					return nil, fmt.Errorf("transport request failed for %s", req.URL)
				}
				body := &assetFixtureBody{Reader: strings.NewReader(tc.payload)}
				bodies = append(bodies, body)
				if calls <= len(tc.redirects) {
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {tc.redirects[calls-1]}}, Body: body}, nil
				}
				return &http.Response{StatusCode: 200, Body: body, ContentLength: tc.length}, nil
			}), errRateLimited)
			var dst strings.Builder
			n, err := client.Copy(t.Context(), "example", "project", ReleaseAsset{ID: 11, Size: 3}, &dst, tc.max)
			if calls != tc.wantRequests || dst.String() != tc.output || n != int64(dst.Len()) || (tc.wantErr == "") != (err == nil) ||
				err != nil && (!strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "fixture")) || tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("got %d, %v, %q, %d requests; want %q, error containing %q, %d requests", n, err, dst.String(), calls, tc.output, tc.wantErr, tc.wantRequests)
			}
			for _, body := range bodies {
				if !body.closed {
					t.Error("response body not closed")
				}
			}
		})
	}
}

func TestAssetCopyErrors(t *testing.T) {
	const signed = fixtureCDN + "archive?secret=fixture"
	opaque := errors.New(signed)
	for _, tc := range []struct {
		name, message            string
		request, read, close, is error
		n                        int64
	}{
		{name: "request canceled", request: fmt.Errorf("%s: %w", signed, context.Canceled), is: context.Canceled},
		{name: "body deadline", read: fmt.Errorf("%s: %w", signed, context.DeadlineExceeded), is: context.DeadlineExceeded},
		{name: "body truncated", read: fmt.Errorf("%s: %w", signed, io.ErrUnexpectedEOF), is: io.ErrUnexpectedEOF},
		{name: "read failure", read: opaque, message: "github assets: cannot read response"},
		{name: "close failure", close: opaque, message: "github assets: cannot close response", n: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &assetFixtureBody{Reader: strings.NewReader("abc"), closeErr: tc.close}
			if tc.read != nil {
				body.Reader = assetReadError{err: tc.read}
			}
			client := NewAssetClient(assetTransportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() == fixtureRepo+"assets/11" {
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {signed}}, Body: http.NoBody}, nil
				}
				assertAssetRequest(t, req, signed, "")
				if tc.request != nil {
					return nil, tc.request
				}
				return &http.Response{StatusCode: 200, Body: body, ContentLength: 3}, nil
			}), errRateLimited)
			n, err := client.Copy(t.Context(), "example", "project", ReleaseAsset{ID: 11, Size: 3}, io.Discard, 3)
			if n != tc.n || err == nil || strings.Contains(err.Error(), "fixture") || (tc.message != "" && err.Error() != tc.message) ||
				(tc.is != nil && !errors.Is(err, tc.is)) || body.closed != (tc.request == nil) {
				t.Fatalf("got %d, %v, closed=%v; want %d, safe %s error, closed=%v", n, err, body.closed, tc.n, tc.name, tc.request == nil)
			}
		})
	}
}

func TestAssetCopyReadContext(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		status        int
		read          error
		cancel        bool
		want          error
	}{
		{name: "cancellation with truncation", status: http.StatusOK, read: io.ErrUnexpectedEOF, cancel: true, want: io.ErrUnexpectedEOF},
		{name: "short EOF with cancellation", payload: "a", status: http.StatusOK, read: io.EOF, cancel: true, want: io.ErrUnexpectedEOF},
		{name: "short EOF without cancellation", payload: "a", status: http.StatusOK, read: io.EOF, want: io.ErrUnexpectedEOF},
		{name: "forbidden diagnostic deadline", status: http.StatusForbidden, read: fmt.Errorf("sample-only: %w", context.DeadlineExceeded), want: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			body := &assetFixtureBody{Reader: assetReadError{payload: tc.payload, err: tc.read, beforeRead: func() {
				reads++
				if tc.cancel {
					cancel()
				}
			}}}
			client := NewAssetClient(assetTransportFunc(func(req *http.Request) (*http.Response, error) {
				assertAssetRequest(t, req, fixtureRepo+"assets/11", "application/octet-stream")
				return &http.Response{StatusCode: tc.status, Body: body, ContentLength: -1}, nil
			}), errRateLimited)
			var dst strings.Builder
			n, err := client.Copy(ctx, "example", "project", ReleaseAsset{ID: 11, Size: 3}, &dst, 3)
			if n != int64(len(tc.payload)) || dst.String() != tc.payload || !body.closed || reads != 1 || err == nil || strings.Contains(err.Error(), "sample-only") || errors.Is(err, errRateLimited) {
				t.Fatalf("got %d bytes, %q, %v, closed=%v, %d reads; want %q, redacted error, closed body and one read", n, dst.String(), err, body.closed, reads, tc.payload)
			}
			if (ctx.Err() != nil) != tc.cancel {
				t.Errorf("unexpected caller context error: %v", ctx.Err())
			}
			if !errors.Is(err, tc.want) || errors.Is(err, context.Canceled) != tc.cancel {
				t.Errorf("got %v; want %v and cancellation=%v", err, tc.want, tc.cancel)
			}
		})
	}
}
