//go:build cgo && !ios

package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

// The root crash suite starts this binary for boundaries that require
// individual engine steps. Public operations still use the root test child.
func TestInstallationCrashChild(t *testing.T) {
	var fixture struct {
		Layout   Layout
		Policy   testfixture.CrashReleasePolicy
		Releases map[string][]byte
	}
	boundary, stop := testfixture.CrashChild(t, &fixture)
	cfg := fixture.Layout
	ctx := t.Context()
	policy := crashPreparedPolicy(fixture.Policy)
	testfixture.DenyNetwork(t)
	transport := testfixture.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		endpoint, ok := strings.CutPrefix(req.URL.String(), "https://api.github.com/repos/example/tools/releases/")
		body, exists := fixture.Releases[endpoint]
		if !ok || !exists {
			t.Fatalf("unexpected release request: %s", req.URL)
		}
		if boundary == "initial_private" && endpoint == "tags/"+policy.Tag {
			return nil, stop()
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	mustWorkspace(t, WithPublication(ctx, cfg, policy, nil, transport, workspacePublicationErrors, nil, func(tx Transaction) error {
		if boundary == "published" {
			return stop()
		}
		record, status, err := tx.Validate(ctx, policy, false)
		mustWorkspace(t, err)
		if status != RecoveryRequired {
			t.Fatalf("after publication: got %v; want RecoveryRequired", status)
		}
		switch boundary {
		case "initial_launcher":
			mustWorkspace(t, tx.activateInitialLauncherForTest(false))
		case "update_switched", "update_confirmed":
			present, err := tx.switchCurrentForTest(record)
			mustWorkspace(t, err)
			if !present {
				t.Fatal("published update target is absent")
			}
			if boundary == "update_confirmed" {
				mustWorkspace(t, tx.confirmIntentForTest(record))
			}
		default:
			t.Fatalf("did not stop at %q", boundary)
		}
		return stop()
	}))
	t.Fatal("crash child returned without being killed")
}

// TestInstallationStagedProofChild checks the actual private tree while the
// public crash child still holds the installation locks.
func TestInstallationStagedProofChild(t *testing.T) {
	if n := len(os.Args); n < 3 || os.Args[n-2] != "--" || os.Args[n-1] != testfixture.StagedProofInvocation {
		t.Skip("only run by the crash recovery tests")
	}
	testfixture.DenyNetwork(t)
	var fixture testfixture.StagedProofFixture
	mustWorkspace(t, json.NewDecoder(os.Stdin).Decode(&fixture))
	dir, err := openDirectory(fixture.Directory)
	mustWorkspace(t, err)
	err = reauthorizeVersion(t.Context(), dir, crashPreparedPolicy(fixture.Policy), evidenceTestErrors)
	mustWorkspace(t, errors.Join(err, dir.Close()))
	fmt.Println(testfixture.StagedProofSuccess)
}

func crashPreparedPolicy(policy testfixture.CrashReleasePolicy) PreparedPolicy {
	return PreparedPolicy{
		Product: policy.Product, Executable: policy.Executable,
		Owner: policy.Owner, Repository: policy.Repository, ReleaseProduct: policy.ReleaseProduct,
		PublicKey: policy.PublicKey, Tag: policy.Tag, ArtifactName: policy.ArtifactName,
		MaxBytes: policy.MaxBytes, Notices: policy.Notices, AssetName: testfixture.InstallAssetName,
	}
}

func (t Transaction) switchCurrentForTest(record Record) (bool, error) {
	tx, err := t.enter()
	if err != nil {
		return false, err
	}
	defer tx.mu.Unlock()
	return tx.switchCurrent(record)
}
