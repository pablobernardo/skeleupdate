package skeleupdate

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/pablobernardo/skeleupdate/internal/release"
)

// InspectConfig names an installation and its launcher. Product is an ASCII
// segment (letters, digits, dot, underscore or hyphen, but not . or ..).
// Executable is a basename; Home and Launcher are clean absolute paths.
type InspectConfig struct {
	Product    string
	Executable string
	Home       string
	Launcher   string
}

// InstallationStatus describes the observed layout. Zero is reserved for errors.
type InstallationStatus uint8

const (
	// Absent means neither home nor launcher exists.
	Absent InstallationStatus = iota + 1
	// Managed means the registered active layout is coherent.
	Managed
	// RecoveryRequired means a coherent pending transition is recorded.
	RecoveryRequired
	// Inconsistent means an occupied layout contradicts the managed format.
	Inconsistent
)

// InstallationInfo describes the registered versions in a coherent layout.
// Tags reflect the record, not the effective current link during a transition.
// Absent and Inconsistent have no tags.
type InstallationInfo struct {
	Status      InstallationStatus
	ActiveTag   string // Confirmed active tag; empty during initial publication.
	PreviousTag string // Retained previous tag, if one is registered.
}

// Inspect returns the status from InspectInstallation.
func Inspect(cfg InspectConfig) (InstallationStatus, error) {
	info, err := InspectInstallation(cfg)
	return info.Status, err
}

// InspectInstallation checks the supplied locations without discovery, network, locking or
// writes. Supply trusted ancestors for the configured paths and keep all
// directories used as parents, including those within Home, stable during
// inspection. Inspect reads legacy schema 1 and bound schema 2 records.
// It is not a concurrent snapshot, does not verify release evidence, and
// does not authorize execution or mutation. Revalidate before any mutation.
//
// InspectInstallation is supported on macOS and Linux. It returns a zero result
// and an error for invalid configuration or inconclusive checks, including
// unsupported platforms. With an occupied home and no launcher, a record that
// cannot establish initial publication (including an unreadable record) yields
// Inconsistent, not an error.
func InspectInstallation(cfg InspectConfig) (InstallationInfo, error) {
	info, _, err := InspectForUpdate(cfg)
	return info, err
}

// InspectForUpdate returns the same read-only observation and errors as
// InspectInstallation, plus whether the layout is administratively compatible
// with a managed update. Only a Managed layout with a modern record is
// compatible, with or without a retained previous version.
//
// Compatibility does not authorize mutation, verify authenticity, indicate
// that managed installation is available on this platform, or guarantee that
// Install will succeed. On error, info is zero and updateCompatible is false.
func InspectForUpdate(cfg InspectConfig) (info InstallationInfo, updateCompatible bool, err error) {
	if inspectInstallation == nil {
		return InstallationInfo{}, false, errors.ErrUnsupported
	}
	if !release.ValidSegment(cfg.Product) || !release.ValidAssetBasename(cfg.Executable) ||
		!cleanAbsolute(cfg.Home) || !cleanAbsolute(cfg.Launcher) {
		return InstallationInfo{}, false, ErrInvalidConfig
	}
	return inspectInstallation(cfg)
}

func cleanAbsolute(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && strings.IndexByte(path, 0) < 0
}

// Set once at initialization on platforms with the required file-open flags.
var inspectInstallation func(InspectConfig) (InstallationInfo, bool, error)
