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
	const identity = "skeleupdate-v1 github.com/example/tools demo v1.2.3"
	for _, tt := range []struct{ name, key, data, sig, want string }{
		{"official", key, manifest, sig, identity},
		{"legacy", key, manifest, read("legacy"), ""},
		{"altered manifest", key, manifest + "\n", sig, ""},
		{"altered comment", key, manifest, strings.Replace(sig, "demo", "fake", 1), ""},
		{"untrusted comment", key, manifest, "untrusted comment: fake\n" + strings.SplitN(sig, "\n", 2)[1], identity},
		{"malformed key", "invalid", manifest, sig, ""},
		{"trailing key data", key + "\nextra", manifest, sig, ""},
		{"malformed signature", key, manifest, "invalid", ""},
		{"oversize", key, manifest, "untrusted comment: " + strings.Repeat("a", 4096) + "\n" + strings.SplitN(sig, "\n", 2)[1], ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := authenticity.Verify(tt.key, []byte(tt.data), []byte(tt.sig))
			if got != tt.want || ok != (tt.want != "") {
				t.Fatalf("got %q, %t", got, ok)
			}
		})
	}
}
