//go:build cgo

package skeleupdate

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

func TestInstallationPublicationRecordBound(t *testing.T) {
	cfg, release := publicationFixture(t)
	record := confirmedPublicationFixture(t, cfg, release)
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	dir, err := os.Open(filepath.Join(cfg.Home, "state"))
	mustWorkspace(t, err)
	t.Cleanup(func() { mustWorkspace(t, dir.Close()) })
	// Use a synthetic binding to cross the serialization limit without relying
	// on platform-specific maximum parent paths in this fixture.
	cfg.Home = "/" + strings.Repeat("a/", installationRecordLimit) + "home"
	record.Home, record.Pending = cfg.Home, "v3.0.0"
	err = persistInstallationRecord(cfg, dir, record)
	if !errors.Is(err, ErrInvalidConfig) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatalf("oversized record did not refuse without changes: %v", err)
	}
}
