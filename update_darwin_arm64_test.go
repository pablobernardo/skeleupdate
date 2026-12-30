//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestUpdateRefusesOccupiedHome(t *testing.T) {
	cfg, requests := installFixture(t, "", "v1.0.0", "v2.0.0")
	mustWorkspace(t, os.WriteFile(cfg.Home, []byte("unrelated contents"), 0600))
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	err := Update(t.Context(), cfg, "v1.0.0", "v2.0.0")
	if !errors.Is(err, ErrUpdateUnavailable) || !errors.Is(err, installation.ErrLayout) {
		t.Errorf("Update = %v; want unavailable with layout cause", err)
	}
	if requests.Load() != 0 || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatalf("rejected Update changed state or sent HTTP: requests=%d", requests.Load())
	}
}

func TestUpdateAuthorization(t *testing.T) {
	const a, b, c = "v1.0.0", "2.0.0", "v3.0.0"
	cfg, requests := installFixture(t, "", a, b, c)
	ctx := t.Context()
	refuse := func(ctx context.Context, from, to string, want error) {
		t.Helper()
		before := requests.Load()
		assertRollbackRefused(t, cfg, want, func() error {
			return Update(ctx, cfg, from, to)
		})
		if got := requests.Load() - before; got != 0 {
			t.Fatalf("rejected %s -> %s made %d HTTP requests", from, to, got)
		}
	}
	refuse(ctx, a, c, ErrUpdateUnavailable)
	refuse(ctx, "", c, ErrInvalidVersion)
	mustWorkspace(t, Install(ctx, cfg, a))
	// Another caller advances the installation after A -> C was approved.
	mustWorkspace(t, Install(ctx, cfg, b))
	assertPublicInstallation(t, cfg.InspectConfig, b, a)
	refuse(ctx, a, c, ErrActiveChanged)
	refuse(ctx, "v"+b, c, ErrActiveChanged)
	for _, target := range []string{"bad", "v3.0.0-rc.1", b, b + "+build", a} {
		refuse(ctx, b, target, ErrInvalidVersion)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	refuse(cancelled, b, c, context.Canceled)

	checkRollbackEvidenceFailures(t, cfg, func(policy InstallConfig) error {
		return Update(ctx, policy, b, c)
	})
	mustWorkspace(t, Update(ctx, cfg, b, c))
	assertPublicInstallation(t, cfg.InspectConfig, c, b)
	testfixture.DenyNetwork(t)
	mustWorkspace(t, Rollback(ctx, cfg, c, b))
	assertPublicInstallation(t, cfg.InspectConfig, b, c)
	if got := requests.Load(); got != 12 {
		t.Fatalf("HTTP requests = %d; want 12", got)
	}
}
