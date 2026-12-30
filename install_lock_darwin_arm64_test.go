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

func TestInstallationTransactionRejectsRetained(t *testing.T) {
	cfg, release := publicationFixture(t)
	confirmedPublicationFixture(t, cfg, release)
	policy, _ := release("v3.0.0")
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	var retained lockedInstallation
	mustWorkspace(t, withLockedInstallation(t.Context(), cfg, func(tx *lockedInstallation) error {
		retained = *tx
		_, status, err := retained.validate(t.Context(), policy)
		if err != nil || status != Managed {
			t.Fatalf("live copy validation = %v, %v; want Managed", status, err)
		}
		return nil
	}))
	for _, tx := range []*lockedInstallation{&retained, {}} {
		if _, _, err := tx.validate(t.Context(), policy); !errors.Is(err, os.ErrClosed) {
			t.Errorf("expired or zero transaction validation = %v; want os.ErrClosed", err)
		}
	}
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("validation changed the installation")
	}
}

func TestInstallationTransactionRejectsUnboundConfirmation(t *testing.T) {
	cfg, release := publicationFixture(t)
	policy, transport := release(activationTag)
	root := filepath.Dir(cfg.Home)
	var retained lockedInstallation
	var pending installation.Record
	mustWorkspace(t, withInstallationPublication(t.Context(), cfg, policy, nil, transport, func(tx *lockedInstallation) error {
		var err error
		pending, _, err = tx.validate(t.Context(), policy)
		mustWorkspace(t, err)
		before := testfixture.SnapshotTree(t, root)
		if err := tx.ConfirmIntent(pending); !errors.Is(err, installation.ErrLayout) {
			t.Errorf("confirm before launcher = %v; want ErrLayout", err)
		}
		if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
			t.Fatal("premature confirmation changed publication")
		}
		mustWorkspace(t, tx.ActivateInitialLauncher(false))
		before = testfixture.SnapshotTree(t, root)
		other := installation.InitialPending(installation.Layout(cfg), "v4.0.0")
		if err := tx.ConfirmIntent(other); !errors.Is(err, installation.ErrLayout) {
			t.Errorf("confirm different intent = %v; want ErrLayout", err)
		}
		if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
			t.Fatal("unbound confirmation changed publication")
		}
		retained = *tx
		return nil
	}))
	before := testfixture.SnapshotTree(t, root)
	if err := retained.ConfirmIntent(pending); !errors.Is(err, os.ErrClosed) {
		t.Errorf("confirm after unlock = %v; want os.ErrClosed", err)
	}
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("retained confirmation changed publication")
	}
}

func TestInstallationTransactionRejectsWrongRollbackPairWithoutSentinel(t *testing.T) {
	cfg, release := publicationFixture(t)
	confirmedPublicationFixture(t, cfg, release)
	policy, _ := release(fixtureActive)
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)

	mustWorkspace(t, withLockedInstallation(t.Context(), cfg, func(tx *lockedInstallation) error {
		record, err := tx.ValidateRollback(t.Context(), policy, fixturePrevious, fixtureActive, nil)
		if !errors.Is(err, installation.ErrLayout) {
			t.Errorf("mismatched pair = %v; want ErrLayout", err)
		}
		// A failed check must not grant authority over the actual recorded pair.
		if _, err := tx.BeginRollback(record); !errors.Is(err, installation.ErrLayout) {
			t.Errorf("begin after refusal = %v; want ErrLayout", err)
		}
		return nil
	}))

	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("mismatched rollback changed the installation")
	}
}

func TestInstallationTransactionRejectsOverlappingOperations(t *testing.T) {
	cfg, release := publicationFixture(t)
	confirmedPublicationFixture(t, cfg, release)
	policy, _ := release("v3.0.0")
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	mustWorkspace(t, withLockedInstallation(t.Context(), cfg, func(tx *lockedInstallation) error {
		copy := *tx
		outer := policy
		outer.AssetName = func(tag, platform string) string {
			validate := func() error {
				_, _, err := copy.validate(t.Context(), policy)
				return err
			}
			if err := validate(); !errors.Is(err, syscall.EWOULDBLOCK) {
				t.Errorf("reentrant validation = %v; want EWOULDBLOCK", err)
			}
			concurrent := make(chan error, 1)
			go func() { concurrent <- validate() }()
			if err := <-concurrent; !errors.Is(err, syscall.EWOULDBLOCK) {
				t.Errorf("concurrent validation = %v; want EWOULDBLOCK", err)
			}
			return policy.AssetName(tag, platform)
		}
		_, status, err := tx.validate(t.Context(), outer)
		if err != nil || status != Managed {
			t.Fatalf("outer validation = %v, %v; want Managed", status, err)
		}
		return nil
	}))
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("overlapping operations changed the installation")
	}
}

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
