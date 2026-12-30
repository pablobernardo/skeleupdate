package release_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pablobernardo/skeleupdate/release"
)

func TestParseManifest(t *testing.T) {
	const (
		maxManifest  = 64 << 10
		maxRecord    = 4 << 10
		firstHex     = "0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF"
		secondHex    = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
		firstName    = "z Cafe\u0301.tar.gz"
		secondName   = "z Café.tar.gz"
		firstRecord  = firstHex + "  " + firstName
		secondRecord = secondHex + "  " + secondName
	)
	firstDigest := manifestDigest(t, firstHex)
	secondDigest := manifestDigest(t, secondHex)
	first := release.Artifact{Name: firstName, SHA256: firstDigest}
	second := release.Artifact{Name: secondName, SHA256: secondDigest}

	// The suffix is two bytes, making the boundary sensitive to byte counting.
	longName := strings.Repeat("a", maxRecord-len(firstHex)-2-len("é")) + "é"
	longRecord := firstHex + "  " + longName
	long := release.Artifact{Name: longName, SHA256: firstDigest}

	var fullManifest strings.Builder
	var fullArtifacts []release.Artifact
	for i := range maxManifest / maxRecord {
		name := strconv.Itoa(i) + strings.Repeat("a", maxRecord-len(firstHex)-3-len(strconv.Itoa(i)))
		fullManifest.WriteString(firstHex + "  " + name + "\n")
		fullArtifacts = append(fullArtifacts, release.Artifact{Name: name, SHA256: firstDigest})
	}
	full := fullManifest.String()
	if len(full) != maxManifest || len(longRecord) != maxRecord {
		t.Fatalf("test fixture sizes: manifest = %d, record = %d", len(full), len(longRecord))
	}
	if release.MaxManifestBytes != maxManifest {
		t.Errorf("MaxManifestBytes = %d, want %d", release.MaxManifestBytes, maxManifest)
	}

	for _, tc := range []struct {
		name string
		text string
		want []release.Artifact
	}{
		{"single record without final LF", firstRecord, []release.Artifact{first}},
		{"exact names and declaration order with final LF", firstRecord + "\n" + secondRecord + "\n" + secondHex + "  alpha\n", []release.Artifact{first, second, {Name: "alpha", SHA256: secondDigest}}},
		{"only exact reserved names are excluded", firstHex + "  sha256sums\n" + secondHex + "  SHA256SUMS.minisig.backup", []release.Artifact{{Name: "sha256sums", SHA256: firstDigest}, {Name: "SHA256SUMS.minisig.backup", SHA256: secondDigest}}},
		{"record at byte limit", longRecord + "\n", []release.Artifact{long}},
		{"manifest at byte limit", full, fullArtifacts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.text)
			got, err := release.ParseManifest(data)
			if err != nil {
				t.Fatalf("ParseManifest: %v", err)
			}
			if !bytes.Equal(data, []byte(tc.text)) {
				t.Error("ParseManifest modified the input")
			}
			clear(data)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("artifacts do not match exact names, digests and order: got %d records, want %d", len(got), len(tc.want))
			}
		})
	}

	const (
		invalid1 = "release: invalid manifest record at line 1"
		invalid2 = "release: invalid manifest record at line 2"
	)
	for _, tc := range []struct {
		name    string
		text    string
		wantErr string
	}{
		{"empty manifest", "", "release: empty manifest"},
		{"manifest one byte over limit", full[:len(full)-1] + "a\n", "release: manifest exceeds 65536 bytes"},
		{"record one byte over limit", firstRecord + "\n" + longRecord + "a", invalid2},
		{"manifest with only a blank record", "\n", invalid1},
		{"extra terminal LF creates a blank record", firstRecord + "\n\n", invalid2},
		{"blank record between entries", firstRecord + "\n\n" + secondRecord, invalid2},
		{"CRLF is not normalized", firstRecord + "\r\n", invalid1},
		{"bare CR is not normalized", firstRecord + "\r", invalid1},
		{"non-hex digest", "g" + firstRecord[1:], invalid1},
		{"short digest", firstRecord[1:], invalid1},
		{"long digest", "0" + firstRecord, invalid1},
		{"single separator space", firstHex + " " + firstName, invalid1},
		{"triple separator space", firstHex + "   " + firstName, invalid1},
		{"tab separator", firstHex + "\t\t" + firstName, invalid1},
		{"binary mode", firstHex + " *" + firstName, invalid1},
		{"missing name", firstHex + "  ", invalid1},
		{"trailing space", firstRecord + " ", invalid1},
		{"relative path after valid record", firstRecord + "\n" + secondHex + "  ../another", invalid2},
		{"absolute path", firstHex + "  /another", invalid1},
		{"Windows separator", firstHex + `  dir\another`, invalid1},
		{"drive prefix", firstHex + "  C:another", invalid1},
		{"dot segment", firstHex + "  .", invalid1},
		{"parent segment", firstHex + "  ..", invalid1},
		{"NUL in name", firstHex + "  an\x00other", invalid1},
		{"tab in name", firstHex + "  an\tother", invalid1},
		{"invalid UTF-8", firstHex + "  another\xff", invalid1},
		{"manifest name after valid record", firstRecord + "\n" + secondHex + "  SHA256SUMS", invalid2},
		{"signature name after valid record", firstRecord + "\n" + secondHex + "  SHA256SUMS.minisig", invalid2},
		{"duplicate name with different digest", firstRecord + "\n" + secondRecord + "\n" + secondHex + "  " + firstName, "release: duplicate artifact at line 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.text)
			got, err := release.ParseManifest(data)
			if got != nil || err == nil || err.Error() != tc.wantErr {
				t.Errorf("ParseManifest returned %d artifacts (nil: %t), error %v; want nil, %q", len(got), got == nil, err, tc.wantErr)
			}
			if !bytes.Equal(data, []byte(tc.text)) {
				t.Error("ParseManifest modified rejected input")
			}
		})
	}
}

func manifestDigest(t *testing.T, text string) [sha256.Size]byte {
	t.Helper()
	var digest [sha256.Size]byte
	if n, err := hex.Decode(digest[:], []byte(text)); n != len(digest) || err != nil {
		t.Fatalf("invalid test digest: decoded %d bytes: %v", n, err)
	}
	return digest
}
