//go:build cgo

package skeleupdate

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestInstallationPublicationContention(t *testing.T) {
	for _, entry := range []string{"parent", "Home"} {
		t.Run(entry, func(t *testing.T) {
			cfg, release := publicationFixture(t)
			root := filepath.Dir(cfg.Home)
			path := root
			if entry == "Home" {
				confirmedPublicationFixture(t, cfg, release)
				path = cfg.Home
			}
			f, err := os.Open(path)
			mustWorkspace(t, err)
			t.Cleanup(func() { mustWorkspace(t, f.Close()) })
			mustWorkspace(t, syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
			before := testfixture.SnapshotTree(t, root)
			policy, _ := release("v3.0.0")
			err = withInstallationPublication(t.Context(), cfg, policy, nil, testfixture.RoundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("contender attempted a request")
				return nil, nil
			}), func(*lockedInstallation) error { t.Fatal("contender entered continuation"); return nil })
			if !errors.Is(err, syscall.EWOULDBLOCK) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
				t.Fatalf("contention did not refuse without changes: %v", err)
			}
		})
	}
}

func TestInstallationPublicationValidatesUnpublishedIntent(t *testing.T) {
	cfg, release := publicationFixture(t)
	confirmedPublicationFixture(t, cfg, release)
	data := boundRecordBytes(cfg, fixtureActive, fixturePrevious, "v3.0.0")
	mustWorkspace(t, os.WriteFile(filepath.Join(cfg.Home, "state", "installation.json"), []byte(data), 0600))
	state, err := installation.ReadRecord(installation.Layout(cfg))
	mustWorkspace(t, err)
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	policy, _ := release("v4.0.0")
	mustWorkspace(t, withLockedInstallation(t.Context(), cfg, func(tx *lockedInstallation) error {
		got, status, err := tx.validate(t.Context(), policy)
		if err != nil || status != RecoveryRequired || got != state {
			t.Fatalf("under-lock validation = %+v, %v, %v; want pending record", got, status, err)
		}
		return nil
	}))
	err = withInstallationPublication(t.Context(), cfg, policy, nil, testfixture.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("publication attempted to download with pending intent")
		return nil, nil
	}), func(*lockedInstallation) error { t.Fatal("pending state entered continuation"); return nil })
	if !errors.Is(err, installation.ErrLayout) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatalf("unexpected result or modified intent: %v", err)
	}
}
