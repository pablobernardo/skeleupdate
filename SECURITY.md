# Security policy

## What the library checks

| Stage | Boundary |
| --- | --- |
| Discovery (`Check`, v0.1.0) | Matches an uploaded asset by name in public GitHub metadata for upgrades. It does not fetch artifact bytes. |
| Integrity (`Download`, unreleased) | Checks exact size and SHA-256 against `SHA256SUMS` from the same release. It returns a private temporary file, not an installed update. |
| Authenticity | Does not verify signatures, publisher identity or provenance. |
| Installation and recovery | Does not extract, execute, install, activate, back up or roll back anything. |

An attacker who can replace both uploads can provide a matching digest.
A matching name or checksum does not authorize installation or execution.
Consumers must independently establish trust before using an artifact.

Treat tags and asset names as untrusted data, not shell commands or filesystem
paths. [Request and download limits](README.md#download-and-verify-an-artifact-unreleased)
bound resource use, not the trustworthiness of a release.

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

## Reporting a vulnerability

GitHub private vulnerability reporting is not enabled for this repository.
No dedicated private contact is published. Do not post exploit details,
credentials or sensitive data in a public issue or pull request. If you need
a confidential exchange, request a private contact without disclosing the
vulnerability.
