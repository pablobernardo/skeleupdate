//go:build cgo && !ios

package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"

	"github.com/pablobernardo/skeleupdate/internal/download"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestInstallationTransactionDrainsBeforeUnlock(t *testing.T) {
	root := t.TempDir()
	cfg := Layout{Product: "demo", Executable: "demo", Home: filepath.Join(root, "home"), Launcher: filepath.Join(root, "demo")}
	policy, _ := evidenceFixture(t, testfixture.SyntheticPreparedExecutable())
	before := testfixture.SnapshotTree(t, root)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	handle := make(chan Transaction, 1)
	done, operation := make(chan error, 1), make(chan error, 1)
	stopped := errors.New("synthetic acquisition stopped")
	go func() {
		done <- WithTransaction(ctx, cfg, evidenceTestErrors, func(tx Transaction) error {
			if err := tx.RequireAbsentHome(); err != nil {
				return err
			}
			if err := tx.OpenEnrollment(); err != nil {
				return err
			}
			go func() {
				operation <- tx.StageEnrollment(ctx, policy, func(context.Context, PreparedPolicy, string) (download.Artifact, signedReleaseManifest, error) {
					close(entered)
					select {
					case <-release:
						return download.Artifact{}, signedReleaseManifest{}, stopped
					case <-ctx.Done():
						return download.Artifact{}, signedReleaseManifest{}, ctx.Err()
					}
				})
			}()
			select {
			case <-entered:
				handle <- tx
				return nil
			case err := <-operation:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	var tx Transaction
	select {
	case tx = <-handle:
	case err := <-done:
		t.Fatalf("exclusion returned before acquisition: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case <-tx.state.closed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := tx.WriteInitialIntent(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("mutation during drain = %v; want os.ErrClosed", err)
	}
	contender := func(Transaction) error { return nil }
	if err := WithTransaction(ctx, cfg, evidenceTestErrors, contender); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Errorf("contender during drain = %v; want EWOULDBLOCK", err)
	}
	close(release)
	if err := <-operation; !errors.Is(err, stopped) {
		t.Errorf("operation = %v; want original acquisition failure", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("exclusion after drain: %v", err)
	}
	if err := WithTransaction(ctx, cfg, evidenceTestErrors, contender); err != nil {
		t.Errorf("contender after drain: %v", err)
	}
	if !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatal("drain did not clean unpublished scratch")
	}
}
