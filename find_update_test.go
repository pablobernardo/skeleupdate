package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFindUpdate(t *testing.T) {
	const (
		list   = "/repos/example/demo/releases"
		top    = list + "/3/assets"
		next   = list + "/2/assets"
		match  = `[{"name":"demo_2.0.0","state":"uploaded"}]`
		latest = `{"name":"demo_v3.0.0","state":"uploaded"}`
	)
	release := func(id int, tag string) string {
		return fmt.Sprintf(`{"id":%d,"tag_name":%q,"draft":false,"prerelease":false,"assets":[]}`, id, tag)
	}
	a, b, c := release(1, "v1.0.0"), release(2, "2.0.0"), release(3, "v3.0.0")
	all := "[" + b + "," + a + "," + c + "]"
	type page struct {
		path, body string
	}
	for _, tc := range []struct {
		name    string
		pages   []page
		want    string
		wantErr error
	}{
		{"descending and exact spelling", []page{{list, all}, {top, `[{"name":"Demo_v3.0.0","state":"uploaded"}]`}, {next, match}}, "2.0.0", nil},
		{"highest wins", []page{{list, all}, {top, "[" + latest + "]"}}, "v3.0.0", nil},
		{"none available", []page{{list, all}, {top, "[]"}, {next, "[]"}}, "", nil},
		{"no upgrade", []page{{list, "[" + a + "," + release(4, "0.9.9") + "]"}}, "", nil},
		{"ignore unstable", []page{{list, "[" + strings.Replace(c, "false", "true", 1) + "," + strings.Replace(release(4, "v4.0.0"), `"prerelease":false`, `"prerelease":true`, 1) + "," + release(5, "v5.0.0-rc.1") + "," + b + "]"}, {next, match}}, "2.0.0", nil},
		{"no stable", []page{{list, "[]"}}, "", ErrNoStableRelease},
		{"equal precedence", []page{{list, "[" + c + "," + release(4, "3.0.0+build") + "]"}}, "", ErrAmbiguousRelease},
		{"duplicate asset", []page{{list, all}, {top, "[" + latest + "," + latest + "]"}}, "", ErrAmbiguousAsset},
		{"not uploaded", []page{{list, all}, {top, strings.Replace("["+latest+"]", "uploaded", "starter", 1)}}, "", ErrIncompleteDiscovery},
		{"missing inventory", []page{{list, all}, {top, "null"}}, "", ErrIncompleteDiscovery},
		{"malformed asset", []page{{list, all}, {top, "[{}]"}}, "", ErrIncompleteDiscovery},
		{"full page without links", []page{{list, all}, {top, "[" + strings.TrimSuffix(strings.Repeat(`{"name":"other","state":"uploaded"},`, 100), ",") + "]"}, {top, "[" + latest + "]"}}, "v3.0.0", nil},
		{"missing middle links", []page{{list, all}, {top, "three-pages"}, {top, "missing-link"}}, "", ErrIncompleteDiscovery},
		{"self-referencing previous", []page{{list, all}, {top, "+[]"}, {top, "self-link"}}, "", ErrIncompleteDiscovery},
		{"premature last", []page{{list, all}, {top, "three-pages"}, {top, "[]"}}, "", ErrIncompleteDiscovery},
		{"transport abort", []page{{list, all}, {top, "+[]"}, {top, "+[]"}, {top, "+[]"}, {top, "abort"}}, "", ErrIncompleteDiscovery},
		{"inconclusive pagination", []page{{list, all}, {top, "broken-link"}}, "", ErrIncompleteDiscovery},
		{"oversize", []page{{list, all}, {top, "[]" + strings.Repeat(" ", 2<<20)}}, "", ErrIncompleteDiscovery},
		{"limited", []page{{list, all}, {top, "429"}}, "", ErrRateLimited},
		{"later page", []page{{list, "+[" + b + "]"}, {list, "[" + c + "]"}, {top, "+[]"}, {top, "[" + latest + "]"}}, "v3.0.0", nil},
		{"overlapping non-target pages", []page{{list, all}, {top, "+" + match}, {top, match}}, "", ErrIncompleteDiscovery},
		{"duplicate across pages", []page{{list, all}, {top, "+[" + latest + "]"}, {top, "[" + latest + "]"}}, "", ErrAmbiguousAsset},
		{"shared budget", []page{{list, "+[" + a + "]"}, {list, "[" + b + "," + c + "]"}, {top, "+[]"}, {top, "+[]"}, {top, "[]"}}, "", ErrIncompleteDiscovery},
		{"contradictory inventory", []page{{list, strings.Replace(all, c, strings.Replace(c, "[]", "["+latest+"]", 1), 1)}, {top, "[]"}}, "", ErrIncompleteDiscovery},
		{"transport failure", []page{{list, all}, {top, "503"}}, "", ErrIncompleteDiscovery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(calls.Add(1)) - 1
				if i >= len(tc.pages) {
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(500)
					return
				}
				p := tc.pages[i]
				number := 1
				for j := i - 1; j >= 0 && tc.pages[j].path == p.path; j-- {
					number++
				}
				if r.URL.Path != p.path || r.URL.RawQuery != fmt.Sprintf("per_page=100&page=%d", number) {
					t.Errorf("request %d: %s", i, r.URL)
				}
				switch p.body {
				case "abort":
					panic(http.ErrAbortHandler)
				case "three-pages":
					w.Header().Set("Link", `<?page=2>; rel="next", <?page=3>; rel="last"`)
					fmt.Fprint(w, "[]")
				case "missing-link":
					fmt.Fprint(w, "[]")
				case "self-link":
					w.Header().Set("Link", `<?page=2>; rel="prev", <?page=1>; rel="first"`)
					fmt.Fprint(w, "[]")
				case "broken-link":
					w.Header().Set("Link", `<https://untrusted.invalid/>; rel="last"`)
					fmt.Fprint(w, "[]")
				case "429":
					w.WriteHeader(429)
				case "503":
					w.WriteHeader(503)
				default:
					if strings.HasPrefix(p.body, "+") {
						w.Header().Set("Link", fmt.Sprintf(`<https://untrusted.invalid/?page=%d>; rel="next"`, number+1))
					} else if number > 1 {
						w.Header().Set("Link", fmt.Sprintf(`<?page=%d>; rel="prev", <?page=1>; rel="first"`, number-1))
					}
					fmt.Fprint(w, strings.TrimPrefix(p.body, "+"))
				}
			}))
			defer server.Close()
			cfg := Config{Owner: "example", Repository: "demo", CurrentVersion: "1.0.0", AssetName: func(tag string) string { return "demo_" + tag }}
			got, err := findUpdate(t.Context(), cfg, server.URL)
			if got != tc.want || !errors.Is(err, tc.wantErr) || int(calls.Load()) != len(tc.pages) {
				t.Fatalf("got %q, %v, %d requests; want %q, %v, %d", got, err, calls.Load(), tc.want, tc.wantErr, len(tc.pages))
			}
		})
	}
}

func TestFindUpdateCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if tag, err := FindUpdate(ctx, Config{}); tag != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("got %q, %v", tag, err)
	}
}
