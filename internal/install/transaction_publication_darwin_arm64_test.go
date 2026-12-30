//go:build cgo

package install

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

// Plant the destination during download: enrollment relies on exclusive Home
// publication, while update must detect the collision before recording intent.
func TestInstallationPublicationDownloadCollision(t *testing.T) {
	for _, update := range []bool{false, true} {
		name := "Home"
		if update {
			name = "version"
		}
		t.Run(name, func(t *testing.T) {
			fixture := emptyWorkspaceFixture
			if update {
				fixture = workspaceFixture
			}
			cfg, current, transport := fixture(t)
			target := cfg.Home
			root := filepath.Dir(cfg.Home)
			recordPath := filepath.Join(cfg.Home, "state", "installation.json")
			var recordInfo os.FileInfo
			if update {
				target = filepath.Join(cfg.Home, "versions", "v3.0.0")
				var err error
				recordInfo, err = os.Lstat(recordPath)
				mustWorkspace(t, err)
			}
			before := testfixture.SnapshotTree(t, root)
			policy := current.ForInstallationTag("v3.0.0")
			release := transport(policy)
			var foreign os.FileInfo
			err := WithPublication(t.Context(), cfg, policy, nil, testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.HasSuffix(req.URL.Path, "/assets/1") {
					mustWorkspace(t, os.Mkdir(target, 0700))
					info, err := os.Lstat(target)
					mustWorkspace(t, err)
					foreign = info
				}
				return release.RoundTrip(req)
			}), workspacePublicationErrors, nil, func(Transaction) error { t.Fatal("failed rename entered continuation"); return nil })
			if update {
				var pathErr *os.PathError
				if !errors.As(err, &pathErr) || pathErr.Op != "require vacant installation entry" ||
					pathErr.Path != target || pathErr.Err != os.ErrExist {
					t.Fatalf("publication = %v; want PathError for occupied version %q", err, target)
				}
			} else {
				var linkErr *os.LinkError
				if !errors.As(err, &linkErr) || linkErr.Op != "publish installation entry exclusively" ||
					filepath.Dir(linkErr.Old) != root || !strings.HasPrefix(filepath.Base(linkErr.Old), ".skeleupdate-") ||
					linkErr.New != target || linkErr.Err != syscall.EEXIST {
					t.Fatalf("publication = %v; want exclusive rename LinkError to %q", err, target)
				}
			}
			got, err := os.Lstat(target)
			mustWorkspace(t, err)
			if foreign == nil || !os.SameFile(foreign, got) {
				t.Fatal("foreign destination was replaced")
			}
			after := testfixture.SnapshotTree(t, root)
			delete(after, target)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("download collision changed existing entries, including the installation record")
			}
			if update {
				info, err := os.Lstat(recordPath)
				mustWorkspace(t, err)
				if !os.SameFile(recordInfo, info) {
					t.Fatal("download collision replaced the confirmed record")
				}
			}
		})
	}
}

func TestInstallationPublicationPostIntentCollision(t *testing.T) {
	cfg, current, transport := workspaceFixture(t)
	const pending = "v3.0.0"
	policy := current.ForInstallationTag(pending)
	root := filepath.Dir(cfg.Home)
	before := testfixture.SnapshotTree(t, root)
	target := filepath.Join(cfg.Home, "versions", pending)
	var foreign os.FileInfo
	recordPath := filepath.Join(cfg.Home, "state", "installation.json")
	record, err := ReadRecord(cfg)
	mustWorkspace(t, err)
	intent := record.BeginUpdate(pending)
	err = WithPublication(t.Context(), cfg, policy, nil, transport(policy),
		workspacePublicationErrors, func(intentSynced bool) {
			if !intentSynced {
				return
			}
			mustWorkspace(t, os.Mkdir(target, 0700))
			var err error
			foreign, err = os.Lstat(target)
			mustWorkspace(t, err)
		}, nil)
	var linkErr *os.LinkError
	if !errors.As(err, &linkErr) || linkErr.Op != "publish installation entry exclusively" ||
		filepath.Dir(filepath.Dir(linkErr.Old)) != cfg.Home || !strings.HasPrefix(filepath.Base(filepath.Dir(linkErr.Old)), ".skeleupdate-") ||
		filepath.Base(linkErr.Old) != pending || linkErr.New != target || linkErr.Err != syscall.EEXIST {
		t.Fatalf("post-intent publication = %v; want exclusive rename LinkError to %q", err, target)
	}
	got, err := os.Lstat(target)
	mustWorkspace(t, err)
	if foreign == nil || !os.SameFile(foreign, got) {
		t.Fatal("foreign destination was replaced")
	}
	testfixture.AssertPreparedNames(t, target)
	state, err := ReadRecord(cfg)
	mustWorkspace(t, err)
	if state != intent {
		t.Fatalf("record = %+v; want pending intent %+v", state, intent)
	}
	data, err := os.ReadFile(recordPath)
	mustWorkspace(t, err)
	want := testfixture.BoundRecordBytes(cfg.Product, cfg.Home, cfg.Launcher, cfg.Executable, "v2.0.0", "v1.0.0", pending)
	if string(data) != want {
		t.Fatalf("record = %s; want %s", data, want)
	}
	after := testfixture.SnapshotTree(t, root)
	delete(after, target)
	delete(after, recordPath)
	delete(before, recordPath)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("post-intent collision changed entries other than the pending record")
	}
}
