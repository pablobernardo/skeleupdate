// Package release defines the public distribution contract for SkeleUpdate.
package release

import (
	"errors"
	"strings"

	"github.com/pablobernardo/skeleupdate/internal/authenticity"
	internalrelease "github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

// Identity identifies a GitHub release for the skeleupdate-v1 protocol.
// Owner, Repository, and Product must be nonempty ASCII segments containing
// only letters, digits, dots, underscores, and hyphens. Neither "." nor ".."
// is allowed.
// Tag must be a full SemVer with a lowercase v prefix and no prerelease.
// Build metadata is allowed. All fields are used exactly as supplied.
type Identity struct {
	Owner      string
	Repository string
	Product    string
	Tag        string
}

// TrustedComment returns the exact skeleupdate-v1 trusted comment for identity.
// It returns an empty string and a non-nil error if any field is invalid.
func TrustedComment(identity Identity) (string, error) {
	if !internalrelease.ValidSegment(identity.Owner) {
		return "", errors.New("release: invalid owner")
	}
	if !internalrelease.ValidSegment(identity.Repository) {
		return "", errors.New("release: invalid repository")
	}
	if !internalrelease.ValidSegment(identity.Product) {
		return "", errors.New("release: invalid product")
	}
	if !strings.HasPrefix(identity.Tag, "v") || internalrelease.FullVersion(identity.Tag) != identity.Tag || semver.Prerelease(identity.Tag) != "" {
		return "", errors.New("release: tag must be a full, stable SemVer prefixed with v")
	}
	return authenticity.TrustedComment(identity.Owner, identity.Repository, identity.Product, identity.Tag), nil
}
