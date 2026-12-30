package install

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
	root := t.TempDir()
	path := filepath.Join(root, "state")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "installation.json"), []byte("existing record"), 0600); err != nil {
		t.Fatal(err)
	}
	before := testfixture.SnapshotTree(t, root)
	dir, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dir.Close(); err != nil {
			t.Error(err)
		}
	})
	// Use a synthetic binding to cross the serialization limit without relying
	// on platform-specific maximum parent paths in this fixture.
	cfg := Layout{Product: "demo", Executable: "demo", Launcher: filepath.Join(root, "demo"),
		Home: "/" + strings.Repeat("a/", 4096) + "home"}
	record := InitialPending(cfg, "v1.0.0").confirmIntent().BeginUpdate("v2.0.0").confirmIntent().BeginUpdate("v3.0.0")
	invalidConfig := errors.New("invalid configuration")
	err = persistInstallationRecord(cfg, dir, record, &invalidConfig)
	if !errors.Is(err, invalidConfig) || !reflect.DeepEqual(before, testfixture.SnapshotTree(t, root)) {
		t.Fatalf("oversized record did not refuse without changes: %v", err)
	}
}
