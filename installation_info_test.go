//go:build darwin || linux

package skeleupdate_test

import (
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
