//go:build darwin || linux

package skeleupdate_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	su "github.com/pablobernardo/skeleupdate"
)

const rollbackFields = `,"previous":"v0.9.0","rollback":true`

func TestInspectRollbackIntent(t *testing.T) {
	for _, tt := range []struct {
		name, fields, published, current, launcher string
		want                                       su.InstallationStatus
	}{
		{"before switch", rollbackFields, "AC", "v1.2.3", "", su.RecoveryRequired},
		{"after switch", rollbackFields, "AC", "v0.9.0", "", su.RecoveryRequired},
		{"previous selected without intent", `,"previous":"v0.9.0"`, "AC", "v0.9.0", "", su.Inconsistent},
		{"unregistered current", rollbackFields, "ABC", "v2.0.0", "", su.Inconsistent},
		{"missing active after switch", rollbackFields, "C", "v0.9.0", "", su.Inconsistent},
		{"missing previous before switch", rollbackFields, "A", "v1.2.3", "", su.Inconsistent},
		{"missing launcher", rollbackFields, "AC", "v1.2.3", "absent", su.Inconsistent},
		{"without previous tag", `,"rollback":true`, "A", "v1.2.3", "", su.Inconsistent},
		{"also pending update", `,"previous":"v0.9.0","pending":"v2.0.0","rollback":true`, "ABC", "v1.2.3", "", su.Inconsistent},
		{"false must be omitted", `,"previous":"v0.9.0","rollback":false`, "AC", "v1.2.3", "", su.Inconsistent},
		{"null must be omitted", `,"previous":"v0.9.0","rollback":null`, "AC", "v1.2.3", "", su.Inconsistent},
		{"non-boolean marker", `,"previous":"v0.9.0","rollback":"true"`, "AC", "v1.2.3", "", su.Inconsistent},
		{"duplicate marker", rollbackFields + `,"rollback":true`, "AC", "v1.2.3", "", su.Inconsistent},
		{"out of order", `,"rollback":true,"previous":"v0.9.0"`, "AC", "v1.2.3", "", su.Inconsistent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := schema2Layout(t, tt.published, tt.current, tt.launcher, "")
			record := bindRecord(strings.TrimSuffix(boundRecord, "}")+tt.fields+"}", cfg)
			want := su.InstallationInfo{Status: tt.want}
			if tt.want == su.RecoveryRequired {
				want.ActiveTag, want.PreviousTag = "v1.2.3", "v0.9.0"
			}
			assertSchema2Inspection(t, cfg, record, want)
		})
	}
}

func TestMutationRejectsRollbackIntent(t *testing.T) {
	// The download path requires a standard transport; leave it unavailable
	// so a regression cannot make a request outside this fixture.
	transport := http.DefaultTransport
	http.DefaultTransport = nil
	t.Cleanup(func() { http.DefaultTransport = transport })

	const newTag = "v3.0.0"
	for _, tt := range []struct{ name, current string }{
		{"before switch", "v1.2.3"}, {"after switch", "v0.9.0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := schema2Layout(t, "AC", tt.current, "", "")
			record := bindRecord(strings.TrimSuffix(boundRecord, "}")+rollbackFields+"}", cfg)
			if err := os.WriteFile(filepath.Join(cfg.Home, "state", "installation.json"), []byte(record), 0600); err != nil {
				t.Fatal(err)
			}
			policy := su.InstallConfig{
				InspectConfig: cfg, Owner: "example", Repository: "demo", PublicKey: "unused",
				AssetName: func(tag, platform string) string {
					if tag != newTag || platform != "darwin_arm64" {
						t.Errorf("unexpected evidence reauthorization for %q on %q", tag, platform)
					}
					return "demo.tar.gz"
				},
			}
			root := filepath.Dir(cfg.Home)
			before := inspectTree(t, root)
			for _, op := range []struct {
				name string
				run  func() error
			}{
				{"Install", func() error { return su.Install(t.Context(), policy, newTag) }},
				{"Recover", func() error { return su.Recover(t.Context(), policy) }},
			} {
				err := op.run()
				if after := inspectTree(t, root); !reflect.DeepEqual(before, after) {
					t.Fatalf("%s changed the layout: before = %v; after = %v", op.name, before, after)
				}
				if errors.Is(err, errors.ErrUnsupported) {
					t.Skipf("%s: %v", op.name, err)
				}
				if err == nil || err.Error() != "skeleupdate: inconsistent installation layout" {
					t.Errorf("%s = %v; want layout rejection before evidence reauthorization", op.name, err)
				}
			}
		})
	}
}
