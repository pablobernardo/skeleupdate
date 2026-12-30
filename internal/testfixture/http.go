package testfixture

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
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
