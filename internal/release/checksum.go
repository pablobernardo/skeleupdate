package release

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// MaxChecksumBytes caps the SHA256SUMS manifest in remote and local paths.
const MaxChecksumBytes = 64 << 10

const maxChecksumRecord = 4 << 10

// ChecksumProblem classifies a parse result without choosing a public error.
type ChecksumProblem uint8

const (
	ChecksumOK ChecksumProblem = iota
	ChecksumInvalid
	ChecksumDuplicate
	ChecksumMissing
)

// ParseChecksums validates every record, even those for unrelated artifacts.
// A malformed or duplicate record is reported with its one-based line number.
func ParseChecksums(text, assetName string) ([sha256.Size]byte, ChecksumProblem, int) {
	const hexSize = sha256.Size * 2
	var expected, zero [sha256.Size]byte
	seen := make(map[string]bool)
	for number := 1; text != ""; number++ {
		var line string
		line, text, _ = strings.Cut(text, "\n")
		if len(line) > maxChecksumRecord || len(line) <= hexSize+2 || line[hexSize:hexSize+2] != "  " {
			return zero, ChecksumInvalid, number
		}
		name := line[hexSize+2:]
		var digest [sha256.Size]byte
		if _, err := hex.Decode(digest[:], []byte(line[:hexSize])); err != nil || !ValidAssetBasename(name) {
			return zero, ChecksumInvalid, number
		}
		if seen[name] {
			return zero, ChecksumDuplicate, number
		}
		seen[name] = true
		if name == assetName {
			expected = digest
		}
	}
	if !seen[assetName] {
		return zero, ChecksumMissing, 0
	}
	return expected, ChecksumOK, 0
}
