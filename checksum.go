package skeleupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxChecksumRecord = 4 << 10

// parseChecksums validates every record, even those for unrelated artifacts.
func parseChecksums(text, assetName string) ([sha256.Size]byte, error) {
	const hexSize = sha256.Size * 2
	var expected, zero [sha256.Size]byte
	seen := make(map[string]bool)
	for number := 1; text != ""; number++ {
		var line string
		line, text, _ = strings.Cut(text, "\n")
		if len(line) > maxChecksumRecord || len(line) <= hexSize+2 || line[hexSize:hexSize+2] != "  " {
			return zero, fmt.Errorf("%w at line %d", ErrInvalidChecksum, number)
		}
		name := line[hexSize+2:]
		var digest [sha256.Size]byte
		if _, err := hex.Decode(digest[:], []byte(line[:hexSize])); err != nil || !validAssetBasename(name) {
			return zero, fmt.Errorf("%w at line %d", ErrInvalidChecksum, number)
		}
		if seen[name] {
			return zero, fmt.Errorf("%w at line %d", ErrAmbiguousChecksum, number)
		}
		seen[name] = true
		if name == assetName {
			expected = digest
		}
	}
	if !seen[assetName] {
		return zero, ErrChecksumNotFound
	}
	return expected, nil
}

func validAssetBasename(name string) bool {
	return name != "" && name != "." && name != ".." && name == strings.TrimSpace(name) &&
		!strings.ContainsAny(name, `/\:`) && utf8.ValidString(name) &&
		strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}
