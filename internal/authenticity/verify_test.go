package authenticity_test

import (
	"os"
	"strings"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/authenticity"
)

// Fixtures were signed by Minisign 0.12 with a disposable key (-S and -Sl).
func TestVerify(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	key := strings.Split(read("test.pub"), "\n")[1]
	manifest, sig := read("SHA256SUMS"), read("modern")
	for _, tt := range []struct {
		name, key, data, sig string
		want                 bool
	}{
		{"official", key, manifest, sig, true},
		{"legacy", key, manifest, read("legacy"), false},
		{"altered manifest", key, manifest + "\n", sig, false},
		{"altered comment", key, manifest, strings.Replace(sig, "demo", "fake", 1), false},
		{"untrusted comment", key, manifest, "untrusted comment: fake\n" + strings.SplitN(sig, "\n", 2)[1], true},
		{"malformed key", "invalid", manifest, sig, false},
		{"trailing key data", key + "\nextra", manifest, sig, false},
		{"malformed signature", key, manifest, "invalid", false},
		{"oversize", key, manifest, "untrusted comment: " + strings.Repeat("a", 4096) + "\n" + strings.SplitN(sig, "\n", 2)[1], false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := authenticity.Verify(tt.key, []byte(tt.data), []byte(tt.sig), "example", "tools", "demo", "v1.2.3"); got != tt.want {
				t.Fatalf("Verify = %t, want %t", got, tt.want)
			}
		})
	}
}
