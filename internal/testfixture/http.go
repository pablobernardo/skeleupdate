package testfixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// RoundTripFunc adapts an offline test responder to http.RoundTripper.
type RoundTripFunc func(*http.Request) (*http.Response, error)

func (f RoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// CloneLoopbackTransport routes GitHub API dials to the TLS fixture listener.
func CloneLoopbackTransport(t *testing.T, srv *httptest.Server) *http.Transport {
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

// CancelOnClose cancels a test context before closing a response body.
type CancelOnClose struct {
	io.ReadCloser
	Cancel context.CancelFunc
}

func (b CancelOnClose) Close() error {
	b.Cancel()
	return b.ReadCloser.Close()
}

// DenyNetwork detects unexpected requests without dialing.
// It replaces http.DefaultTransport; callers must not run in parallel.
func DenyNetwork(t *testing.T) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		t.Errorf("unexpected offline request: %s", req.URL)
		return nil, errors.New("test disallows network access")
	})
	t.Cleanup(func() { http.DefaultTransport = original })
}

// ServeInstallReleases serves synthetic release bodies only on loopback.
// It replaces http.DefaultTransport; callers must not run in parallel.
func ServeInstallReleases(t *testing.T, bodies map[string][]byte) *atomic.Int32 {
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
	http.DefaultTransport = CloneLoopbackTransport(t, srv)
	t.Cleanup(func() { http.DefaultTransport = original })
	return &requests
}
