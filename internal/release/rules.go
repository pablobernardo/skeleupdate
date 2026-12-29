// Package release defines shared release input and checksum manifest rules.
package release

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/mod/semver"
)

// FullVersion returns the v-prefixed form for semver, or an empty string on failure.
func FullVersion(version string) string {
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	core := version
	if end := strings.IndexAny(version, "-+"); end >= 0 {
		core = version[:end]
	}
	// x/mod/semver also accepts vMAJOR and vMAJOR.MINOR; require all three parts.
	if strings.Count(core, ".") != 2 || !semver.IsValid(version) {
		return ""
	}
	return version
}

// ValidSegment reports whether s is a non-dot ASCII path segment.
func ValidSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.", r)) {
			return false
		}
	}
	return true
}

// ValidAssetBasename reports whether name is a printable distribution basename.
func ValidAssetBasename(name string) bool {
	return name != "" && name != "." && name != ".." && name == strings.TrimSpace(name) &&
		!strings.ContainsAny(name, `/\:`) && utf8.ValidString(name) &&
		strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}
