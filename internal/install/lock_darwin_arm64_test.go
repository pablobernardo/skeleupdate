//go:build cgo

package install

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestInstallationTransactionRejectsRetained(t *testing.T) {
	cfg, current, _ := workspaceFixture(t)
	policy := current.ForInstallationTag("v3.0.0")
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	var retained Transaction
	mustWorkspace(t, WithTransaction(t.Context(), cfg, evidenceTestErrors, func(tx Transaction) error {
		retained = tx
		_, status, err := retained.Validate(t.Context(), policy, false)
		if err != nil || status != Managed {
			t.Fatalf("live copy validation = %v, %v; want Managed", status, err)
		}
		return nil
	}))
	for _, tx := range []Transaction{retained, {}} {
		if _, _, err := tx.Validate(t.Context(), policy, false); !errors.Is(err, os.ErrClosed) {
			t.Errorf("expired or zero transaction validation = %v; want os.ErrClosed", err)
		}
	}
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("validation changed the installation")
	}
}

func TestInstallationTransactionRejectsUnboundConfirmation(t *testing.T) {
	cfg, base, transport := emptyWorkspaceFixture(t)
	policy := base.ForInstallationTag("v3.0.0")
	root := filepath.Dir(cfg.Home)
	var retained Transaction
	var pending Record
	mustWorkspace(t, WithPublication(t.Context(), cfg, policy, nil, transport(policy), workspacePublicationErrors, nil, func(tx Transaction) error {
		var err error
		pending, _, err = tx.Validate(t.Context(), policy, false)
		mustWorkspace(t, err)
		before := testfixture.SnapshotTree(t, root)
		if err := tx.confirmIntentForTest(pending); !errors.Is(err, ErrLayout) {
			t.Errorf("confirm before launcher = %v; want ErrLayout", err)
		}
		if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
			t.Fatal("premature confirmation changed publication")
		}
		mustWorkspace(t, tx.activateInitialLauncherForTest(false))
		before = testfixture.SnapshotTree(t, root)
		other := InitialPending(cfg, "v4.0.0")
		if err := tx.confirmIntentForTest(other); !errors.Is(err, ErrLayout) {
			t.Errorf("confirm different intent = %v; want ErrLayout", err)
		}
		if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
			t.Fatal("unbound confirmation changed publication")
		}
		retained = tx
		return nil
	}))
	before := testfixture.SnapshotTree(t, root)
	if err := retained.confirmIntentForTest(pending); !errors.Is(err, os.ErrClosed) {
		t.Errorf("confirm after unlock = %v; want os.ErrClosed", err)
	}
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("retained confirmation changed publication")
	}
}

func TestInstallationTransactionRejectsWrongRollbackPairWithoutSentinel(t *testing.T) {
	cfg, current, _ := workspaceFixture(t)
	policy := current.ForInstallationTag("v2.0.0")
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)

	mustWorkspace(t, WithTransaction(t.Context(), cfg, evidenceTestErrors, func(tx Transaction) error {
		state, err := tx.enter()
		mustWorkspace(t, err)
		defer state.mu.Unlock()
		record, err := state.validateRollback(t.Context(), policy, "v1.0.0", "v2.0.0", nil)
		if !errors.Is(err, ErrLayout) {
			t.Errorf("mismatched pair = %v; want ErrLayout", err)
		}
		// A failed check must not grant authority over the actual recorded pair.
		if _, err := state.beginRollback(record); !errors.Is(err, ErrLayout) {
			t.Errorf("begin after refusal = %v; want ErrLayout", err)
		}
		return nil
	}))

	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("mismatched rollback changed the installation")
	}
}

// Exercise the phase checks through the same lifetime and exclusion gate as
// the composite activation operation, without exposing individual steps.
func (t Transaction) confirmIntentForTest(record Record) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	return tx.confirmIntent(record)
}

func (t Transaction) activateInitialLauncherForTest(recovering bool) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	return tx.activateInitialLauncher(recovering)
}

func TestInstallationTransactionRejectsOverlappingOperations(t *testing.T) {
	cfg, current, _ := workspaceFixture(t)
	policy := current.ForInstallationTag("v3.0.0")
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	mustWorkspace(t, WithTransaction(t.Context(), cfg, evidenceTestErrors, func(tx Transaction) error {
		copy := tx
		outer := policy
		outer.AssetName = func(tag, platform string) string {
			validate := func() error {
				_, _, err := copy.Validate(t.Context(), policy, false)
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
		_, status, err := tx.Validate(t.Context(), outer, false)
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
			fixture := emptyWorkspaceFixture
			if entry == "Home" {
				fixture = workspaceFixture
			}
			cfg, current, _ := fixture(t)
			root := filepath.Dir(cfg.Home)
			path := root
			if entry == "Home" {
				path = cfg.Home
			}
			f, err := os.Open(path)
			mustWorkspace(t, err)
			t.Cleanup(func() { mustWorkspace(t, f.Close()) })
			mustWorkspace(t, syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
			before := testfixture.SnapshotTree(t, root)
			policy := current.ForInstallationTag("v3.0.0")
			err = WithPublication(t.Context(), cfg, policy, nil, testfixture.RoundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("contender attempted a request")
				return nil, nil
			}), workspacePublicationErrors, nil, func(Transaction) error { t.Fatal("contender entered continuation"); return nil })
			if !errors.Is(err, syscall.EWOULDBLOCK) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
				t.Fatalf("contention did not refuse without changes: %v", err)
			}
		})
	}
}

func TestInstallationPublicationValidatesUnpublishedIntent(t *testing.T) {
	cfg, current, transport := workspaceFixture(t)
	const pendingTag = "v3.0.0"
	pending := current.ForInstallationTag(pendingTag)
	mustWorkspace(t, WithPublication(t.Context(), cfg, pending, nil, transport(pending), workspacePublicationErrors, nil, nil))
	// Leave the synced intent but not the published version, as at interruption.
	mustWorkspace(t, os.Rename(filepath.Join(cfg.Home, "versions", pending.Tag), filepath.Join(cfg.Home, ".leftover-staging")))
	state, err := readRecord(cfg)
	mustWorkspace(t, err)
	if got := state.Pending(); got != pendingTag {
		t.Fatalf("stored pending tag = %q; want %q", got, pendingTag)
	}
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	policy := current.ForInstallationTag("v4.0.0")
	mustWorkspace(t, WithTransaction(t.Context(), cfg, evidenceTestErrors, func(tx Transaction) error {
		got, status, err := tx.Validate(t.Context(), policy, false)
		if err != nil || status != RecoveryRequired || got != state {
			t.Fatalf("under-lock validation = %+v, %v, %v; want pending record", got, status, err)
		}
		return nil
	}))
	err = WithPublication(t.Context(), cfg, policy, nil, testfixture.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("publication attempted to download with pending intent")
		return nil, nil
	}), workspacePublicationErrors, nil, func(Transaction) error { t.Fatal("pending state entered continuation"); return nil })
	if !errors.Is(err, ErrLayout) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatalf("unexpected result or modified intent: %v", err)
	}
}
