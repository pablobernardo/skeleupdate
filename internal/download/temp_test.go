package download

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type fixtureBody struct {
	io.Reader
	closed bool
}

func (b *fixtureBody) Close() error { b.closed = true; return nil }

func TestDownloadDeadlineDuringTempSetup(t *testing.T) {
	for _, stage := range []string{"validation", "creation", "replacement"} {
		t.Run(stage, func(t *testing.T) {
			if stage == "replacement" && runtime.GOOS == "windows" {
				t.Skip("fixture requires unlinking an open file")
			}
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				const name = "archive.tar.gz"
				manifest := fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte("demo")), name)
				var bodies []*fixtureBody
				transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
					var text string
					switch req.URL.Path {
					case "/repos/example/project/releases/tags/2.0.0":
						text = fmt.Sprintf(`{"id":1,"tag_name":"2.0.0","draft":false,"prerelease":false,"assets":[{"name":%q,"state":"uploaded","id":11,"size":4},{"name":"SHA256SUMS","state":"uploaded","id":12,"size":%d}]}`, name, len(manifest))
					case "/repos/example/project/releases/assets/12":
						text = manifest
					default:
						t.Errorf("unexpected request: %s", req.URL)
						return nil, errors.New("unexpected request")
					}
					body := &fixtureBody{Reader: strings.NewReader(text)}
					bodies = append(bodies, body)
					return &http.Response{StatusCode: 200, ContentLength: -1, Body: body}, nil
				})
				var rateLimited error
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				release := make(chan struct{})
				var entered, finished bool
				pause := func() { entered = true; <-release }
				var file *os.File
				var got Artifact
				var err error
				go func() {
					got, err = fetch(ctx, "example", "project", "2.0.0", name, 0, transport, nil, Errors{RateLimited: &rateLimited}, func() (string, error) {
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
				if got != (Artifact{}) || !errors.Is(err, context.DeadlineExceeded) || len(bodies) != 2 || !bodies[0].closed || !bodies[1].closed {
					t.Errorf("Download = %+v, %v; responses = %+v; want zero result, deadline exceeded, and two closed responses", got, err, bodies)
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
