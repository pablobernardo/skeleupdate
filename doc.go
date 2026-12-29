// Package skeleupdate discovers stable GitHub releases, downloads artifacts
// and manages local installations on supported systems.
//
// # Choosing a release
//
// [Check] compares the current version with the highest stable release.
// [FindUpdate] looks for a strictly newer stable release with the requested
// asset. Discovery neither authenticates the release nor installs it.
//
// # Downloading an artifact
//
// [Download] checks the artifact against the published checksums.
// [DownloadAuthenticated] also verifies the signed manifest against the
// caller's trusted key and expected release identity.
//
// # Managing an installation
//
// [Inspect] reports administrative status. [InspectInstallation] includes
// version tags. [InspectForUpdate] also reports whether the layout is
// administratively compatible with a managed update, not platform support.
// Managed changes require macOS on ARM64 with cgo and compatible local APFS.
//
// Use [Install] for a managed installation or [EnrollLocal] to enroll from
// local release files. [Update] checks the expected active tag under lock.
// [Recover] resolves interrupted work offline. [Rollback] switches to a
// retained version.
//
// The application decides product and data compatibility, supplies trusted
// configuration and obtains authorization for changes.
package skeleupdate
