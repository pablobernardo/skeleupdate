//go:build cgo

package skeleupdate

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestInstallationPublicationRecordBound(t *testing.T) {
	cfg, release := publicationFixture(t)
	confirmedPublicationFixture(t, cfg, release)
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	dir, err := os.Open(filepath.Join(cfg.Home, "state"))
	mustWorkspace(t, err)
	t.Cleanup(func() { mustWorkspace(t, dir.Close()) })
	// Use a synthetic binding to cross the serialization limit without relying
	// on platform-specific maximum parent paths in this fixture.
	cfg.Home = "/" + strings.Repeat("a/", 4096) + "home"
	record := installation.InitialPending(installation.Layout(cfg), fixturePrevious).ConfirmIntent().
		BeginUpdate(fixtureActive).ConfirmIntent().BeginUpdate("v3.0.0")
	err = persistInstallationRecord(cfg, dir, record)
	if !errors.Is(err, ErrInvalidConfig) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatalf("oversized record did not refuse without changes: %v", err)
	}
}
