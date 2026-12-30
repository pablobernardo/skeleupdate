//go:build cgo

package skeleupdate

// Independent on-disk fixture names; changes to the engine must not change them.
const (
	preparedEvidenceDir = ".skeleupdate-evidence"
	preparedManifest    = "SHA256SUMS"
	preparedSignature   = "SHA256SUMS.minisig"
	preparedArchive     = "archive.tar.gz"
)
