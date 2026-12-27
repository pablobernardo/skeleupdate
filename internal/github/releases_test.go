package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var errRateLimited = errors.New("github releases: rate limited")

const validReleaseJSON = `{"id":1,"tag_name":"v1.2.3","draft":false,"prerelease":true,"assets":[{"name":"archive","state":"uploaded"}]}`

func TestFetchReleasesShortPageWithNext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `<https://untrusted.invalid/other>; rel="next"`)
			writeReleases(t, w, 1, 1)
			return
		}
		writeReleases(t, w, 2, 1)
	}))
	defer srv.Close()
	got, err := FetchReleases(t.Context(), srv.Client(), srv.URL, "example", "project", &errRateLimited)
	assertFetchResult(t, got, err, 2, "")
}

func TestFetchReleasesPagination(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := requests.Add(1)
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/repos/example/project/releases" || len(query) != 2 || query.Get("per_page") != "100" || query.Get("page") != fmt.Sprint(page) {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("request contained credentials")
		}
		if page == 1 {
			w.Header().Set("Link", `<http://untrusted.invalid/other>; rel="next"`)
			writeReleases(t, w, 1, 100)
		} else if page == 2 {
			writeReleases(t, w, 101, 1)
		} else {
			t.Error("requested an extra page")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	got, err := FetchReleases(context.Background(), srv.Client(), srv.URL, "example", "project", &errRateLimited)
	if err != nil || len(got) != 101 || requests.Load() != 2 {
		t.Fatalf("got %d releases, %v, %d requests; want 101 releases, no error, and 2 requests", len(got), err, requests.Load())
	}
	for i, item := range got {
		id := int64(i + 1)
		want := Release{ID: id, Tag: "v1.2.3", Draft: id%2 == 0, Prerelease: id%2 != 0, Assets: []Asset{{Name: "archive", State: "uploaded"}}}
		if !reflect.DeepEqual(item, want) {
			t.Fatalf("release %d = %#v; want %#v", i, item, want)
		}
	}
}

func TestFetchReleasesPageLimits(t *testing.T) {
	for _, tc := range []struct {
		name, lastBody, wantErr string
		wantCount               int
	}{
		{name: "short fifth page completes listing", lastBody: "short", wantCount: 401},
		{name: "full terminal fifth page", lastBody: "terminal", wantCount: 500},
		{name: "full fifth page with next", lastBody: "more", wantErr: "github releases: pagination limit exceeded"},
		{name: "full fifth page fails closed", lastBody: "full", wantErr: "github releases: pagination limit exceeded"},
		{name: "error on fifth page discards previous pages", lastBody: "bad", wantErr: "github releases: invalid response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := requests.Add(1)
				if page > 5 {
					t.Error("requested more than five pages")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				firstID := int64((page-1)*100 + 1)
				switch {
				case page < 5 || tc.lastBody == "full":
					writeReleases(t, w, firstID, 100)
				case tc.lastBody == "terminal" || tc.lastBody == "more":
					w.Header().Set("Link", `<https://api.github.com/releases?page=1>; rel="first", <https://api.github.com/releases?page=4>; rel="prev"`)
					if tc.lastBody == "more" {
						w.Header().Add("Link", `<https://api.github.com/releases?page=6>; rel="next"`)
					}
					writeReleases(t, w, firstID, 100)
				case tc.lastBody == "short":
					writeReleases(t, w, firstID, 1)
				default:
					fmt.Fprint(w, "[null]")
				}
			}))
			defer srv.Close()

			got, err := FetchReleases(context.Background(), srv.Client(), srv.URL, "example", "project", &errRateLimited)
			assertFetchResult(t, got, err, tc.wantCount, tc.wantErr)
			if requests.Load() != 5 {
				t.Errorf("requests = %d; want 5", requests.Load())
			}
		})
	}
}

