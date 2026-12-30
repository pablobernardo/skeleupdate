package release_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"

	"github.com/pablobernardo/skeleupdate/release"
)

func ExampleParseManifest() {
	digest := sha256.Sum256([]byte("synthetic archive"))
	manifest := fmt.Appendf(nil, "%x  archive.tar.gz\n", digest)
	artifacts, err := release.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	fmt.Println(artifacts[0].Name)
	// Output: archive.tar.gz
}

func ExampleTrustedComment() {
	comment, err := release.TrustedComment(release.Identity{
		Owner: "example", Repository: "tools", Product: "demo", Tag: "v1.2.3+Build.7",
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(comment)
	// Output: skeleupdate-v1 github.com/example/tools demo v1.2.3+Build.7
}

func ExampleVerifyManifest() {
	// These reads are only for fixed, checked-in synthetic fixtures. Bound
	// reads of untrusted inputs with MaxManifestBytes and MaxSignatureBytes.
	readFixture := func(name string) []byte {
		data, err := os.ReadFile("../internal/authenticity/testdata/" + name)
		if err != nil {
			panic(err)
		}
		return data
	}
	// Use a separately pinned public key, not one from the release materials.
	pinnedKey := strings.Split(string(readFixture("test.pub")), "\n")[1]
	artifacts, err := release.VerifyManifest(readFixture("SHA256SUMS"), readFixture("modern"), pinnedKey, release.Identity{
		Owner: "example", Repository: "tools", Product: "demo", Tag: "v1.2.3",
	})
	if err != nil {
		panic(err)
	}
	// Check any local artifact's bytes against its listed digest separately.
	fmt.Println("Authenticated manifest entry:", artifacts[0].Name)
	// Output: Authenticated manifest entry: archive.tar.gz
}
