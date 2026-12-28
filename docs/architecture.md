# Discovery and verified download

`Check` compares the installed version with the highest stable tag and, for
an upgrade, verifies the requested asset is listed. In v0.2.0, `Download`
checks SHA-256 for an exact tag; `DownloadAuthenticated` also requires a
valid Minisign signature and matching release identity. The consumer owns scheduling,
presentation, the decision to download and any use of the returned file.

## Package boundary

Consumers import only `github.com/pablobernardo/skeleupdate`.
The root package depends on [internal/github](../internal/github/releases.go),
never the reverse. The adapter owns the GitHub wire format and HTTP requests.
The root uses its decoded release data directly, keeping JSON out of selection
without a second release model or a provider interface.

## From Check to Result

1. [Check](../check.go) checks the context, validates repository path segments,
   requires an asset selector and rejects invalid installed versions before I/O.
2. The adapter builds requests against the public GitHub API. It uses pagination
   headers as signals, never as request destinations. A full page without a
   terminal indication triggers another request within the [limits](../README.md#selection-and-limits).
3. The adapter rejects oversized pages, malformed JSON and missing required
   release or asset fields. It maps HTTP 429 and rate-limited 403 responses to
   the public rate-limit error without exposing the diagnostic body.
4. [Selection](../selection.go) compares eligible versions using
   `golang.org/x/mod/semver`. It keeps the original tag for asset naming:
   normalizing a tag for comparison must not change the expected filename.
5. The caller receives a [typed result or an error](../README.md#interpret-the-result),
   never a recommendation based on a failed page.

## From Download to a verified temporary file

1. The adapter looks up the exact stable tag and matches unique uploaded
   artifact and checksum assets. Metadata is bounded to 2 MiB with no
   redirects.
2. The adapter requests each asset by its ID. Asset bytes can redirect up to
   three times, only to the HTTPS distribution host
   `release-assets.githubusercontent.com`. It bounds and closes responses
   and verifies the byte counts against metadata.
3. The root package validates all checksum records before requesting
   artifact bytes. It streams the artifact into an exclusively created,
   private temporary file, hashing as it writes. File names from GitHub
   never determine the local path.
4. Only a matching digest and successful close transfer ownership to the
   caller. Failure returns no artifact and attempts cleanup; a cleanup
   failure is reported alongside the original error.

## Authenticated download

[DownloadAuthenticated](../authenticated.go) uses the same deadline, checksum
parser, streaming and file handoff as Download. It selects a different manifest
lookup before any temporary file is created:

1. Resolve three distinct uploaded asset IDs in one exact-tag lookup. Fetch
   the bounded signature and manifest, never the main archive first.
2. [The internal verifier](../internal/authenticity/verify.go) restricts the
   signature profile and uses `aead.dev/minisign` to verify the exact bytes
   and trusted comment. The untrusted comment has no authority.
3. Compare the authenticated identity literally with the configured repository,
   product and tag. Feed the same manifest bytes to the checksum parser.
   Only successful handoff produces a nonzero opaque authenticated result.

All calls leave GitHub metadata untrusted. See the [security boundary](../SECURITY.md).

## Private preparation (internal only)

The payload-only path lends a validated payload to a synchronous internal
callback. It does not publish or retain the payload, execute code, change
the active installation, or write new installation metadata.

1. For an existing managed installation, lock Home and revalidate the layout
   and access before creating a private workspace on its volume. This path
   requires Darwin ARM64 with the cgo ACL bridge, an ordinary user, a local
   writable APFS volume with ownership enabled, and trusted, stable
   ancestors. It rejects extended ACLs, including inheritable entries, and
   does not repair permissions or ownership. Exclusion is cooperative, not
   protection against a hostile process running as the same user.
2. Authenticate the exact release into that workspace. The consumer supplies
   the product, repository, pinned key, original tag and naming convention
   for `darwin_arm64`; neither the installation record nor release metadata
   supplies trust policy. The signed manifest must cover that exact basename.
   The download limit is capped at the extraction limit (32 MiB).
3. Recheck the archive bytes and extract only the expected executable and
   notices from bounded flat gzip USTAR into a separate private payload
   directory. Require a thin little-endian ARM64 Mach-O executable with an
   explicit macOS build-version command. This bounded header check does not
   verify that macOS will load or run the file.
4. Lend the payload only after validation. The callback must finish all use
   before returning. Workspace cleanup runs under the lock on success and
   failure; cleanup errors are reported. The downloader retains its
   cancellation contract for blocked temporary-file setup.

### Installation evidence and offline reauthorization

The separate Darwin ARM64 installation preparation path stages a version in
a caller-owned private workspace. It reuses the authenticated download and
archive parser, and adds a fixed `.skeleupdate-evidence` directory (mode
0700) inside the unpublished version. It contains the original
`SHA256SUMS`, `SHA256SUMS.minisig`, and the same verified compressed bytes
used for extraction (`archive.tar.gz`), each mode 0600. The archive costs at
most 32 MiB per version, plus the bounded manifest and signature. Keeping
the archive avoids relying on unsigned hashes of extracted files. Public
downloads and payload-only preparation do not retain this evidence.

The read-only reauthorization helper takes an open parent directory and
trusted consumer policy for the exact tag. It verifies the manifest
signature and identity, checks the exact Darwin ARM64 asset digest, parses
the retained archive under the same limits, and compares every executable
and notice byte with that archive. It checks exact layout and modes,
rejects symlinks, hardlinked files and extended ACLs, checks owner and APFS
volume, and checks the executable's Mach-O framing. It has no transport or
network fallback. A missing or contradictory entry is an error, not a cue
to repair the tree.

The caller supplies stable trusted ancestors and holds exclusion from
validation through any subsequent use. The caller owns workspace cleanup on
success and failure. Neither evidence helper executes or publishes files.

### Locked pending publication (internal only)

The Darwin ARM64 publication transaction checks physical direct parents of
Home and Launcher for ordinary-user ownership, write access without group
or other writers, no extended ACLs, and one writable local APFS volume with
ownership enabled. The caller supplies stable trusted ancestors, including
those above the checked parents. The nonblocking Home-parent lock precedes
any occupancy decision; the Home inode lock precedes staging or publication
and stays held through the synchronous continuation and cleanup. Existing
payload-only preparation uses the same Home inode lock. Exclusion is
cooperative, not protection from a hostile process running as the same user.

- Enrollment stages a complete private sibling Home with signed version
  evidence, the initial pending record and `current`. It publishes that inode
  with Darwin's exclusive rename and leaves Launcher absent.
- Update requires a confirmed, bound schema 2 installation, reauthorizes
  the active and any retained previous version offline, and requires a
  strictly newer stable tag and a vacant destination. It syncs the staged
  version and persists the bounded pending record by atomic replacement before
  exclusively publishing the version. It leaves `current`, Launcher, and all
  existing version and user data in place.

Record writes sync the new file and its directory. Publication syncs the
prepared files and relevant directories and reports sync failures; it makes
no power-loss durability guarantee. Once a record or version becomes visible,
a subsequent failure does not roll it back. Only scratch owned by this attempt
is cleaned up; other staging and unregistered versions are not adopted or
pruned. No file is executed. Activation, confirmation, and recovery are
separate steps; the transaction can lend its still-locked scope to later
activation, and its offline validator uses the same layout rules for pending
states without reconciling them.

## Installation record and inspection

[Inspect](../README.md#inspect-a-managed-installation) reads legacy schema 1
and canonical schema 2. Schema 2 binds the record to the supplied product,
home, launcher, and executable. Its confirmed tag, optional previous tag,
and optional pending tag describe intent; the exact `current` link is the
effective selection. An initial pending record has no confirmed tag. A
pending update can be observed before publication, after publication but
before switching `current`, or after switching but before confirmation.
Only initial publication permits a missing launcher. If the launcher is
absent and inspection cannot read or validate the record as initial
publication, the occupied home is inconsistent. An exact launcher does not
suppress record read errors. Inspection does not adopt staging or
reconcile these states.

Schema 2 carries no key, hash, or evidence path. Inspect neither reads
offline evidence nor authorizes action. Future Install and Recover must
require reauthorization before using retained versions, even when the
layout is structurally coherent. A future explicit rollback must verify
the retained target under its applicable trusted policy. Authenticity
alone is not freshness, and crash recovery is not explicit rollback.
