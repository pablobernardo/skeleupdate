package release

import (
	"encoding/hex"
	"strings"
	"testing"
)

const (
	fixtureDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	fixtureName   = "demo_1.2.3_darwin_arm64.tar.gz"
	fixtureLine   = fixtureDigest + "  " + fixtureName
)

func TestParseChecksums(t *testing.T) {
	other := fixtureDigest + "  other archive.tar.gz"
	boundary := fixtureDigest + "  " + strings.Repeat("a", 4096-66)
	var oversized strings.Builder
	for i := 0; i < 16; i++ {
		oversized.WriteString(boundary[:len(boundary)-1])
		oversized.WriteByte('b' + byte(i))
		oversized.WriteByte('\n')
	}
	oversized.WriteString(fixtureLine)
	for _, tc := range []struct {
		name, text string
		want       ChecksumProblem
		line       int
	}{
		{"single record with final LF", fixtureLine + "\n", ChecksumOK, 0},
		{"multiple, uppercase hex, last line without LF", other + "\n" + strings.ToUpper(fixtureDigest) + "  " + fixtureName, ChecksumOK, 0},
		{"record at limit", fixtureLine + "\n" + boundary + "\n", ChecksumOK, 0},
		{"record beyond limit", fixtureLine + "\n" + boundary + "a", ChecksumInvalid, 2},
		{"missing", other, ChecksumMissing, 0},
		{"empty manifest", "", ChecksumMissing, 0},
		{"unrelated reserved names", fixtureLine + "\n" + fixtureDigest + "  SHA256SUMS\n" + fixtureDigest + "  SHA256SUMS.minisig", ChecksumOK, 0},
		{"no parser-wide byte limit", oversized.String(), ChecksumOK, 0},
		{"case-sensitive name", fixtureDigest + "  " + strings.ToUpper(fixtureName), ChecksumMissing, 0},
		{"duplicate requested entry", fixtureLine + "\n" + fixtureLine, ChecksumDuplicate, 2},
		{"duplicate unrelated entry", other + "\n" + fixtureLine + "\n" + other, ChecksumDuplicate, 3},
		{"blank record", fixtureLine + "\n\n", ChecksumInvalid, 2},
		{"non-hex", "g" + fixtureLine[1:], ChecksumInvalid, 1},
		{"short digest", fixtureLine[1:], ChecksumInvalid, 1},
		{"single separator", fixtureDigest + " " + fixtureName, ChecksumInvalid, 1},
		{"triple separator", fixtureDigest + "   " + fixtureName, ChecksumInvalid, 1},
		{"binary mode", fixtureDigest + " *" + fixtureName, ChecksumInvalid, 1},
		{"no basename", fixtureDigest + "  ", ChecksumInvalid, 1},
		{"trailing space", fixtureLine + " ", ChecksumInvalid, 1},
		{"relative path after matching entry", fixtureLine + "\n" + fixtureDigest + "  ../another", ChecksumInvalid, 2},
		{"absolute path", fixtureDigest + "  /another", ChecksumInvalid, 1},
		{"Windows path", fixtureDigest + `  dir\another`, ChecksumInvalid, 1},
		{"drive prefix", fixtureDigest + "  C:another", ChecksumInvalid, 1},
		{"dot segment", fixtureDigest + "  ..", ChecksumInvalid, 1},
		{"control character", fixtureDigest + "  another\x00", ChecksumInvalid, 1},
		{"CRLF record", fixtureLine + "\r\n", ChecksumInvalid, 1},
		{"invalid UTF-8", fixtureDigest + "  another\xff", ChecksumInvalid, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, problem, line := ParseChecksums(tc.text, fixtureName)
			want := fixtureDigest
			if tc.want != ChecksumOK {
				want = strings.Repeat("0", 64)
			}
			if problem != tc.want || line != tc.line || hex.EncodeToString(got[:]) != want {
				t.Fatalf("digest = %x, problem = %v, line = %d; want %s, %v, %d", got, problem, line, want, tc.want, tc.line)
			}
		})
	}
}
