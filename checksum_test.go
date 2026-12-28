package skeleupdate

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

const (
	fixtureDigest = "87d4d7c9766d8fb63f6af1a76885979c3e485a8613a69beb027332d32c63c809"
	fixtureName   = "skelefoo_v0.2.0_darwin_arm64.tar.gz"
	fixtureLine   = fixtureDigest + "  " + fixtureName
)

func TestParseChecksums(t *testing.T) {
	other := fixtureDigest + "  other archive.tar.gz"
	boundary := fixtureDigest + "  " + strings.Repeat("a", 4096-66)
	for _, tc := range []struct {
		name, text string
		want       error
	}{
		{"SkeleFoo v0.2.0", fixtureLine + "\n", nil},
		{"multiple, uppercase hex, last line without LF", other + "\n" + strings.ToUpper(fixtureDigest) + "  " + fixtureName, nil},
		{"record at limit", fixtureLine + "\n" + boundary + "\n", nil},
		{"record beyond limit", fixtureLine + "\n" + boundary + "a", ErrInvalidChecksum},
		{"missing", other, ErrChecksumNotFound},
		{"empty manifest", "", ErrChecksumNotFound},
		{"case-sensitive name", fixtureDigest + "  " + strings.ToUpper(fixtureName), ErrChecksumNotFound},
		{"duplicate requested entry", fixtureLine + "\n" + fixtureLine, ErrAmbiguousChecksum},
		{"duplicate unrelated entry", other + "\n" + fixtureLine + "\n" + other, ErrAmbiguousChecksum},
		{"blank record", fixtureLine + "\n\n", ErrInvalidChecksum},
		{"non-hex", "g" + fixtureLine[1:], ErrInvalidChecksum},
		{"short digest", fixtureLine[1:], ErrInvalidChecksum},
		{"single separator", fixtureDigest + " " + fixtureName, ErrInvalidChecksum},
		{"triple separator", fixtureDigest + "   " + fixtureName, ErrInvalidChecksum},
		{"binary mode", fixtureDigest + " *" + fixtureName, ErrInvalidChecksum},
		{"no basename", fixtureDigest + "  ", ErrInvalidChecksum},
		{"trailing space", fixtureLine + " ", ErrInvalidChecksum},
		{"relative path after matching entry", fixtureLine + "\n" + fixtureDigest + "  ../another", ErrInvalidChecksum},
		{"absolute path", fixtureDigest + "  /another", ErrInvalidChecksum},
		{"Windows path", fixtureDigest + `  dir\another`, ErrInvalidChecksum},
		{"drive prefix", fixtureDigest + "  C:another", ErrInvalidChecksum},
		{"dot segment", fixtureDigest + "  ..", ErrInvalidChecksum},
		{"control character", fixtureDigest + "  another\x00", ErrInvalidChecksum},
		{"CRLF record", fixtureLine + "\r\n", ErrInvalidChecksum},
		{"invalid UTF-8", fixtureDigest + "  another\xff", ErrInvalidChecksum},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseChecksums(tc.text, fixtureName)
			want := fixtureDigest
			if tc.want != nil {
				want = strings.Repeat("0", 64)
			}
			if !errors.Is(err, tc.want) || hex.EncodeToString(got[:]) != want {
				t.Fatalf("digest = %x, err = %v; want %s, %v", got, err, want, tc.want)
			}
		})
	}
}
