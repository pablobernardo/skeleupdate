# SkeleUpdate

[![Go CI](https://github.com/pablobernardo/skeleupdate/actions/workflows/ci.yml/badge.svg)](https://github.com/pablobernardo/skeleupdate/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pablobernardo/skeleupdate)](https://github.com/pablobernardo/skeleupdate/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/pablobernardo/skeleupdate.svg)](https://pkg.go.dev/github.com/pablobernardo/skeleupdate)

SkeleUpdate is a Go library that compares an installed version with the
highest stable release of a public GitHub repository. For an upgrade, it
checks that the exact asset you expect is listed as uploaded. Choose a download policy:

- `Download` requires SHA-256 integrity, not publisher authentication.
- [DownloadAuthenticated](#authenticate-a-release) requires both SHA-256
  integrity and Minisign authentication. It never falls back to `Download`.

Neither download operation installs or executes the file. Managed updates were
introduced in v0.3.0. Use [inspection](#inspect-a-managed-installation) on macOS or Linux.
[Managed installation](#install-and-recover-a-managed-installation),
[offline first installation](#enroll-from-local-release-materials), recovery and
[explicit rollback](#explicit-rollback-to-the-retained-version) require macOS
ARM64, cgo and a writable local APFS volume with ownership enabled.
Your application controls configuration, trust, approval and data compatibility.

[Documentation](docs/README.md) · [Security](SECURITY.md) · [Changelog](CHANGELOG.md)

## Install

Use Go 1.27.5 or later. Check [GitHub Releases](https://github.com/pablobernardo/skeleupdate/releases)
for published versions. To pin v0.7.0, choose the package you need:

**Discovery, download and managed installation:** [root Go reference](https://pkg.go.dev/github.com/pablobernardo/skeleupdate) · [standalone example](#check-for-an-update)

```sh
go get github.com/pablobernardo/skeleupdate@v0.7.0
```

**Offline manifest validation and authentication:** [release Go reference](https://pkg.go.dev/github.com/pablobernardo/skeleupdate/release) · [standalone example](#validate-release-materials-offline)

```sh
go get github.com/pablobernardo/skeleupdate/release@v0.7.0
```

Both commands pin the same module. The root package is also available in
v0.6.1, but that version does not contain `release`.

## Choose an operation

| What does the caller need? | Operation |
| --- | --- |
| Compare with the highest stable release, even if its asset is missing | [Check](#check-for-an-update) returns a status or an error, not an older candidate. |
| Find the highest newer stable tag with the exact uploaded asset | [FindUpdate](#find-the-highest-newer-release-with-an-asset) can skip a release only after confirming absence. |
| Inspect an installation before asking for approval | [InspectForUpdate](#inspect-a-managed-installation) reports tags and administrative compatibility, not authority to write. |
| Validate or authenticate a manifest already in memory | [release](#validate-release-materials-offline) returns the listed artifacts without reading or installing them. |
| Enroll an empty destination from trusted local materials | [EnrollLocal](#enroll-from-local-release-materials) works offline and never updates. |
| Allow either remote enrollment or an upgrade to an exact tag | [Install](#install-and-recover-a-managed-installation) does not bind approval to a particular source version. |
| Upgrade an existing installation from an approved source tag | [Update](#install-and-recover-a-managed-installation) checks the exact pair under lock. |
| Reconcile an interrupted transition offline | [Recover](#install-and-recover-a-managed-installation) does not start a new update or rollback. |
| Exchange the active and retained versions offline | [Rollback](#explicit-rollback-to-the-retained-version) requires separate approval of that exact pair. |

For an automatic upgrade, inspect the active tag, discover a candidate,
check product and data compatibility, then ask for approval. Pass the approved
tags unchanged to `Update`. For an explicit target, skip discovery.
See the [compilable examples](example_test.go).

## Check for an update

This example queries SkeleFoo for a macOS ARM64 archive. Supply your own
repository, installed version and asset naming convention. No token is needed.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/pablobernardo/skeleupdate"
)

func main() {
	result, err := skeleupdate.Check(context.Background(), skeleupdate.Config{
		Owner:          "pablobernardo",
		Repository:     "skelefoo",
		CurrentVersion: "v0.1.0",
		AssetName: func(tag string) string {
			return "skelefoo_" + tag + "_darwin_arm64.tar.gz"
		},
	})
	if errors.Is(err, skeleupdate.ErrRateLimited) {
		log.Print("GitHub rate limit reached; check again later")
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	switch result.Status {
	case skeleupdate.UpdateAvailable:
		fmt.Println("Update available:", result.LatestVersion, result.AssetName)
	case skeleupdate.UpToDate:
		fmt.Println("Up to date:", result.CurrentVersion)
	case skeleupdate.Ahead:
		fmt.Println("Installed version is ahead of", result.LatestVersion)
	}
}
```

## Interpret the result

On success, `CurrentVersion` preserves your input and `LatestVersion` is the
original GitHub tag. `Status` compares their SemVer precedence:

| Status | Installed version | Result.AssetName |
| --- | --- | --- |
| `UpdateAvailable` | Older | Exact uploaded name |
| `UpToDate` | Equal | Empty |
| `Ahead` | Newer | Empty |

On failure, `Check` returns a zero `Result`. Zero is not a valid status.
Use `errors.Is` rather than matching error messages.

| Error | Meaning |
| --- | --- |
| `ErrInvalidConfig` | Invalid owner or repository segment, or nil asset selector |
| `ErrInvalidVersion` | Installed version is not a full SemVer |
| `ErrNoStableRelease` | No eligible release |
| `ErrAmbiguousRelease` | Distinct releases tie for the highest upgrade |
| `ErrAssetNotFound` | No uploaded asset matches the expected name |
| `ErrAmbiguousAsset` | Multiple uploaded assets match |
| `ErrRateLimited` | GitHub reported a rate limit |

Handle other errors too, including cancellation, timeouts, network failures
and invalid responses. A failed check does not mean you are up to date.

## Selection and limits

- Use full SemVer with an optional leading `v`. Installed prereleases are
  comparable; `dev` is not. Remote drafts, prereleases and invalid version
  tags are ignored. Publication date and build metadata do not break ties.
- Provide a non-nil `AssetName` callback. Only an unambiguous upgrade calls it,
  with the original tag. Matching is case-sensitive. There is no fallback
  to an older release.
- The GitHub lookup honors context cancellation and shares a ten-second
  deadline across at most five pages of 100 releases, each at most 2 MiB.
  Redirects and inconclusive pagination at the limit are errors.

### Find the highest newer release with an asset

Use `tag, err := skeleupdate.FindUpdate(ctx, cfg)` instead of `Check` for
automatic selection by asset name. Supply a deterministic, offline
`AssetName` for the intended platform. It can be called for several original
tags in descending SemVer order. An empty tag with no error means no newer
stable release had the requested uploaded asset. No stable release at all
returns `ErrNoStableRelease`.

FindUpdate checks the [paginated asset list](https://docs.github.com/en/rest/releases/assets#list-release-assets)
for each candidate, stopping at the first unique exact match. An embedded
asset list alone cannot prove absence. A missing match on a complete list
allows descent; conflicting metadata, unfinished uploads, ambiguity and
request failures do not. Use `errors.Is` with `ErrIncompleteDiscovery` for
inconclusive lookups and with `ErrRateLimited` for rate limits. Release
and asset pages share five requests and ten seconds total (100 entries and
2 MiB per response). Typically one release page and one asset page suffice.
FindUpdate uses a fresh HTTP/1 connection per page with environment proxy
settings, not the shared default transport, to avoid replaying a failed GET.

GitHub pagination is not an atomic snapshot: a concurrent deletion can shift
an entry past a page boundary without a visible overlap. Discovery does not authenticate
the package, establish functional compatibility or grant consent. For an
explicit target skip discovery. After approval pass the exact pair to
`Update`; never select a replacement on a download or verification failure.

## Download and verify an artifact

After a successful `Check` reports `UpdateAvailable`, pass its **original** tag
and asset name to `Download` for the same repository. `Download` looks up
that exact tag again, never the latest release. `Check` does not freeze a
snapshot. Replaced assets can cause failure, or pass if the new artifact
matches the fetched manifest. This API is not part of v0.1.0.

```go
artifact, err := skeleupdate.Download(ctx, skeleupdate.DownloadConfig{
    Owner:      "pablobernardo",
    Repository: "skelefoo",
    Tag:        result.LatestVersion,
    AssetName:  result.AssetName,
})
if err != nil {
    return err
}
defer os.Remove(artifact.Path) // The caller owns cleanup after success.
// artifact.Size and artifact.SHA256 describe the verified bytes.
```

The two-minute total deadline respects an earlier caller deadline.
Cancellation stops waiting for temporary-file setup but cannot interrupt a
blocked filesystem call. A worker attempts late cleanup once the call returns;
errors discovered after `Download` returns cannot be reported.
`MaxBytes` defaults to 128 MiB when zero. `SHA256SUMS` must be uploaded
alongside the artifact, is limited to 64 KiB, and must have unique records
of up to 4 KiB: 64 hexadecimal digits, two spaces, and a basename.
Records use LF; the final LF is optional.

On Windows, `Download` returns an error matching `errors.ErrUnsupported`
before network or file access. `Check` remains available on Windows.

`Download` uses HTTP/1 without connection reuse to avoid automatic retries.
It clones `http.DefaultTransport`, retaining its TLS verification and proxy
settings. If the default is not a non-nil `*http.Transport`, `Download` fails
instead of using a transport with an unknown retry policy. This does not
change `Check`.

After success, handle removal failures according to your cleanup policy.
On failure, `Download` returns a zero artifact and attempts to remove any
partial file. A cleanup error is joined with the original error. Use
`errors.Is` for each relevant cause: a truncated transfer can also report
cancellation.

| Error | Meaning |
| --- | --- |
| `ErrInvalidConfig`, `ErrReleaseNotFound` | Invalid request configuration or the exact tag is unavailable (HTTP 404) |
| `ErrAssetNotFound`, `ErrAmbiguousAsset` | Required uploaded asset missing or duplicated |
| `ErrChecksumNotFound`, `ErrAmbiguousChecksum` | Missing checksum asset or record, or duplicate asset or record |
| `ErrInvalidChecksum`, `ErrChecksumMismatch` | Malformed checksum manifest or artifact bytes do not match |
| `ErrIncompleteDownload`, `ErrDownloadTooLarge` | Truncated response, or bytes exceed the declared size or configured limit |
| `ErrRateLimited`, `context.Canceled`, `context.DeadlineExceeded` | Rate limit, cancellation or expiry of the caller or download deadline |

Also handle network, response and filesystem failures. A matching checksum
[does not authenticate the publisher or authorize use](SECURITY.md).

## Authenticate a release

Use `DownloadAuthenticated` when you need publisher authentication. It adds
a detached signature to the existing download contract. No runtime CLI is
required. See the [compilable example](example_test.go) and [trust and recovery
guide](SECURITY.md#establish-and-maintain-trust).

**Maintainer:** review the artifacts and regenerate `SHA256SUMS` from the exact
files you intend to publish. For example, with Minisign 0.12 and a dedicated
Ed25519 key held outside the checkout, sign once for all platforms:

```sh
minisign -S -s "$PRODUCT_SIGNING_KEY_PATH" -m SHA256SUMS \
  -t 'skeleupdate-v1 github.com/example/tools demo v1.2.3'
minisign -V -P "$PINNED_PUBLIC_KEY" -m SHA256SUMS
```

Check the displayed trusted comment and verify the listed hashes against
the final files. Upload them with the unchanged manifest and
`SHA256SUMS.minisig` to the same draft before publishing. GitHub immutable
releases are recommended, not required. Never sign a second manifest for
the same identity: publish a new tag instead. Use modern prehashed Ed25519
(`ED`), not legacy `-l` or SLH-DSA. Keep the whole signature within 4096 bytes.

When generating a key with Minisign [2.0.0](https://github.com/jedisct1/minisign/releases/tag/2.0.0)
or [2.0.1](https://github.com/jedisct1/minisign/releases/tag/2.0.1), use
`minisign -G -E` to select Ed25519 instead of the SLH-DSA default. The
checked-in signature fixtures use Minisign 0.12; interoperability was also
checked with Minisign 2.0.1 using a disposable Ed25519 key.

**Consumer:** provide an `AuthenticatedDownloadConfig` containing the ordinary
`DownloadConfig`, the product token and the independently pinned public key
(single canonical base64 line, no newline or comment). Select the exact
platform basename yourself. The signed trusted comment must equal:

```text
skeleupdate-v1 github.com/OWNER/REPOSITORY PRODUCT TAG
```

Use literal single spaces and exact case, including the original tag spelling.
Product uses ASCII letters, digits, dot, underscore or hyphen; it cannot be
empty, `.` or `..`. The signed manifest binds each exact basename to its hash.

The same deadlines, Windows restriction and temporary file rules apply.
On success, `result.Artifact()` returns a copy of the file description;
remove its path when finished. On error the result is zero. A missing
signature matches `ErrAssetNotFound`; an invalid signature, wrong signing key
or identity mismatch matches `ErrAuthentication`. Empty keys and invalid
products match `ErrInvalidConfig`. Transport errors can precede key verification.
Never retry an authentication failure with `Download`.

For offline consumer tests, pass the selected operations as functions to your
application code and substitute local results or errors in tests. No global
transport changes or new interfaces are needed.

## Validate release materials offline

The `release` package is new in v0.7.0. It works on supplied inputs only:
no network, files, subprocesses, global configuration or private keys.
This standalone example parses a synthetic manifest without authenticating it:

```go
package main

import (
    "crypto/sha256"
    "fmt"

    "github.com/pablobernardo/skeleupdate/release"
)

func main() {
    digest := sha256.Sum256([]byte("synthetic archive"))
    manifest := fmt.Appendf(nil, "%x  archive.tar.gz\n", digest)
    artifacts, err := release.ParseManifest(manifest)
    if err != nil {
        panic(err)
    }
    fmt.Println(artifacts[0].Name) // archive.tar.gz
}
```

Use the operation that matches what you need to verify:

| Operation | Use it to |
| --- | --- |
| `ParseManifest` | Validate the entire `SHA256SUMS` and obtain `Artifact` values (exact `Name` and decoded `SHA256`). Parsing does not establish trust. |
| `TrustedComment` | Format the exact comment `skeleupdate-v1 github.com/OWNER/REPOSITORY PRODUCT TAG`. Sign with an [external tool such as Minisign](#authenticate-a-release), not SkeleUpdate. |
| `VerifyManifest` | Authenticate the original `SHA256SUMS` bytes against a detached `SHA256SUMS.minisig`, an independently pinned public key, and the expected `Identity`, then parse the manifest. Missing or invalid authentication is an error, never a fallback to parsing. |

- **Bound the reads.** `MaxManifestBytes` is 64 KiB including terminators;
  `MaxSignatureBytes` is 4 KiB including both comments. When reading from a
  stream or file, read at most the relevant limit plus one byte and reject
  excess rather than silently truncating. Pass the original bytes unchanged.
- **Validate every record.** A nonempty manifest uses 64 hexadecimal digits,
  two spaces and a printable UTF-8 basename per record (at most 4 KiB,
  excluding LF). Records use LF; the final LF is optional. Exact names are
  case-sensitive and unique; `SHA256SUMS` and `SHA256SUMS.minisig` are reserved.
  Results preserve declaration order, with no partial result on error.
- **Supply the expected identity and trust independently.** Owner, repository
  and product are nonempty ASCII segments (letters, digits, dot, underscore
  or hyphen, but not `.` or `..`). Use a full stable SemVer with a lowercase
  `v` prefix. Case and build metadata must match exactly. Pass the pinned
  Minisign Ed25519 key as one canonical base64 line with no newline or comment.
  Only modern prehashed signatures are accepted; the authenticated trusted
  comment must match exactly.

`VerifyManifest` authenticates the list, not the local artifact bytes. Select
an exact basename, compute SHA-256 over the bytes you will use, and compare
it with the listed digest. A matching hash alone does not authenticate a
publisher; even a valid signature does not establish freshness or authorize
installation.

Root acquisition keeps its historical contract: it checks the requested
artifact against its manifest entry, retains its public errors and accepts full
stable tags without a `v` prefix. The strict offline contract requires a
nonempty manifest, reserves both metadata basenames, and requires a lowercase
`v` for the release identity. See the [offline examples](release/example_test.go)
and the [contract comparison](docs/architecture.md#offline-distribution-contract).

## Inspect a managed installation

Use `Inspect` on macOS or Linux to check a known layout, or
`InspectInstallation` to get its status and registered tags without reading
private files. Both accept the same `InspectConfig`: set `Product` and
`Executable`, and give `Home` and `Launcher` as clean absolute paths.

For a descriptive `--dry-run`, combine `Check` with
[`InspectForUpdate`](example_test.go) (added in v0.4.0) to show the proposed
tag, registered tags and administrative compatibility. `InspectForUpdate`
returns the same information and errors as `InspectInstallation` from the
same observation, plus a boolean. It is true only for a `Managed` layout with
a modern record, with or without a retained tag. It is false for legacy,
absent, inconsistent or recovery-required layouts and on inspection errors.

`--dry-run` is a consumer option, not a library command. Inspection neither
simulates installation nor authorizes mutation.
Compatibility may be true without signed release evidence or on Linux.
It does not establish authenticity, indicate platform support for `Install`,
or guarantee that `Install` will succeed.

| Status | Meaning |
| --- | --- |
| `Absent` | Neither home nor launcher exists. |
| `Managed` | The registered active version and both links agree. |
| `RecoveryRequired` | The record and layout match a pending transition described below. |
| `Inconsistent` | An occupied location contradicts the expected layout, including an unregistered home or launcher. |

`InstallationInfo.ActiveTag` is the confirmed tag and `PreviousTag` is
the retained tag, if any. They describe the record even during
`RecoveryRequired`, when `current` may already have switched. Initial
publication has no confirmed tag. `Absent`, `Inconsistent`, and errors
return empty tags.

An inconclusive check returns zero and an error, never `Absent`. Invalid
input matches `ErrInvalidConfig`; unsupported platforms return
`errors.ErrUnsupported`. Handle filesystem errors such as permission denial.
With an occupied home and no launcher, inspection returns `Inconsistent`
without an error unless the record establishes initial publication. An
unreadable record cannot establish it; with an exact launcher, the same
record read failure returns zero and the error.

`Home/state/installation.json` is limited to 4096 bytes. Schema 2 uses
compact JSON in this exact field order, with no trailing newline:

```json
{"schema":2,"product":"demo","home":"/opt/demo","launcher":"/usr/local/bin/demo","executable":"demo","active":"v1.2.3","previous":"v1.1.0","pending":"v2.0.0"}
```

`product`, `home`, `launcher`, and `executable` must match the supplied
configuration exactly. The paths bind the record to the configured locations,
not to filesystem identities or a trust policy. `active` is the confirmed tag.
Omit `previous` if there is no retained version, and omit `pending` if there
is no transition. Initial publication uses `"active":""`, no `previous`,
and a `pending` tag. Nonempty tags are full SemVer with an optional leading
`v`, at most 255 bytes, and must be distinct ignoring case. Rollback intent
instead adds `"rollback":true` after `previous` and requires both confirmed
and previous tags and no `pending` field. Older readers reject the extra
field. Install refuses rollback intent; only Recover can reconcile it.

Each present registered version needs a regular file with an execute bit at
`Home/versions/<tag>/<executable>`. A named active or previous version must
exist. The relative `current` target must be exactly `versions/<tag>`, and
the launcher, when present, must point to the exact absolute
`Home/current/<executable>` path. Inspection checks link text without following
those links and rejects symlinks in the managed layout's directories.

| Schema 2 record | Effective `current` | Pending version | Launcher | Status |
| --- | --- | --- | --- | --- |
| Confirmed, no pending | Active | Not applicable | Exact | `Managed` |
| Initial pending, no confirmed tag | Pending | Present | Absent or exact | `RecoveryRequired` |
| Update pending | Active | Absent or present | Exact | `RecoveryRequired` |
| Update pending | Pending | Present | Exact | `RecoveryRequired` |
| Rollback intent | Active or previous | Not applicable | Exact | `RecoveryRequired` |

An occupied but invalid pending directory is not absent. Unregistered
versions do not establish an installation or a pending transition.

Legacy schema 1 remains readable for inspection. Its exact field order is
`schema`, `product`, `active`, and optional `pending`. It has no path
binding or previous tag, requires the exact launcher and a nonempty active
tag, and requires both versions to be present in a pending transition.

Supply trusted ancestors for both configured paths. Keep all parent
directories stable during inspection, including those inside home.
Inspection does not lock or take a concurrent snapshot. It does not
write, repair, discover, or use the network. It does not read or verify
offline release evidence. A recognized layout is not proof of provenance or
permission to run, activate, or mutate it. Revalidate before any later
mutation.

## Install and recover a managed installation

Use `Install(ctx, cfg, tag)` after choosing an exact stable release tag, with
its original spelling. It exclusively enrolls an absent installation or
updates a confirmed schema 2 installation to a strictly newer version. It
does not adopt occupied paths or legacy records. The stable launcher points
through `Home/current`, which selects the effective version. The previously
active version is retained. The library never executes any file.

Use `Update(ctx, cfg, expectedActiveTag, targetTag)` when approval is for an
exact transition. Pass the original active and destination tags approved by
the caller. Under the installation lock, Update revalidates the confirmed
installation and its evidence and checks the active tag **before** downloading
or staging the exact, strictly newer stable target. It retains the displaced
active version for rollback. It never enrolls, recovers, retries or retargets.

A different active spelling matches `ErrActiveChanged` without changing the
installation. Inspect again and obtain fresh approval. Absent, legacy or
pending installations are not eligible (`ErrUpdateUnavailable`); filesystem
and evidence checks can also return their own errors. This check binds
versions, not installation history: A → B → A (ABA) still matches A, even
if the retained version changed.

Use the same `InstallConfig` for Install, Update, EnrollLocal, Recover and Rollback.
It embeds the `InspectConfig` you pass to `InspectInstallation`. Supply the
owner, repository and independently pinned Minisign public key as in
[authenticated download](#authenticate-a-release).
`Product` comes from `InspectConfig`. `AssetName(tag, platform)` must be a
trusted, pure, deterministic, offline function returning the exact uploaded
basename. It may be called repeatedly, including for previously installed
tags, with platform `darwin_arm64`. Keep that policy, including the key, asset
naming and notice names, usable for all retained versions. Install uses the
authenticated download's default transport and download deadline. It does
not fall back to unauthenticated downloads.

The asset must be a gzip-compressed flat USTAR archive with the configured
executable and exactly the listed `Notices` (up to eight, at most 1 MiB each).
The executable must be a thin ARM64 Mach-O executable for macOS. This is a
header check, not a guarantee it will run. Compressed and uncompressed limits
are 32 MiB each. `MaxBytes` can set a lower compressed limit, including for
offline verification; zero uses 32 MiB. Keep managed version directories
unchanged and store user data separately from their checked contents.

Use `Recover(ctx, cfg)` to reconcile a pending transition without a network
request or an external verification tool. It rechecks signed release evidence
and compares installed bytes with the authenticated archive. It can finish
authorized activation or cancel an update whose pending version was never
published and whose active and retained previous versions still verify. With
rollback intent, Recover verifies both versions against the current trust
policy. It cancels the intent if `current` still selects the confirmed
version, or confirms the swapped pair if `current` already selects the
retained version. It never switches `current` for a rollback and keeps both
versions and their evidence. A verified confirmed installation is unchanged.
An absent installation is not enrolled by Recover. If evidence is insufficient
or the layout contradicts the record, Recover refuses to change it.

All managed installation operations can return an error after a visible
change. Always call `InspectInstallation` after an error before choosing what to do next;
inspection describes layout, not authenticity. Use `errors.Is` for error
identities rather than matching messages.
An error saying activation was confirmed but evidence retirement failed
means the new version is already confirmed. Retrying Recover with unchanged
policy revalidates the confirmed installation and does not guess whether
obsolete evidence can be removed. Do not delete records, versions or evidence
to force recovery.

The active and previous versions retain their original compressed archives,
signed manifests and signatures for offline verification (at most 32 MiB plus
bounded signing material per version). A pending update can temporarily add a
third copy of that evidence. After an update is confirmed, only the oldest
version's verified evidence is eligible for retirement, not its payload. The
library does not scan for or prune old payloads, unregistered entries, or
leftover staging or evidence. Budget for those files and for download and staging
space. See the [compilable example](example_test.go) and [security
policy](SECURITY.md#managed-installation-boundary).

### Enroll from local release materials

`EnrollLocal(ctx, cfg, tag, directory)` (added in v0.5.0) is for first
installation only. It needs no network access or external verification tool.

1. Choose the exact stable tag and supply the same trusted `InstallConfig`
   policy used by Install. Pin the product's key independently of the local
   files and configure the expected repository, product and asset name.
2. Provide a clean directory path (as defined by `filepath.Clean`) containing
   the original archive named by `cfg.AssetName(tag, "darwin_arm64")`,
   `SHA256SUMS`, and `SHA256SUMS.minisig`. The directory itself must not be a
   symlink; the three inputs must be regular files, not symlinks.
3. EnrollLocal checks that both Home and Launcher are vacant under the
   installation lock, then authenticates the manifest against the pin and
   exact release identity and checks the archive against the signed digest.

Enrollment refuses existing installations, including legacy and pending
ones. It does not update, adopt, recover, download, or run the executable.
It leaves the source files untouched and keeps its own verified evidence:
if inspection reports `RecoveryRequired`, use Recover with the same trust
policy, even if the source directory is gone. Use Update for subsequent
remote updates authorized for an exact pair.

The consumer chooses the release and prepares the paths and inputs. It must
[establish trust before the first binary runs](SECURITY.md#establish-and-maintain-trust);
EnrollLocal cannot authenticate the bootstrap program that calls it.

### Explicit rollback to the retained version

Use `Rollback(ctx, cfg, fromTag, toTag)` to switch an already confirmed
installation to its one retained previous version. Use
`InspectInstallation(cfg.InspectConfig)` to display the active and previous
tags, even after restarting the consumer. Require `Managed` with a retained
tag and obtain approval for that exact pair. Pass the approved original tag
strings: `fromTag` is the active tag, `toTag` is the previous tag. Do not
normalize the tags, infer approval from inspection, or silently retry with
a different pair. See [ExampleRollback](example_test.go).

Install downloads an authenticated archive for enrollment or an update to a
strictly newer release. Recover reconciles an authorized transition already
on disk; it is not a new request to change versions. Rollback exchanges the
confirmed and retained tags, revalidating the exact pair under lock and
verifying both versions against current trust policy without HTTP. It
preserves both versions and their signed evidence. For example, after installing A and updating to B,
rollback from B to A retains B. Install of the retained B refuses without
HTTP (the occupied destination matches `os.ErrExist` with
`errors.Is`). To return to B, separately approve Rollback from A to B.
You can still Install a newer C at a vacant destination; its previous tag
will be whichever version was active when C was installed. Older payloads
that are not the registered previous version are not rollback targets.

A missing or stale confirmed pair matches `ErrRollbackUnavailable`.
Leave exported error variables unchanged and use `errors.Is` to check them.
Other errors, including invalid configuration, a contradictory layout and
failed evidence verification, are not approval to retry or change the
requested tags. When inspection reports `RecoveryRequired`, use Recover.
For rollback intent it keeps the source active if the switch did not happen,
or confirms the exchange if it did. Old readers fail closed on rollback
intent; use a rollback-aware build to recover it. Confirmed records remain
schema 2 with no new field.

Rollback does not back up or restore user data, reverse migrations, execute
a program, or restart a running consumer. The consumer owns rollback approval,
data compatibility and migration decisions, as well as deciding when to
restart or run the selected executable.

## Build policy for consumers

For Install, Update, EnrollLocal, Recover and Rollback, build natively on macOS ARM64 with
`CGO_ENABLED=1`, a C compiler and the macOS SDK. At runtime use an ordinary,
non-elevated account, trusted and stable ancestors and one local writable APFS volume
with ownership enabled. The direct parents of Home and Launcher must
already exist as physical directories owned by that account and not writable
by group or others. Checked entries must not have extended ACLs. Locking
is cooperative, including between installations sharing a direct Home parent.
After a process is killed, Recover can reconcile a visible pending
transition if the required evidence still verifies. It does not adopt
unpublished staging or retry evidence retirement on a confirmed installation.
A process kill is not a power-loss test; there is no power-loss durability
guarantee.

Install, Update, EnrollLocal, Recover and Rollback return an error matching
`errors.ErrUnsupported` on other targets (including iOS ARM64) and on
macOS ARM64 builds without cgo.
On macOS ARM64 and Linux, no-cgo builds still support `Check`, `FindUpdate`, `Download`,
`DownloadAuthenticated`, `Inspect`, `InspectInstallation` and
`InspectForUpdate`; Windows supports `Check` and `FindUpdate` but neither downloads nor inspection.

## Development

Run `go mod download` to populate the module cache, then run:

```sh
export GOTOOLCHAIN=local GOWORK=off
go mod tidy -diff
go mod verify
gofmt -l .
go vet ./...
GOPROXY=off go test ./...
GOPROXY=off go test -race ./...
```

The [CI workflow](.github/workflows/ci.yml) runs the existing Ubuntu checks
and uses a native macOS ARM64 runner to verify ACLs, APFS preparation,
extraction and Mach-O validation with cgo, including a race run. It checks
explicit PASS markers for public installation, crash recovery, the
post-confirmation cleanup error, and rollback lifecycle, contention and
refusal cases. It also builds and tests without cgo and requires PASS
markers for unsupported preparation and installation.

Crash tests use `SIGKILL` on the Go test subprocess at controlled boundaries on APFS,
including within public Install before version publication and within public
Rollback before confirmation. They check cross-process exclusion and run
Recover twice without network access. They do not interrupt individual
filesystem calls or simulate power loss.
CI uses synthetic fixtures, not real installs or live release checks.
Validate consumer layouts and target volumes locally or in SkeleLab,
including APFS with ownership disabled and, before enabling Windows
downloads, private-file ACLs there.

## Built with Gentle AI

SkeleUpdate is being built with [Gentle AI](https://github.com/Gentleman-Programming/gentle-ai#built-with-gentle-ai).

<a href="https://github.com/Gentleman-Programming/gentle-ai">
  <img width="220" src="https://raw.githubusercontent.com/Gentleman-Programming/gentle-ai/main/docs/assets/brand/built-with-gentle-ai.png" alt="Built with Gentle-AI" />
</a>
