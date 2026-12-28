package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// ErrAssetTooLarge classifies asset size violations before or during a copy.
var ErrAssetTooLarge = errors.New("github assets: asset exceeds size limit")

var (
	errAssetTruncated    = fmt.Errorf("github assets: truncated response: %w", io.ErrUnexpectedEOF)
	errAssetSizeMismatch = fmt.Errorf("github assets: asset size mismatch: %w", ErrAssetTooLarge)
)

// Copy requests the asset ID for this repository and copies its exact size to dst.
// maxBytes is a hard ceiling, and dst may contain partial data on error. Use
// the same context across lookup and copies to enforce a shared deadline.
func (c *AssetClient) Copy(ctx context.Context, owner, repo string, asset ReleaseAsset, dst io.Writer, maxBytes int64) (n int64, err error) {
	base, err := assetReleaseURL(owner, repo)
	if err != nil {
		return 0, err
	}
	if asset.ID <= 0 || asset.Size < 0 {
		return 0, errors.New("github assets: invalid asset metadata")
	}
	if asset.Size > maxBytes {
		return 0, ErrAssetTooLarge
	}
	resp, err := c.get(ctx, fmt.Sprintf("%s/assets/%d", base, asset.ID), "application/octet-stream", 3)
	if err != nil {
		return 0, err
	}
	defer finishAssetResponse(ctx, resp, &err)

	if resp.ContentLength >= 0 && resp.ContentLength < asset.Size {
		return 0, errAssetTruncated
	}
	if resp.ContentLength > asset.Size {
		return 0, errAssetSizeMismatch
	}
	body := assetBody{ctx, resp.Body}
	n, err = io.Copy(dst, io.LimitReader(body, asset.Size))
	if err != nil {
		return n, err
	}
	if n != asset.Size {
		return n, errAssetTruncated
	}
	// Verify EOF without writing past the bound or overflowing asset.Size.
	var extra [1]byte
	if _, err := io.ReadFull(body, extra[:]); err != io.EOF {
		if err == nil {
			err = errAssetSizeMismatch
		}
		return n, err
	}
	return n, nil
}

func (c *AssetClient) get(ctx context.Context, endpoint, accept string, redirects int) (*http.Response, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, errors.New("github assets: invalid request")
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		req.Header.Set("Accept-Encoding", "identity")
		// Use a fresh request on every hop. There is no automatic forwarding
		// of headers, cookies or referrers, and no automatic redirect handling.
		resp, err := c.transport.RoundTrip(req)
		if err != nil {
			return nil, safeAssetError(ctx, err, "request failed")
		}
		if resp.StatusCode == http.StatusOK {
			if encoding := resp.Header.Get("Content-Encoding"); encoding == "" || encoding == "identity" {
				return resp, nil
			}
			err = errors.New("github assets: unexpected content encoding")
		} else if assetRedirect(resp.StatusCode) {
			if redirects == 0 {
				err = errors.New("github assets: redirect limit exceeded")
			} else {
				endpoint, err = assetRedirectURL(req.URL, resp.Header.Get("Location"))
				redirects--
				accept = "" // The octet-stream media type is for the GitHub API.
			}
		} else {
			err = c.assetStatus(ctx, resp)
		}
		finishAssetResponse(ctx, resp, &err)
		if err != nil {
			return nil, err
		}
	}
}

func assetRedirect(status int) bool {
	switch status {
	case 301, 302, 303, 307, 308:
		return true
	}
	return false
}

func assetRedirectURL(from *url.URL, location string) (string, error) {
	target, err := from.Parse(location)
	if location == "" || err != nil || target.Scheme != "https" || target.Host != "release-assets.githubusercontent.com" ||
		target.User != nil || target.Opaque != "" || target.Fragment != "" {
		return "", errors.New("github assets: invalid redirect")
	}
	return target.String(), nil
}

func (c *AssetClient) assetStatus(ctx context.Context, resp *http.Response) error {
	diagnostic := assetDiagnostic{Reader: resp.Body}
	limited := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden &&
		(resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" || secondaryRateLimit(&diagnostic))
	if limited && c.rateLimited != nil {
		// finishAssetResponse also preserves a concurrent caller cancellation.
		return fmt.Errorf("%w (HTTP %d)", c.rateLimited, resp.StatusCode)
	}
	if err := assetContextError(ctx, diagnostic.err); err != nil {
		return err
	}
	return assetHTTPStatus(resp.StatusCode)
}

type assetHTTPStatus int

func (s assetHTTPStatus) Error() string {
	return fmt.Sprintf("github assets: unexpected HTTP status %d", s)
}

// assetDiagnostic captures read errors without changing the existing bounded
// rate-limit parser or the release listing that also uses it.
type assetDiagnostic struct {
	io.Reader
	err error
}

func (d *assetDiagnostic) Read(p []byte) (int, error) {
	n, err := d.Reader.Read(p)
	d.err = err
	return n, err
}

type assetBody struct {
	ctx context.Context
	io.Reader
}

func (b assetBody) Read(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := b.Reader.Read(p)
	if err == io.EOF || err == nil {
		return n, err
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		if contextErr := assetContextCause(err); contextErr != nil {
			return n, errors.Join(errAssetTruncated, contextErr)
		}
		return n, errAssetTruncated
	}
	return n, safeAssetError(b.ctx, err, "cannot read response")
}

func finishAssetResponse(ctx context.Context, resp *http.Response, result *error) {
	if err := resp.Body.Close(); err != nil {
		*result = errors.Join(*result, safeAssetError(ctx, err, "cannot close response"))
	}
	if contextErr := ctx.Err(); *result == nil {
		*result = contextErr
	} else if contextErr != nil && !errors.Is(*result, contextErr) {
		*result = errors.Join(*result, contextErr)
	}
}

func safeAssetError(ctx context.Context, cause error, message string) error {
	// Transport errors can contain the signed URL or other sensitive values.
	// Keep only known-safe error identities, never the original error chain.
	if err := assetContextError(ctx, cause); err != nil {
		return err
	}
	return errors.New("github assets: " + message)
}

func assetContextError(ctx context.Context, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return assetContextCause(cause)
}

func assetContextCause(cause error) error {
	for _, err := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(cause, err) {
			return err
		}
	}
	return nil
}
