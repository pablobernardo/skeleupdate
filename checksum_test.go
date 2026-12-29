package skeleupdate

import (
	"errors"
	"fmt"
	"testing"
)

const (
	fixtureDigest = "87d4d7c9766d8fb63f6af1a76885979c3e485a8613a69beb027332d32c63c809"
	fixtureName   = "skelefoo_v0.2.0_darwin_arm64.tar.gz"
	fixtureLine   = fixtureDigest + "  " + fixtureName
)

func TestChecksumErrors(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       error
		line       int
	}{
		{"missing record", "", ErrChecksumNotFound, 0},
		{"malformed record", fixtureLine + "\nbad record", ErrInvalidChecksum, 2},
		{"duplicate record", fixtureLine + "\n" + fixtureLine, ErrAmbiguousChecksum, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseChecksums(tc.text, fixtureName)
			if tc.line == 0 {
				if err != tc.want {
					t.Errorf("error = %v; want sentinel %v", err, tc.want)
				}
			} else if errors.Unwrap(err) != tc.want || err.Error() != fmt.Sprintf("%v at line %d", tc.want, tc.line) {
				t.Errorf("error = %v; want %v wrapped at line %d", err, tc.want, tc.line)
			}
		})
	}
}
