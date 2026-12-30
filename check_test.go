package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

type rateLimitTransport struct{}

func (rateLimitTransport) RoundTrip(*http.Request) (*http.Response, error) {
	ErrRateLimited = errors.New("replacement during request")
	return &http.Response{StatusCode: http.StatusTooManyRequests, Body: http.NoBody}, nil
}

func TestCheckRateLimitDuringRequest(t *testing.T) {
	transport, original := http.DefaultTransport, ErrRateLimited
	t.Cleanup(func() { http.DefaultTransport, ErrRateLimited = transport, original })
	http.DefaultTransport = rateLimitTransport{}
	cfg := Config{Owner: "example", Repository: "demo", CurrentVersion: "1.0.0", AssetName: func(string) string { return "demo" }}
	got, err := Check(t.Context(), cfg)
	if got != (Result{}) || !errors.Is(err, ErrRateLimited) || err.Error() != "replacement during request (HTTP 429)" {
		t.Fatalf("rate limit: %+v %v", got, err)
	}
}

func TestCheckRateLimitErrorIdentity(t *testing.T) {
	original := ErrRateLimited
	t.Cleanup(func() { ErrRateLimited = original })
	ErrRateLimited = errors.New("consumer rate limit")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	cfg := Config{Owner: "example", Repository: "demo", CurrentVersion: "1.0.0", AssetName: func(string) string { return "demo" }}
	got, err := check(t.Context(), cfg, srv.URL)
	if got != (Result{}) || !errors.Is(err, ErrRateLimited) || err.Error() != "consumer rate limit (HTTP 429)" {
		t.Fatalf("rate limit: %+v %v", got, err)
	}
}

func TestCheckRejectsRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			t.Error("followed an untrusted redirect")
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()
	cfg := Config{Owner: "example", Repository: "demo", CurrentVersion: "1.0.0", AssetName: func(string) string { return "demo" }}
	if got, err := check(t.Context(), cfg, srv.URL); err == nil || got != (Result{}) {
		t.Fatalf("redirect: %+v %v", got, err)
	}
}

func TestCheck(t *testing.T) {
	cfg := Config{Owner: "example", Repository: "demo", CurrentVersion: "1.0.0", AssetName: func(tag string) string { return "demo_" + tag }}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := Check(ctx, cfg); !errors.Is(err, context.Canceled) || got != (Result{}) {
		t.Fatalf("cancel: %+v %v", got, err)
	}
	cfg.CurrentVersion = "dev"
	if got, err := Check(t.Context(), cfg); !errors.Is(err, ErrInvalidVersion) || got != (Result{}) {
		t.Fatalf("dev: %+v %v", got, err)
	}
	cfg.CurrentVersion = "1.0.0"
	cfg.Repository = "../other"
	if got, err := Check(t.Context(), cfg); !errors.Is(err, ErrInvalidConfig) || got != (Result{}) {
		t.Fatalf("repository: %+v %v", got, err)
	}
	cfg.Repository = "demo"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/example/demo/releases" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		fmt.Fprint(w, `[{"id":1,"tag_name":"v2.0.0","draft":false,"prerelease":false,"assets":[{"name":"demo_v2.0.0","state":"uploaded"}]}]`)
	}))
	defer srv.Close()
	for _, want := range []Result{
		{CurrentVersion: "1.0.0", LatestVersion: "v2.0.0", Status: UpdateAvailable, AssetName: "demo_v2.0.0"},
		{CurrentVersion: "2.0.0+build", LatestVersion: "v2.0.0", Status: UpToDate},
		{CurrentVersion: "v3.0.0", LatestVersion: "v2.0.0", Status: Ahead},
	} {
		cfg.CurrentVersion = want.CurrentVersion
		got, err := check(t.Context(), cfg, srv.URL)
		if err != nil || got != want {
			t.Errorf("Check(%q) = %+v, %v; want %+v", cfg.CurrentVersion, got, err, want)
		}
	}
}

func TestDiscoveryErrorsAfterAssetName(t *testing.T) {
	const list = "/repos/example/demo/releases"
	for _, tc := range []struct {
		name string
		find bool
		want string
	}{
		{"check wraps the replacement asset error", false, `replacement asset error: "demo" in "2.0.0"`},
		{"find joins the replacement discovery and rate limit errors", true, "replacement discovery error\nreplacement rate limit (HTTP 429)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			missing, incomplete, limited := ErrAssetNotFound, ErrIncompleteDiscovery, ErrRateLimited
			t.Cleanup(func() { ErrAssetNotFound, ErrIncompleteDiscovery, ErrRateLimited = missing, incomplete, limited })
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == list {
					fmt.Fprint(w, `[{"id":2,"tag_name":"2.0.0","draft":false,"prerelease":false,"assets":[]}]`)
					return
				}
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			defer server.Close()
			cfg := Config{Owner: "example", Repository: "demo", CurrentVersion: "1.0.0", AssetName: func(string) string {
				ErrAssetNotFound = errors.New("replacement asset error")
				ErrIncompleteDiscovery = errors.New("replacement discovery error")
				ErrRateLimited = errors.New("replacement rate limit")
				return "demo"
			}}
			if tc.find {
				tag, err := findUpdate(t.Context(), cfg, server.URL)
				if tag != "" || !errors.Is(err, ErrIncompleteDiscovery) || !errors.Is(err, ErrRateLimited) ||
					errors.Is(err, incomplete) || errors.Is(err, limited) || err.Error() != tc.want {
					t.Fatalf("FindUpdate = %q, %v; want empty tag and %q", tag, err, tc.want)
				}
			} else {
				got, err := check(t.Context(), cfg, server.URL)
				if got != (Result{}) || !errors.Is(err, ErrAssetNotFound) || errors.Is(err, missing) || err.Error() != tc.want {
					t.Fatalf("Check = %+v, %v; want zero result and %q", got, err, tc.want)
				}
			}
		})
	}
}
