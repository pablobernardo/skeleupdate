package release

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// MaxChecksumBytes is the size limit at SHA256SUMS input boundaries.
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
	var expected, zero [sha256.Size]byte
	var found bool
	problem, line := parseChecksumRecords(text, false, func(name string, digest [sha256.Size]byte) {
		if name == assetName {
			expected, found = digest, true
		}
	})
	if problem != ChecksumOK {
		return zero, problem, line
	}
	if !found {
		return zero, ChecksumMissing, 0
	}
	return expected, ChecksumOK, 0
}

// VisitManifestRecords visits valid distribution records in declaration order.
// The caller bounds the input and must discard records if validation fails.
func VisitManifestRecords(text string, visit func(string, [sha256.Size]byte)) (ChecksumProblem, int) {
	return parseChecksumRecords(text, true, visit)
}

func parseChecksumRecords(text string, strict bool, visit func(string, [sha256.Size]byte)) (ChecksumProblem, int) {
	const hexSize = sha256.Size * 2
	seen := make(map[string]bool)
	for number := 1; text != ""; number++ {
		var line string
		line, text, _ = strings.Cut(text, "\n")
		if len(line) > maxChecksumRecord || len(line) <= hexSize+2 || line[hexSize:hexSize+2] != "  " {
			return ChecksumInvalid, number
		}
		name := line[hexSize+2:]
		var digest [sha256.Size]byte
		if _, err := hex.Decode(digest[:], []byte(line[:hexSize])); err != nil || !ValidAssetBasename(name) {
			return ChecksumInvalid, number
		}
		if strict && (name == "SHA256SUMS" || name == "SHA256SUMS.minisig") {
			return ChecksumInvalid, number
		}
		if seen[name] {
			return ChecksumDuplicate, number
		}
		seen[name] = true
		visit(name, digest)
	}
	return ChecksumOK, 0
}
