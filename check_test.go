package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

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
	got, err := check(t.Context(), cfg, srv.URL)
	if err != nil || got.Status != UpdateAvailable || got.AssetName != "demo_v2.0.0" {
		t.Fatalf("check: %+v %v", got, err)
	}
}