func TestFetchReleasesResponseValidation(t *testing.T) {
	const bodyLimit = 2 << 20
	for _, tc := range []struct {
		name, body, wantErr string
		wantCount           int
	}{
		{name: "empty list", body: "[]"},
		{name: "exact body limit", body: "[]" + strings.Repeat(" ", bodyLimit-2)},
		{name: "exceeds body limit", body: "[]" + strings.Repeat(" ", bodyLimit-1), wantErr: "github releases: response exceeds size limit"},
		{name: "unknown fields are allowed", body: `[` + strings.Replace(validReleaseJSON, `"id":1`, `"id":1,"future_field":{"nested":true}`, 1) + `]`, wantCount: 1},
		{name: "more than 100 entries", body: `[` + strings.Repeat(validReleaseJSON+`,`, 100) + validReleaseJSON + `]`, wantErr: "github releases: invalid response"},
		{name: "invalid JSON", body: `[`, wantErr: "github releases: invalid response"},
		{name: "trailing value", body: `[] {}`, wantErr: "github releases: invalid response"},
		{name: "non-array", body: `{"message":"sensitive payload"}`, wantErr: "github releases: invalid response"},
		{name: "null array", body: `null`, wantErr: "github releases: invalid response"},
		{name: "null release", body: `[null]`, wantErr: "github releases: invalid response"},
		{name: "missing ID", body: `[` + strings.Replace(validReleaseJSON, `"id":1,`, "", 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "zero ID", body: `[` + strings.Replace(validReleaseJSON, `"id":1`, `"id":0`, 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "wrong tag type", body: `[` + strings.Replace(validReleaseJSON, `"tag_name":"v1.2.3"`, `"tag_name":1`, 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "missing tag", body: `[` + strings.Replace(validReleaseJSON, `"tag_name":"v1.2.3",`, "", 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "missing draft flag", body: `[` + strings.Replace(validReleaseJSON, `"draft":false,`, "", 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "null prerelease flag", body: `[` + strings.Replace(validReleaseJSON, `"prerelease":true`, `"prerelease":null`, 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "missing assets", body: `[` + strings.Replace(validReleaseJSON, `,"assets":[{"name":"archive","state":"uploaded"}]`, "", 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "null assets", body: `[` + strings.Replace(validReleaseJSON, `[{"name":"archive","state":"uploaded"}]`, `null`, 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "empty assets", body: `[` + strings.Replace(validReleaseJSON, `[{"name":"archive","state":"uploaded"}]`, `[]`, 1) + `]`, wantCount: 1},
		{name: "null asset", body: `[` + strings.Replace(validReleaseJSON, `{"name":"archive","state":"uploaded"}`, `null`, 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "null asset name", body: `[` + strings.Replace(validReleaseJSON, `"name":"archive"`, `"name":null`, 1) + `]`, wantErr: "github releases: invalid response"},
		{name: "missing asset state", body: `[` + strings.Replace(validReleaseJSON, `,"state":"uploaded"`, "", 1) + `]`, wantErr: "github releases: invalid response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			got, err := FetchReleases(context.Background(), srv.Client(), srv.URL, "example", "project", &errRateLimited)
			assertFetchResult(t, got, err, tc.wantCount, tc.wantErr)
		})
	}
}

func TestSecondaryRateLimitWithoutRetryHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "42")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"You have exceeded a secondary rate limit. Please wait a few minutes before you try again."}`)
	}))
	defer srv.Close()
	got, err := FetchReleases(t.Context(), srv.Client(), srv.URL, "example", "project", &errRateLimited)
	assertFetchResult(t, got, err, 0, "github releases: rate limited (HTTP 403)")
	if !errors.Is(err, errRateLimited) {
		t.Errorf("expected ErrRateLimited, got %v", err)
	}
}

func TestFetchReleasesHTTPError(t *testing.T) {
	for _, tc := range []struct {
		name, header, value, wantErr string
		status                       int
		rateLimited                  bool
	}{
		{name: "403 forbidden", status: http.StatusForbidden, header: "X-RateLimit-Remaining", value: "1", wantErr: "github releases: unexpected HTTP status 403"},
		{name: "403 exhausted quota", status: http.StatusForbidden, header: "X-RateLimit-Remaining", value: "0", wantErr: "github releases: rate limited (HTTP 403)", rateLimited: true},
		{name: "403 secondary limit", status: http.StatusForbidden, header: "Retry-After", value: "60", wantErr: "github releases: rate limited (HTTP 403)", rateLimited: true},
		{name: "429 without headers", status: http.StatusTooManyRequests, wantErr: "github releases: rate limited (HTTP 429)", rateLimited: true},
		{name: "404", status: http.StatusNotFound, wantErr: "github releases: unexpected HTTP status 404"},
		{name: "500", status: http.StatusInternalServerError, wantErr: "github releases: unexpected HTTP status 500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if tc.header != "" {
					w.Header().Set(tc.header, tc.value)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, "sensitive remote error")
			}))
			defer srv.Close()

			got, err := FetchReleases(context.Background(), srv.Client(), srv.URL, "example", "project", &errRateLimited)
			assertFetchResult(t, got, err, 0, tc.wantErr)
			if errors.Is(err, errRateLimited) != tc.rateLimited || requests.Load() != 1 {
				t.Errorf("rate limited = %v, requests = %d; want %v, 1", errors.Is(err, errRateLimited), requests.Load(), tc.rateLimited)
			}
		})
	}
}

func TestFetchReleasesErrorCauses(t *testing.T) {
	t.Run("transport error preserves URL error and cause", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		defer srv.Close()
		endpoint := strings.Replace(srv.URL, "http://", "https://", 1)

		got, err := FetchReleases(context.Background(), srv.Client(), endpoint, "example", "project", &errRateLimited)
		var transportErr *url.Error
		if got != nil || !errors.As(err, &transportErr) || !errors.Is(err, http.ErrSchemeMismatch) {
			t.Fatalf("got %v, %v; want nil, *url.Error wrapping http.ErrSchemeMismatch", got, err)
		}
	})
	t.Run("truncated response preserves read error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, "sensitive remote response")
		}))
		defer srv.Close()

		got, err := FetchReleases(context.Background(), srv.Client(), srv.URL, "example", "project", &errRateLimited)
		if got != nil || !errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "sensitive remote response") {
			t.Fatalf("got %v, %v; want nil, io.ErrUnexpectedEOF without remote response content", got, err)
		}
	})
}

func TestFetchReleasesContext(t *testing.T) {
	t.Run("cancel while receiving body", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "[")
			w.(http.Flusher).Flush()
			cancel()
			assertRequestCanceled(t, r)
		}))
		defer srv.Close()

		got, err := FetchReleases(ctx, srv.Client(), srv.URL, "example", "project", &errRateLimited)
		if got != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, %v; want nil, context.Canceled", got, err)
		}
	})
	t.Run("deadline interrupts unresponsive server", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assertRequestCanceled(t, r)
		}))
		defer srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		got, err := FetchReleases(ctx, srv.Client(), srv.URL, "example", "project", &errRateLimited)
		if got != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, %v; want nil, context.DeadlineExceeded", got, err)
		}
	})
}

func assertRequestCanceled(t *testing.T, r *http.Request) {
	t.Helper()
	select {
	case <-r.Context().Done():
	case <-time.After(2 * time.Second):
		t.Error("server did not observe request cancellation")
	}
}

func writeReleases(t *testing.T, w http.ResponseWriter, firstID int64, count int) {
	t.Helper()
	items := make([]Release, count)
	for i := range items {
		id := firstID + int64(i)
		items[i] = Release{ID: id, Tag: "v1.2.3", Draft: id%2 == 0, Prerelease: id%2 != 0, Assets: []Asset{{Name: "archive", State: "uploaded"}}}
	}
	if err := json.NewEncoder(w).Encode(items); err != nil {
		t.Errorf("write release page: %v", err)
	}
}

func assertFetchResult(t *testing.T, got []Release, err error, wantCount int, wantErr string) {
	t.Helper()
	if wantErr == "" {
		if err != nil || len(got) != wantCount {
			t.Fatalf("got %d releases, %v; want %d releases and no error", len(got), err, wantCount)
		}
	} else if got != nil || err == nil || err.Error() != wantErr {
		t.Fatalf("got %v, %v; want nil, %q", got, err, wantErr)
	}
}
