# Security policy

## What the library checks

| Stage | Boundary |
| --- | --- |
| Discovery (`Check`, v0.1.0) | Matches an uploaded asset by name in public GitHub metadata for upgrades. It does not fetch artifact bytes. |
| Integrity (`Download`, v0.2.0) | Checks exact size and SHA-256 against `SHA256SUMS` from the same release. It returns a private temporary file, not an installed update. |
| Authenticity (`DownloadAuthenticated`, v0.2.0) | Requires SHA-256 integrity and a valid Minisign signature by the pinned product key over the manifest and an exact authenticated release identity. |
| Managed installation (`Install`, `Recover`, `Rollback`, v0.3.0) | Authenticates downloads for installation and reauthorizes retained versions offline for recovery or explicit rollback. Does not execute files or back up user data. |
| Offline first installation (`EnrollLocal`, v0.5.0) | Authenticates local release materials against independent consumer policy. Refuses occupied destinations and retains signed evidence for offline recovery. Does not execute files. |
| Asset discovery (`FindUpdate`, v0.6.0) | A reported upload is not authenticated, authorized or necessarily compatible. Concurrent changes can hide entries across pages. |
| Approved upgrade (`Update`, v0.6.0) | Checks the exact active tag under lock before acquiring the approved newer release. Never enrolls or silently substitutes a target. |

With `Download` alone, replacing both uploads allows a matching digest.
A matching name or checksum does not authorize installation or execution.
Consumers must independently establish trust before using an artifact.

Treat tags and asset names as untrusted data, not shell commands or filesystem
paths. [Request and download limits](README.md#download-and-verify-an-artifact)
bound resource use, not the trustworthiness of a release.

Both download operations share the following restrictions.

On Windows, `Download` refuses to start: inherited permissions on a shared
temporary directory may allow other accounts to change a verified file.
`Check` does not create artifact files and is unaffected.

On Unix, `Download` resolves the temporary directory to an absolute path
and checks its components from the root to the leaf without following
symlinks during those checks. Each component must be a directory owned by
root or the process's effective user. Group or other write permission is
allowed only on sticky directories, such as a root-owned sticky `/tmp`.
Sticky mode does not protect against the directory owner.

This check trusts root and other processes running as the same effective
user. It assumes the filesystem enforces Unix ownership, permissions and
sticky-bit semantics. It does not inspect ACLs; use a location where ACLs
or other access controls do not let untrusted users access the file or
replace any path component. Before returning, `Download` checks that the
path still names the file it wrote; it does not remove a detected replacement.
Keep the path in a trusted location until you are done with the file.

## Establish and maintain trust

- Bootstrap the consumer through a trusted distribution channel before running
  its first binary. The library cannot authenticate the program already calling
  it or a key embedded in an untrusted bootstrap. Pin a separate Minisign
  Ed25519 public key for each product, verified independently of the release
  host or local bundle. A key supplied alongside the artifact is not a trust
  anchor. Keep signing secrets away from repositories, build agents and AI tools.
- For planned rotation, ship a bridge consumer authenticated by the old key
  that pins the new key for subsequent releases. Keep the bridge available
  and provide independent instructions for clients that miss it. Each call
  verifies exactly one key; no automatic key discovery or revocation occurs.
- For loss without compromise, restore a protected offline backup or distribute
  a new pin independently. For suspected compromise, stop signing, investigate,
  notify users independently and rebootstrap through an unaffected channel.
  Do not rely on the compromised key to authorize its replacement. Previously
  updated machines may require separate remediation.

Authentication does not establish build provenance or absence of malicious
code. A compromised build can still be signed. A valid older release can be
replayed, and newer releases can be hidden. Neither download enforces freshness,
expiry or a minimum version. Apply a local upgrade policy before use and
protect or recheck the file after handoff. The authenticated result describes
the download, not future contents at that path. The download alone does not
authorize installation.

## Managed installation boundary

The consumer supplies the trusted product, repository, independently pinned
public key and deterministic offline asset naming policy. The installation
record is a layout and transaction record, not a trust root. Neither a record
hash nor a digest for a different asset basename can authorize installed
bytes. Recover and Rollback recheck the retained signed manifests and
archives and compare the exact installed executable and notices with those
archives. Neither fetches missing data. If evidence is contradictory or
missing, keep it and the installation intact for diagnosis. Inspection is
only structural.

[EnrollLocal](README.md#enroll-from-local-release-materials) verifies the signed
manifest and exact archive digest using that same policy, never a key supplied
with the files. It checks for a vacant Home and Launcher under the installation
lock, without adopting, updating or recovering existing layouts. It does not
modify the source files or fall back to HTTP. Recover uses verified
installation evidence, not the source directory.

Install checks that an update is strictly newer than the confirmed local tag;
it does not decide which release to trust next or establish freshness,
expiration, revocation or platform code-signing validity. Changing the pin or
other archive policy may make retained versions unverifiable. Never replace
a pin using data from the installation being recovered.

Use Update rather than Install for consent bound to an exact pair. A stale
source requires new approval. Equality cannot detect A → B → A (ABA),
replacement under the same tag or changes to the previously retained version.
Do not retry discovery to work around an authentication or integrity failure.

Rollback revalidates the explicitly approved active and previous tags under
lock. A valid older signature does not make that version safe to run or its
data format compatible. The consumer must decide whether to approve the
exact pair and manage any migrations or backups. The library changes version
selection only. Recover does not initiate a rollback; it reconciles recorded
intent based on whether the switch already happened.

The macOS ARM64 cgo implementation requires stable, trusted directories
on a writable local APFS volume with ownership enabled. It rejects elevated
operation and extended ACLs in checked entries and uses cooperative locks.
It does not protect from a hostile process running as the same user or root.
A write or cleanup error does not imply the old version is still selected.
Inspect before retrying; successful confirmation is not undone by a later
failure to retire obsolete evidence.

## Reporting a vulnerability

GitHub private vulnerability reporting is not enabled for this repository.
No dedicated private contact is published. Do not post exploit details,
credentials or sensitive data in a public issue or pull request. If you need
a confidential exchange, request a private contact without disclosing the
vulnerability.
