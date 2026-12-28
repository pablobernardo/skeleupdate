# UPDATE-002C — Authenticated artifact downloads
Base ce40de7. Local only. Security-sensitive; installation remains out of scope.

## Specs
S1. Verify the exact SHA256SUMS bytes with aead.dev/minisign v0.4.0, using a consumer-pinned canonical one-line Ed25519 public key. Require modern prehashed ED signatures only. Bound signatures to 4096 bytes. Check the trusted comment only after cryptographic verification. Demonstrate official CLI interoperability with synthetic fixtures.
S2. Resolve SHA256SUMS.minisig alongside the manifest and artifact by exact stable tag in one release. Require unique uploaded assets, distinct positive IDs and bounded sizes. Preserve existing transport restrictions, deadlines and cleanup. Ordinary downloads do not require signatures.
S3. DownloadAuthenticated(ctx, config) requires independent product trust and exact authenticated ASCII identity: skeleupdate-v1 github.com/OWNER/REPOSITORY PRODUCT TAG. Single spaces; compare literally. Product is an ASCII token like a repository name. Match the exact requested basename in the authenticated manifest; the consumer selects its platform. Authenticate before artifact transfer; never refetch the manifest or downgrade. Preserve Check and Download. Return a distinct opaque authenticated result with no exported writable fields, no crypto dependency types and no verification switch.
S4. Validate an external temporary consumer, measure equivalent builds and document signing, trusted bootstrap, rotation, recovery, replay, freshness and limitations. No runtime CLI, installation, release or GitHub changes.

## Tasks
T1 S1 — Internal verifier, qualification and fixtures. Local, pending.
T2 S2 — Bounded signed material acquisition. Local, pending.
T3 S3 — Public operation and identity policy. Local, pending.
T4 S4 — Consumer validation, measurements and guidance. Local, pending.

## Log
L1. Approved direction: independent product signing keys, signed existing checksum manifest, optional immutable releases. No TUF or installation in this increment.
